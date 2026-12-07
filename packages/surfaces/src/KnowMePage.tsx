import { useEffect, useRef, useState, type FormEvent } from 'react';
import type { AboutSuggestion, AboutYou, CloneAnswerActivity, ClonePreference, CloneProfile, CloneQuestion, CloneSuggestion } from '@lazybox/protocol';
import { AboutSuggestions, AboutYouSettings, aboutKey, emptyAbout } from './AboutYouSettings';
import { humanError } from './human-error';
import { KNOW_ME_SECTIONS, activityOutcome, addPreference, answerAsPreference, editPreference, itemsIn, preference, provenance, removePreference, sectionOf, stopAnswering, type KnowMeSection } from './know-me-model';
import { useKnowMeFocus } from './know-me-focus';
import { showConversation } from './review-client';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { SettingsGroup, SettingsRow, settingsError } from './settings-parts';
import './about-you.css';
import './know-me.css';

type Save = { preferences?: ClonePreference[]; forget?: string[]; dismiss?: string[]; autoAnswer?: boolean };

/**
 * Know Me's page (Settings → Extensions → Know Me): who the person is, how
 * they work as items with where each came from, what learning proposes, the
 * answers it may reuse, the switch for answering routine questions, and the
 * log of every answer it gave (EXTENSIONS.md, "Know Me").
 */
export function KnowMePage() {
  const { api } = useRunner();
  const [profile, setProfile] = useState<CloneProfile>();
  const [loadError, setLoadError] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const [learning, setLearning] = useState(false);
  const [proposals, setProposals] = useState<CloneSuggestion[]>([]);
  const [questions, setQuestions] = useState<CloneQuestion[]>([]);
  const [learnedAbout, setLearnedAbout] = useState<AboutSuggestion[]>([]);
  const analysis = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    setLoadError('');
    api.getCloneProfile({}, { signal: controller.signal, timeoutMs: 10000 }).then(loaded => {
      if (controller.signal.aborted) return;
      setProfile(loaded);
      // What the person wrote lately that reads like a preference; learning replaces it.
      setProposals(current => current.length ? current : loaded.proposals);
    }, reason => { if (!controller.signal.aborted) setLoadError(humanError(reason)); });
    return () => controller.abort();
  }, [api, revision]);
  useEffect(() => () => analysis.current?.abort(), []);

  const save = async (change: Save) => {
    if (!profile) return false;
    setBusy(true); setError('');
    try {
      // The whole list, nothing read-only, and never About you: it saves on its own, with the settings.
      const next = await api.saveCloneProfile({
        profile: { revision: profile.revision, preferences: change.preferences ?? profile.preferences, autoAnswer: change.autoAnswer },
        items: true, forgetAnswerIds: change.forget || [], dismissSuggestions: change.dismiss || [],
      });
      setProfile(next);
      return true;
    } catch (reason) {
      setError(humanError(reason));
      return false;
    } finally { setBusy(false); }
  };
  const learn = async () => {
    const controller = new AbortController();
    analysis.current = controller;
    setLearning(true); setError('');
    try {
      const learned = await api.getCloneProfile({ learnFromHistory: true }, { signal: controller.signal, timeoutMs: 120000 });
      setProposals(learned.proposals); setQuestions(learned.interview); setLearnedAbout(learned.aboutSuggestions);
    } catch (reason) {
      if (!controller.signal.aborted) setError(humanError(reason));
    } finally { setLearning(false); }
  };

  if (loadError) return <div className="settings-error" role="alert">{loadError} <button type="button" onClick={() => setRevision(value => value + 1)}>Retry</button></div>;
  if (!profile) return <p className="settings-empty" role="status">Loading Know Me…</p>;
  const items = profile.preferences;
  const nothingLearned = !proposals.length && !questions.length && !learnedAbout.length;
  return <section className="know-me" aria-label="Know Me">
    {error && <p className="settings-error" role="alert">{error} <button type="button" onClick={() => { setError(''); setRevision(value => value + 1); }}>Reload</button></p>}
    <AboutYouSection learned={learnedAbout}/>

    <SettingsGroup title="How you work" description="Every coding agent is told these, under About you. Each says where it came from.">
      {KNOW_ME_SECTIONS.map(section => <PreferenceList key={section.id} section={section} items={items} busy={busy} onSave={preferences => save({ preferences })}/>)}
    </SettingsGroup>

    <SettingsGroup title="Learn from my conversations" description="Reads what you wrote in your recent coding conversations and proposes preferences, each a line you wrote, filed where it fits. Nothing is saved until you add it.">
      <div className="settings-row know-me-learn">
        <button type="button" disabled={learning} onClick={() => void learn()}>{learning ? 'Reading your conversations…' : 'Learn from my conversations'}</button>
        {nothingLearned && !learning && <small>No proposals waiting.</small>}
      </div>
      {proposals.length > 0 && <ul className="know-me-list" aria-label="Proposals">{proposals.map(p => <Proposal key={p.text} proposal={p} busy={busy}
        onAdd={async section => { if (await save({ preferences: addPreference(items, section, p.text, p) })) setProposals(list => list.filter(x => x !== p)); }}
        onDismiss={async () => { if (await save({ dismiss: [p.text] })) setProposals(list => list.filter(x => x !== p)); }}/>)}</ul>}
      {questions.length > 0 && <ul className="know-me-list" aria-label="Questions">{questions.map(q => <Question key={q.question} question={q} busy={busy}
        onAdd={async (section, answer) => { if (await save({ preferences: addPreference(items, section, answerAsPreference(q.question, answer)) })) setQuestions(list => list.filter(x => x !== q)); }}
        onDismiss={() => setQuestions(list => list.filter(x => x !== q))}/>)}</ul>}
    </SettingsGroup>

    <SettingsGroup title="Answer routine questions for me">
      <SettingsRow label="Answer routine questions for me" htmlFor="know-me-auto-answer" description="When an agent asks you to pick one option and one of your Style or Verification preferences names it, Know Me checks that it applies and answers for you. It also reuses an answer you chose to remember in that workspace. Approvals, secrets, spending, deployment and destructive changes always come to you. Off: every question waits for you.">
        <span className="settings-switch"><input id="know-me-auto-answer" type="checkbox" role="switch" checked={profile.autoAnswer ?? true} disabled={busy} onChange={event => {
          // The switch moves at once; a save that fails puts it back.
          const on = event.target.checked;
          setProfile({ ...profile, autoAnswer: on });
          void save({ autoAnswer: on }).then(ok => { if (!ok) setProfile(current => current && { ...current, autoAnswer: !on }); });
        }}/></span>
      </SettingsRow>
      <div className="settings-row is-stacked know-me-remembered">
        <div className="settings-row-text"><span className="settings-row-label">Remembered answers</span><small>Answers you chose to let Know Me reuse for the same question in the same workspace.</small></div>
        {profile.rememberedAnswers.length ? <ul className="know-me-list" aria-label="Remembered answers">{profile.rememberedAnswers.map(a => <li key={a.id}>
          <div className="know-me-item"><span>{a.question}</span><strong>{a.answer}</strong><small>{a.workspace}</small></div>
          <span className="know-me-actions"><button type="button" disabled={busy} aria-label={`Forget the answer to “${a.question}” in ${a.workspace}`} onClick={() => void save({ forget: [a.id] })}>Forget</button></span>
        </li>)}</ul> : <small>None yet. Tick “Let Know Me reuse this answer” when you answer a question.</small>}
      </div>
    </SettingsGroup>

    <AnswerActivity profile={profile} busy={busy} onStop={change => void save(change)}/>
  </section>;
}

/** About you, the one profile Settings → Agents & workspaces edits too, saved the same way. */
function AboutYouSection({ learned }: { learned: readonly AboutSuggestion[] }) {
  const { api } = useRunner();
  const { settings, setSettings, error, setError } = useRunnerSettings();
  const [draft, setDraft] = useState<AboutYou>();
  const [busy, setBusy] = useState(false), [saved, setSaved] = useState(false);
  if (!settings) return error ? <p className="settings-error" role="alert">{error}</p> : <p className="settings-empty" role="status">Loading About you…</p>;
  const about = draft ?? settings.aboutYou ?? emptyAbout();
  const dirty = !!draft && JSON.stringify(aboutKey(draft)) !== JSON.stringify(aboutKey(settings.aboutYou));
  const change = (next: AboutYou) => { setDraft(next); setSaved(false); };
  const submit = async () => {
    setBusy(true); setError('');
    try {
      const next = await api.saveRunnerSettings({ ...settings, aboutYou: about });
      setSettings(next); setDraft(undefined); setSaved(true);
      window.dispatchEvent(new Event('lazybox-settings-saved'));
    } catch (reason) { setError(settingsError(reason)); } finally { setBusy(false); }
  };
  return <div className="know-me-about">
    <AboutYouSettings about={about} onChange={change} suggestions={settings.aboutSuggestions} onDismiss={async suggestion => {
      try { const next = await api.dismissAboutSuggestions({ ids: [suggestion.id] }); setSettings(current => current && { ...current, aboutSuggestions: next.aboutSuggestions }); }
      catch (reason) { setError(settingsError(reason)); }
    }}/>
    <AboutSuggestions legend="Learned about you" note="From your own messages. Add puts an entry in About you; nothing is saved until you save it." suggestions={learned} about={about} onChange={change}/>
    <div className="know-me-about-save">
      {error && <p className="settings-error" role="alert">{error}</p>}
      {saved && !dirty && <span role="status">About you saved.</span>}
      <button type="button" className="primary" disabled={!dirty || busy} onClick={() => void submit()}>{busy ? 'Saving…' : 'Save About you'}</button>
    </div>
  </div>;
}

/** Where an item came from: what the person wrote, or the conversation it was learned from, which opens. */
function Provenance({ item }: { item: Pick<ClonePreference, 'source' | 'conversationTitle' | 'sessionId' | 'collectionId'> }) {
  const said = provenance(item);
  if (!said.open) return <small className="know-me-source">{said.text}</small>;
  return <button type="button" className="know-me-source link-button" title="Open the conversation" onClick={() => showConversation({ collectionId: item.collectionId, sessionId: item.sessionId, anywhere: true })}>{said.text}</button>;
}

function PreferenceList({ section, items, busy, onSave }: { section: typeof KNOW_ME_SECTIONS[number]; items: ClonePreference[]; busy: boolean; onSave(next: ClonePreference[]): Promise<boolean> }) {
  const [editing, setEditing] = useState(''), [draft, setDraft] = useState(''), [adding, setAdding] = useState('');
  const mine = itemsIn(items, section.id);
  const add = async (event: FormEvent) => { event.preventDefault(); if (await onSave(addPreference(items, section.id, adding))) setAdding(''); };
  const edit = async (event: FormEvent) => { event.preventDefault(); if (await onSave(editPreference(items, editing, draft))) setEditing(''); };
  return <div className="settings-row is-stacked know-me-section" role="group" aria-label={section.title}>
    <div className="settings-row-text"><span className="settings-row-label">{section.title}</span><small>{section.hint}</small></div>
    {mine.length > 0 && <ul className="know-me-list" aria-label={`${section.title} items`}>{mine.map(item => <li key={item.id}>
      {editing === item.id ? <form className="know-me-edit" onSubmit={event => void edit(event)}>
        <input aria-label={`Edit “${item.text}”`} value={draft} maxLength={1024} autoFocus onChange={event => setDraft(event.target.value)}/>
        <button type="submit" className="primary" disabled={busy}>Save</button><button type="button" onClick={() => setEditing('')}>Cancel</button>
      </form> : <>
        <div className="know-me-item"><span>{item.text}</span><Provenance item={item}/></div>
        <span className="know-me-actions">
          <button type="button" disabled={busy} aria-label={`Edit “${item.text}”`} onClick={() => { setEditing(item.id); setDraft(item.text); }}>Edit</button>
          <button type="button" disabled={busy} aria-label={`Delete “${item.text}”`} onClick={() => void onSave(removePreference(items, item.id))}>Delete</button>
        </span>
      </>}
    </li>)}</ul>}
    <form className="know-me-add" onSubmit={event => void add(event)}>
      <input aria-label={`Add to ${section.title}`} placeholder="Add one, in your words" maxLength={1024} value={adding} onChange={event => setAdding(event.target.value)}/>
      <button type="submit" disabled={busy || !adding.trim()}>Add</button>
    </form>
  </div>;
}

function SectionChoice({ label, value, onChange }: { label: string; value: KnowMeSection; onChange(next: KnowMeSection): void }) {
  return <label className="know-me-file">File under <select aria-label={label} value={value} onChange={event => onChange(sectionOf(event.target.value))}>
    {KNOW_ME_SECTIONS.map(s => <option key={s.id} value={s.id}>{s.title}</option>)}
  </select></label>;
}

function Proposal({ proposal, busy, onAdd, onDismiss }: { proposal: CloneSuggestion; busy: boolean; onAdd(section: KnowMeSection): void; onDismiss(): void }) {
  const [section, setSection] = useState(sectionOf(proposal.section));
  return <li>
    <div className="know-me-item"><q>{proposal.text}</q><Provenance item={{ ...preference(section, proposal.text, proposal) }}/></div>
    <span className="know-me-actions">
      <SectionChoice label={`Section for “${proposal.text}”`} value={section} onChange={setSection}/>
      <button type="button" disabled={busy} aria-label={`Add “${proposal.text}”`} onClick={() => onAdd(section)}>Add</button>
      <button type="button" disabled={busy} aria-label={`Dismiss “${proposal.text}”`} onClick={onDismiss}>Dismiss</button>
    </span>
  </li>;
}

function Question({ question, busy, onAdd, onDismiss }: { question: CloneQuestion; busy: boolean; onAdd(section: KnowMeSection, answer: string): void; onDismiss(): void }) {
  const [section, setSection] = useState(sectionOf(question.section)), [answer, setAnswer] = useState('');
  return <li>
    <label className="know-me-item">{question.question}<input aria-label={`Your answer to: ${question.question}`} value={answer} maxLength={800} onChange={event => setAnswer(event.target.value)}/></label>
    <span className="know-me-actions">
      <SectionChoice label={`Section for the answer to “${question.question}”`} value={section} onChange={setSection}/>
      <button type="button" disabled={busy || !answer.trim()} aria-label={`Add the answer to “${question.question}”`} onClick={() => onAdd(section, answer)}>Add</button>
      <button type="button" aria-label={`Skip “${question.question}”`} onClick={onDismiss}>Skip</button>
    </span>
  </li>;
}

/** Every routine question Know Me answered, or left to the person, and why. */
function AnswerActivity({ profile, busy, onStop }: { profile: CloneProfile; busy: boolean; onStop(change: Save): void }) {
  const focus = useKnowMeFocus();
  const list = useRef<HTMLOListElement>(null);
  useEffect(() => {
    if (!focus) return;
    const entry = list.current?.querySelector<HTMLElement>(`[data-entry="${CSS.escape(focus)}"]`);
    entry?.scrollIntoView({ block: 'center' }); entry?.focus();
  }, [focus, profile.activity.length]);
  return <SettingsGroup title="Answer activity" description="Every routine question Know Me answered for you, and each one it left to you, newest first.">
    <p className="settings-callout know-me-note" role="note"><span>An answer reaches the agent as soon as Know Me gives it, and the agent acts on it straight away, so Lazybox cannot take it back. To keep it from happening again, choose <strong>Don’t answer this kind of question again</strong>: it deletes the preference the answer rested on, or forgets the remembered answer it reused.</span></p>
    {profile.activity.length ? <ol ref={list} className="know-me-list know-me-activity" aria-label="Answer activity">{profile.activity.map(entry => <ActivityEntry key={entry.id + entry.atUnixMillis} entry={entry} focused={focus === entry.id} busy={busy} stop={stopAnswering(profile, entry)} onStop={onStop}/>)}</ol>
      : <p className="settings-empty">Know Me has not answered anything for you yet.</p>}
  </SettingsGroup>;
}

function ActivityEntry({ entry, focused, busy, stop, onStop }: { entry: CloneAnswerActivity; focused: boolean; busy: boolean; stop: ReturnType<typeof stopAnswering>; onStop(change: Save): void }) {
  const where = [entry.workspace, entry.conversationTitle].filter(Boolean).join(' · ');
  return <li data-entry={entry.id} data-focused={focused || undefined} data-declined={entry.declined || undefined} tabIndex={-1} aria-label={`${activityOutcome(entry)}: ${entry.question}`}>
    <div className="know-me-item">
      <small><time dateTime={new Date(Number(entry.atUnixMillis)).toISOString()}>{new Date(Number(entry.atUnixMillis)).toLocaleString()}</time>{where && ' · '}
        {entry.sessionId ? <button type="button" className="link-button" title="Open the conversation" onClick={() => showConversation({ collectionId: entry.collectionId, sessionId: entry.sessionId, anywhere: true })}>{where || 'Open the conversation'}</button> : where}</small>
      <span>{entry.question}</span>
      <strong>{activityOutcome(entry)}</strong>
      <small className="know-me-reason">{entry.declined ? 'Why: ' : 'Because: '}{entry.reason}</small>
    </div>
    {stop ? <span className="know-me-actions"><button type="button" disabled={busy} onClick={() => onStop({ preferences: stop.preferences, forget: stop.forget })}>Don’t answer this kind of question again</button></span>
      : !entry.declined && (entry.preferenceId || entry.rememberedId) ? <small className="know-me-stopped">Know Me no longer uses what this answer rested on.</small> : null}
  </li>;
}
