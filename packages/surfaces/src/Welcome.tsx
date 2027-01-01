import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { BEHAVIOR_PROFILES, BehaviorOptions, DelegationSelect, PARALLEL_HINT, readDefaultBehavior, readDelegation, saveDefaultBehavior, saveDelegation } from './BehaviorProfile';
import { ConnectionsDialog } from './ConnectionsDialog';
import { DISPLAY_PRESETS, useDisplayDetail } from './display-detail';
import { DisplayPresetPicker } from './DisplayPresetPicker';
import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { GitHubAccountActions, GitHubConnect, GitHubMark, useGitHubConnection, type GitHub } from './GitHubConnection';
import { Icon } from './Icons';
import { RepositoryHostContext } from './repository-host';
import { useRunner } from './RunnerContext';
import { displayBinding } from './actions';
import { writeActivityDefault } from './activity-detail';
import { nudge } from './dismiss';
import { readKeymap } from './keyboard';
import { agentCards, essentialKeys, SETUP_STEPS, setupAccount, setupStep, type AgentCard, type SetupStep } from './onboarding-model';
import { useRepositoryCatalog } from './repository-catalog';
import { useProviderAvailability } from './useProviderAvailability';
import { shortcut } from './workbench';

/**
 * The first-run setup: a brief overview, then one thing per screen. Every check starts
 * when it opens, so an answer is often there before its screen is; until
 * then the screen, and its step on the left, say it is being looked for. No
 * screen holds a person back: each can be skipped, and any step opened.
 */
export function Welcome({ step, onStep, viewState, onClose, onRunners, onSubscription, onClaude, onDocs, onTour }: {
  step: SetupStep | 'intro'; onStep(step: SetupStep | 'intro'): void;
  viewState?: ViewStateStore; onClose(): void; onRunners(): void;
  onSubscription(): void; onClaude(): void; onDocs(): void; onTour(): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null), heading = useRef<HTMLHeadingElement>(null), primary = useRef<HTMLButtonElement>(null);
  const runner = useRunner(), host = useContext(RepositoryHostContext);
  const catalog = useRepositoryCatalog(runner.api);
  const github = useGitHubConnection({ openSignIn: host.openSignIn, copySignInCode: host.copySignInCode, onConnectionChange: () => void catalog.reload(true) });
  const availability = useProviderAvailability();
  const { report, checking, error, refresh } = availability;
  const connected = !!runner.info && !runner.error;
  const account = connected ? setupAccount(report, runner.info) : undefined;
  const cards = agentCards(report, checking, connected);
  const looking = connected && (checking || (!report && !error));
  const blocked = !account && !error && !looking && cards.find(card => card.state === 'blocked');
  const readyAgents = cards.filter(card => card.state === 'ready').length;
  const index = SETUP_STEPS.findIndex(s => s.id === step);

  useEffect(() => { const node = dialog.current; if (node && !node.open) node.showModal(); }, []);
  // Each screen starts on its way forward, or on its title while there is something to do or wait for first.
  const settled = step === 'github' ? github.connected : step === 'agents' ? !!account : true;
  useEffect(() => {
    const active = document.activeElement;
    // An answer that arrives never takes the focus from what the person is using.
    if (active instanceof HTMLElement && active !== document.body && active !== heading.current && active !== dialog.current && active.isConnected && dialog.current?.contains(active) && !active.closest('footer,[data-dialog-drag-handle],.setup-rail')) return;
    (settled ? primary.current : heading.current)?.focus({ preventScroll: true });
  }, [step, settled]);

  const summary: Record<SetupStep, { text: string; state: 'done' | 'busy' | '' }> = {
    github: github.connected ? { text: github.connection!.login, state: 'done' } : !github.connection && !github.error && !github.unsupported ? { text: 'Checking…', state: 'busy' } : { text: 'Your repositories', state: '' },
    agents: !connected ? { text: 'Waiting for the Runner', state: '' } : looking ? { text: 'Checking…', state: 'busy' } : readyAgents ? { text: `${readyAgents} ready`, state: 'done' } : { text: 'Claude, Codex', state: '' },
    style: { text: 'Look and personality', state: index > 2 ? 'done' : '' },
    ready: { text: 'Setup summary', state: '' },
  };
  const finish = !connected ? {
    heading: 'Connect to a Runner', lead: 'Check the connection now or reconnect later in Settings.',
  } : account ? {
    heading: account.state === 'unverified' ? 'Check your sign-in' : 'You’re ready',
    lead: account.state === 'unverified' ? 'We couldn’t verify your sign-in. You can reconnect in Settings → Subscriptions.'
      : 'Your agent is connected. You can change these preferences in Settings anytime.',
  } : error ? {
    heading: 'Agent check unavailable', lead: 'Try again on the Agents screen or finish and check later in Settings.',
  } : looking ? {
    heading: 'Checking your agents', lead: 'You can finish setup while Lazybox checks your accounts.',
  } : blocked ? {
    heading: blocked.line, lead: blocked.detail,
  } : {
    heading: 'Connect an agent to start', lead: 'Set up Claude or Codex now, or finish and connect later in Settings.',
  };
  const advance = () => {
    if (step === 'ready') onClose();
    else onStep(step === 'intro' ? 'github' : setupStep(step, 1));
  };

  return <DraggableDialog ref={dialog} className="onboarding-welcome" aria-label="Welcome to Lazybox"
    // The first thing a person sees does not vanish on a stray click; Escape and × close it.
    onDismiss={() => { if (dialog.current) nudge(dialog.current); }}
    onCancel={event => { event.preventDefault(); onClose(); }}>
    <aside className="setup-rail">
      <div className="setup-brand"><span className="brand-mark" aria-hidden="true">l<span>↗</span></span><strong>Lazybox</strong></div>
      <ol aria-label="Setup steps">{SETUP_STEPS.map((s, i) => <li key={s.id} data-state={summary[s.id].state || undefined}>
        <button type="button" aria-current={s.id === step ? 'step' : undefined} onClick={() => onStep(s.id)}>
          <span className="setup-dot" aria-hidden="true">{summary[s.id].state === 'done' ? <Icon name="check" size={13}/> : summary[s.id].state === 'busy' ? <span className="github-spinner"/> : i + 1}</span>
          <span><strong>{s.title}</strong><small>{summary[s.id].text}</small></span>
        </button></li>)}</ol>
      <p className="setup-reopen">Reopen from Help anytime.</p>
    </aside>
    <DialogHeader><span className="setup-count">{step === 'intro' ? 'Welcome to Lazybox' : `Step ${index + 1} of ${SETUP_STEPS.length}`}</span><button type="button" className="onboarding-close" aria-label="Close welcome" onClick={onClose}><Icon name="close" size={16}/></button></DialogHeader>
    <div className="setup-screen" key={step}>
      {(runner.error || !runner.info) && <div className="setup-runner" role="status">
        {runner.error ? <><Icon name="alert" size={14}/><span>The Runner is disconnected. Check the connection and retry.</span><button type="button" onClick={onRunners}>Manage Runners</button></>
          : <><span className="github-spinner" aria-hidden="true"/><span>Waiting for the Runner…</span></>}
      </div>}
      {step === 'intro' && <>
        <Title title={heading} lead="Choose where your code lives, connect an agent and make Lazybox feel like yours. You can leave any step for later.">Set up Lazybox</Title>
        <ul className="setup-intro">
          <li><Icon name="folder" size={22}/><div><strong>Your code</strong>Connect GitHub or choose folders on your computer.</div></li>
          <li><Icon name="agent" size={22}/><div><strong>Your agents</strong>Use Claude or Codex with your own account.</div></li>
          <li><Icon name="sliders" size={22}/><div><strong>Your style</strong>Choose how much detail you see as agents work.</div></li>
        </ul>
      </>}
      {step === 'github' && <GitHubScreen title={heading} github={github} repositories={catalog.catalog?.entries.filter(entry => entry.identity.startsWith('github:')).map(entry => entry.name) || []} finding={catalog.loading || catalog.refreshing}/>}
      {step === 'agents' && <>
        <Title title={heading} lead="They run on your own accounts, on your own computer. One is enough to start.">Meet your agents</Title>
        <AgentCards cards={cards} error={connected ? error : ''} looking={looking} onClaude={onClaude} onSubscription={onSubscription}/>
        {account?.state === 'unverified' && <p className="setup-note">Sign-in is unverified. You can reconnect in Settings → Subscriptions.</p>}
        <div className="setup-buttons"><button type="button" disabled={looking || !connected} onClick={() => void refresh()}>{looking ? 'Checking…' : 'Check again'}</button></div>
        <details key={account?.profileId} open={connected && !account && !blocked && !!report && !checking}><summary>Account options</summary>
          <p><strong>Claude:</strong> add an Anthropic API key. It is the way Anthropic documents for apps built on its Agent SDK, like Lazybox; your own Claude Code sign-in also works, but Anthropic has not confirmed it for such apps. <strong>Codex:</strong> sign in with your ChatGPT plan.</p>
          <div className="setup-buttons"><button type="button" onClick={onClaude}>Add an API key</button><button type="button" onClick={onSubscription}>Sign in to Codex</button></div>
        </details>
      </>}
      {step === 'style' && <StyleScreen title={heading} viewState={viewState}/>}
      {step === 'ready' && <>
        <Title title={heading} lead={finish.lead}>{finish.heading}</Title>
        <dl className="setup-panel setup-review">
          <div><dt>GitHub</dt><dd>{github.connected ? github.connection!.login : summary.github.state === 'busy' ? 'Checking…' : 'Not connected'}</dd></div>
          <div><dt>Agents</dt><dd>{!connected ? 'Runner disconnected' : error ? 'Check unavailable' : looking ? 'Checking…' : readyAgents ? summary.agents.text : 'None ready'}</dd></div>
        </dl>
        {connected && !account && !looking && <div className="setup-buttons"><button type="button" onClick={() => onStep('agents')}>{blocked ? 'Review agents' : 'Set up an agent'}</button></div>}
        <SetupHelp viewState={viewState} onDocs={onDocs}/>
      </>}
    </div>
    <footer>
      {step !== 'intro' && <button type="button" onClick={() => onStep(step === 'github' ? 'intro' : setupStep(step, -1))}>Back</button>}
      <span/>
      {step === 'ready' && <button type="button" className="link-button" onClick={onTour}>Take the guided tour</button>}
      <button type="button" ref={primary} className="primary" onClick={advance}>{step === 'ready' ? 'Finish' : 'Next'}</button>
    </footer>
  </DraggableDialog>;
}

type TitleRef = React.RefObject<HTMLHeadingElement | null>;
function Title({ title, lead, children }: { title: TitleRef; lead: string; children: ReactNode }) {
  return <><h2 ref={title} tabIndex={-1}>{children}</h2><p className="setup-lead">{lead}</p></>;
}

function GitHubScreen({ title, github, repositories, finding }: { title: TitleRef; github: GitHub; repositories: string[]; finding: boolean }) {
  const [folders, setFolders] = useState(false);
  const owners = [...new Set(repositories.map(name => name.split('/')[0]))];
  return <>
    <Title title={title} lead={github.connected ? 'Your repositories are available to search. Nothing has been cloned.' : 'Connect GitHub to search your repositories, or choose Next to connect later.'}>
      {github.connected ? 'Your code is here' : 'Let’s bring your code.'}</Title>
    {github.connected ? <div className="setup-connected" role="status">
      <span className="setup-mark"><GitHubMark size={34}/><span className="setup-tick"><Icon name="check" size={13}/></span></span>
      <div><strong>Connected as {github.connection!.login}</strong>
        <span>{repositories.length ? `${repositories.length} ${repositories.length === 1 ? 'repository' : 'repositories'} ready${finding ? ', still looking…' : ''}` : finding ? 'Finding your repositories…' : 'No repositories found yet. You can refresh the list later.'}</span>
        {!repositories.length && finding && <span className="setup-skeleton" aria-hidden="true"/>}
        {owners.length > 0 && <ul aria-label="Owners">{owners.slice(0, 6).map(owner => <li key={owner}>{owner}</li>)}{owners.length > 6 && <li>+{owners.length - 6}</li>}</ul>}
      </div>
    </div> : <><GitHubConnect github={github}/><GitHubAccountActions github={github}/></>}
    <p className="setup-note">{github.connected ? 'Also have code that is not on GitHub?' : 'Not using GitHub?'} <button type="button" className="setup-link" onClick={() => setFolders(true)}>Add folders from this computer</button></p>
    {folders && <ConnectionsDialog github={false} onClose={() => setFolders(false)}/>}
  </>;
}

/** Each agent as a card from the first frame: looked for, then ready or what it needs. */
function AgentCards({ cards, error, looking, onClaude, onSubscription }: { cards: AgentCard[]; error: string; looking: boolean; onClaude(): void; onSubscription(): void }) {
  const [copied, setCopied] = useState('');
  if (error && !looking) return <p role="alert" className="setup-note">Could not check agent readiness. {error}</p>;
  return <ul className="setup-agents" aria-label="Agents on this computer" aria-busy={looking}>
    {cards.map(card => <li key={card.provider} data-state={card.state}>
      <span className="setup-agent-mark" aria-hidden="true">{card.state === 'checking' ? <span className="github-spinner"/> : <Icon name={card.state === 'waiting' ? 'agent' : card.state === 'ready' ? 'check' : card.state === 'install' ? 'download' : 'alert'} size={16}/>}</span>
      <div><strong>{card.title}</strong>
        <span className="setup-agent-line" role="status">{card.line}</span>
        {card.state === 'checking' && <span className="setup-skeleton" aria-hidden="true"/>}
        {card.detail && card.state !== 'connect' && <span>{card.detail}</span>}
        {card.command && <span className="setup-command"><code>{card.command}</code><button type="button" onClick={() => void navigator.clipboard.writeText(card.command).then(() => setCopied(card.provider), () => {})}>{copied === card.provider ? 'Copied' : 'Copy'}</button></span>}
      </div>
      {card.state === 'connect' && (card.provider === 'claude' || card.provider === 'codex') && <button type="button" className="primary" onClick={card.provider === 'claude' ? onClaude : onSubscription}>{card.provider === 'claude' ? 'Connect Claude' : 'Connect Codex'}</button>}
    </li>)}
  </ul>;
}

function StyleScreen({ title, viewState }: { title: TitleRef; viewState?: ViewStateStore }) {
  const display = useDisplayDetail(viewState);
  const [parallel, setParallel] = useState(() => readDelegation(viewState));
  const [behavior, setBehavior] = useState(() => readDefaultBehavior(viewState));
  const [failed, setFailed] = useState('');
  const example = BEHAVIOR_PROFILES.find(profile => profile.id === behavior)?.example;
  const save = (action: () => void, message: string) => { try { action(); setFailed(''); } catch { setFailed(message); } };
  return <>
    <Title title={title} lead="Choose how much detail to see while your agent works. You can change this later.">Make it yours</Title>
    <section className="setup-panel"><DisplayPresetPicker value={display.preset} onChange={preset => save(() => {
      display.save({ preset });
      writeActivityDefault(viewState, DISPLAY_PRESETS.find(choice => choice.id === preset)!.activity);
    }, 'Could not save your display choice. Try again in Settings → Appearance.')}/></section>
    <details className="setup-panel"><summary>Agent preferences</summary>
      <label className="setup-choice">Agent personality
        <select value={behavior} onChange={event => { const next = event.target.value; save(() => { saveDefaultBehavior(viewState, next); setBehavior(next); }, 'Could not save your personality choice. You can choose it when starting a conversation.'); }}><BehaviorOptions/></select></label>
      <div className="display-preview" aria-label="Personality preview"><p><strong>You</strong> · Fix the failing test.</p><div><strong>Agent</strong> · {example}</div></div>
      <label className="setup-choice">Delegation<DelegationSelect enabled={parallel} onChange={next => save(() => { saveDelegation(viewState, next); setParallel(next); }, 'Could not save delegation. Choose it when starting a conversation.')}/></label>
      {parallel && <p className="setup-note">{PARALLEL_HINT}</p>}
    </details>
    {failed && <p role="alert">{failed}</p>}
  </>;
}

function SetupHelp({ viewState, onDocs }: { viewState?: ViewStateStore; onDocs(): void }) {
  const lessons = useMemo(() => essentialKeys(readKeymap(viewState), shortcut('Mod+P'), binding => displayBinding(binding)), [viewState]);
  return <>
    <details>
      <summary>Keyboard shortcuts</summary>
      <dl className="onboarding-key-list" aria-label="The five keys that matter">
        {lessons.map(lesson => <div key={lesson.label}>
          <dt>{lesson.keys.map((keys, i) => <span key={i}>{i > 0 && <span className="onboarding-or"> / </span>}<span className="onboarding-keys">{keys.map((key, k) => <kbd key={k}>{key}</kbd>)}</span></span>)}</dt>
          <dd><strong>{lesson.label}</strong><small>{lesson.detail}</small></dd>
        </div>)}
      </dl>
    </details>
    <p className="setup-note"><button type="button" className="onboarding-docs" onClick={onDocs}>Read the documentation <Icon name="notes" size={12}/></button></p>
  </>;
}
