import { useEffect, useMemo, useState, type FormEvent } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import type { Snippet } from '@lazybox/protocol';
import { filterNameRows, nameRows, onNameChoices, readNameChoices, readSeenCommands, saveNameChoice, type NameClaimant, type NameRow } from './command-names';
import { GROUP_QUALIFIER, lazyboxCommands, snippetCommands, type SlashContext, type SlashGroup } from './slash-commands';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { SettingsGroup } from './settings-parts';
import { freeMenuKey, readKeymap, readMenu, saveMenu, type MenuEntry } from './keyboard';
import { humanError } from './human-error';

/** Lazybox's commands as a conversation on any agent lists them: what Settings names, whichever conversation is in front. */
const ANY_CONVERSATION: SlashContext = {
  provider: 'claude', live: false, busy: false, coding: true, workspace: true, permission: '', planWorkflow: false, livePermission: false,
  model: '', liveModel: false, resumable: false, models: [], agentMessage: false, shellBlock: false, compact: true, detail: '', subscriptions: 1,
};
const possessive = (claimant: NameClaimant) => claimant.group === 'snippet' ? 'the snippet' : `${claimant.owner}’s command`;
/** What the page says after a choice: what the name runs now, and how the others are still typed. */
export function choiceSaid(row: NameRow, group: SlashGroup): string {
  const now = row.claimants.find(claimant => claimant.group === group)!;
  const others = row.claimants.filter(claimant => claimant.group !== group).map(claimant => `/${GROUP_QUALIFIER[claimant.group]}:${row.name}`);
  return `/${row.name} now runs ${possessive(now)}${group === row.standard ? ', the default' : ''}. Still there: ${others.join(' and ')}.`;
}

/**
 * The key of a slash name under the leader (`] ] d`), or the way to give it
 * one: an entry of the ]] menu that runs the command as if typed (keyboard.ts
 * MenuEntry.command), so the key follows whatever the name runs.
 */
function CommandKey({ name, store, menu, onSaid }: { name: string; store?: ViewStateStore; menu: readonly MenuEntry[]; onSaid(text: string, failed?: boolean): void }) {
  const [asking, setAsking] = useState(false), [key, setKey] = useState('');
  const leader = readKeymap(store)['navigation.exit'];
  const entry = menu.find(item => item.command?.toLowerCase() === name);
  const save = (next: MenuEntry[], said: string) => {
    try { void saveMenu(next, store); onSaid(said); setAsking(false); }
    catch (error) { onSaid(humanError(error), true); }
  };
  if (entry) return <span className="command-key">
    <kbd>{leader} {entry.key}</kbd>
    <button type="button" className="link" aria-label={`Remove the key of /${name}`} onClick={() => save(readMenu(store).filter(item => item !== entry && !(item.key === entry.key && item.command === entry.command)), `/${name} no longer has a key.`)}>Remove key</button>
  </span>;
  if (!asking) return <button type="button" className="link command-key" aria-label={`Assign a key to /${name}`} onClick={() => { setKey(freeMenuKey(name, readKeymap(store), readMenu(store))); setAsking(true); }}>Assign a key</button>;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    save([...readMenu(store), { key: key.trim(), label: `/${name}`, snippet: '', command: name, mode: 'send' }], `${leader} ${key.trim()} now runs /${name}.`);
  };
  return <form className="command-key" onSubmit={submit}>
    <label>{leader} <input autoFocus maxLength={7} spellCheck={false} autoComplete="off" aria-label={`Key for /${name}, after ${leader}`} value={key} onChange={event => setKey(event.target.value)}/></label>
    <button type="submit" className="primary">Save key</button>
    <button type="button" onClick={() => setAsking(false)}>Cancel</button>
  </form>;
}

/**
 * Settings → Shortcuts, "Slash commands" (COMMANDS.md): the names more than
 * one command answers to, with the choice of which one each runs, and every
 * slash name behind a search. A choice is saved as it is made. Each name can
 * be given a key under the leader.
 */
export function CommandNamesSettings({ store }: { store?: ViewStateStore }) {
  const { api } = useRunner();
  const [choices, setChoices] = useState(() => readNameChoices(store));
  const [snippets, setSnippets] = useState<Snippet[]>([]);
  const [status, setStatus] = useState(''), [failed, setFailed] = useState(false);
  const [menu, setMenu] = useState(() => readMenu(store));
  useEffect(() => {
    const reload = () => setMenu(readMenu(store));
    window.addEventListener('lazybox-keymap', reload);
    return () => window.removeEventListener('lazybox-keymap', reload);
  }, [store]);
  const said = (text: string, bad = false) => { setStatus(text); setFailed(bad); };
  const [all, setAll] = useState(false);
  const [query, setQuery] = useState('');
  useEffect(() => onNameChoices(() => setChoices(readNameChoices(store))), [store]);
  useEffect(() => {
    const control = new AbortController();
    // Without the snippets the page still lists Lazybox's and the agents' names.
    void api.listSnippets({}, { signal: control.signal }).then(result => setSnippets(result.snippets), () => undefined);
    return () => control.abort();
  }, [api]);
  const rows = useMemo(() => nameRows(lazyboxCommands(ANY_CONVERSATION), readSeenCommands(store), snippetCommands(snippets), choices), [store, snippets, choices]);
  const contested = rows.filter(row => row.claimants.length > 1);
  const shown = filterNameRows(rows, query);
  const choose = (row: NameRow, group: SlashGroup) => {
    if (group === row.runs) return;
    setChoices(saveNameChoice(store, row.name, group === row.standard ? undefined : group));
    said(choiceSaid(row, group));
  };
  return <section className="command-names-settings" aria-labelledby="command-names-title">
    <SettingsGroup id="command-names-title" title="Slash commands"
      description={<>A name can belong to a Lazybox command, to a command or skill of your agent’s, and to a snippet. Lazybox’s runs unless you choose another here; the others stay in the <code>/</code> menu and are typed with their owner, as in <code>/agent:diff</code>. An agent’s commands appear once a conversation with it has listed them.</>}>
      {contested.length === 0 && <p className="command-names-empty">No name is claimed twice.</p>}
      {contested.length > 0 && <ul className="command-names-list" aria-label="Names more than one command answers to">
        {contested.map(row => <li key={row.name} className="command-name">
          <div className="command-name-head">
            <code>/{row.name}</code>
            <span className="command-name-actions">
              <CommandKey name={row.name} store={store} menu={menu} onSaid={said}/>
              {row.chosen && <button type="button" className="link" onClick={() => choose(row, row.standard)} aria-label={`Reset /${row.name} to the default`}>Reset to default</button>}
            </span>
          </div>
          <div className="command-name-claimants" role="radiogroup" aria-label={`/${row.name} runs`}>
            {row.claimants.map(claimant => <button key={claimant.group} type="button" role="radio" aria-checked={row.runs === claimant.group}
              className={`command-name-claimant${row.runs === claimant.group ? ' is-selected' : ''}`} onClick={() => choose(row, claimant.group)}>
              <span className="command-name-owner">{claimant.owner}{claimant.group === row.standard && <span className="command-name-default">Default</span>}</span>
              <span className="command-name-description">{claimant.description || 'No description.'}</span>
            </button>)}
          </div>
        </li>)}
      </ul>}
      <p role={failed ? 'alert' : 'status'} className={!status ? 'command-names-status' : failed ? 'settings-inline-error command-names-status is-said' : 'settings-saved command-names-status is-said'}>{status && !failed && <Icon name="check" size={14}/>}{status}</p>
      <div className="command-names-all">
        <button type="button" aria-expanded={all} onClick={() => setAll(!all)}><Icon name={all ? 'collapse' : 'expand'} size={13}/>{all ? 'Hide all names' : `Show all ${rows.length} names`}</button>
        {all && <input type="search" aria-label="Search slash commands" placeholder="Search names, owners, descriptions…" value={query} onChange={event => setQuery(event.target.value)}/>}
      </div>
      {all && <ul className="command-names-table" aria-label="All slash command names">
        {shown.map(row => {
          const runs = row.claimants.find(claimant => claimant.group === row.runs)!;
          return <li key={row.name}>
            <code>/{row.name}</code>
            <span className="command-name-owner">{runs.owner}{row.claimants.length > 1 && <span className="command-name-default">{row.claimants.length} claim it</span>}</span>
            <span className="command-name-description">{runs.description}</span>
            <CommandKey name={row.name} store={store} menu={menu} onSaid={said}/>
          </li>;
        })}
        {!shown.length && <li className="command-names-empty">No name matches.</li>}
      </ul>}
    </SettingsGroup>
  </section>;
}
