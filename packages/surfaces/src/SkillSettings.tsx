import { useId, useState, type FormEvent } from 'react';
import type { SkillSource, SkillSources } from '@lazybox/protocol';
import { Icon } from './Icons';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { SettingsGroup, SettingsHeader, SettingsRow, settingsError } from './settings-parts';
import './skills.css';

/** A source as a save sends it: its path and the chosen skills; what it offers is the Runner's to say. */
const chosen = (source: Pick<SkillSource, 'path' | 'skills'>, skills = source.skills): SkillSource => ({ $typeName: 'lazybox.bench.v1.SkillSource', path: source.path, skills, available: [], problem: '' });
const sourcesOf = (sources: SkillSource[]): SkillSources => ({ $typeName: 'lazybox.bench.v1.SkillSources', sources, personal: [] });

/** The last part of a path, which is how a folder is called. */
export const folderName = (path: string) => path.replace(/\/+$/, '').split('/').pop() || path;

/** How many of a source's skills the person chose, in words. */
export function chosenLabel(source: Pick<SkillSource, 'skills' | 'available'>): string {
  const count = source.available.filter(skill => source.skills.includes(skill.name)).length;
  return `${count} of ${source.available.length} ${source.available.length === 1 ? 'skill' : 'skills'} chosen`;
}

/**
 * Settings → Skills: folders of Agent Skills someone else maintains (a
 * checkout of a team's shared skills) and the skills the person takes from
 * each (SKILLS.md). The Runner links the chosen skills for every Claude and
 * Codex subscription when an agent starts; nothing is chosen by default,
 * and a skill of the person's own keeps its name.
 */
export function SkillSettings() {
  const { api } = useRunner();
  const { settings, setSettings, error: loadError } = useRunnerSettings();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  // Where a change's outcome is said: a source's path, or 'add'.
  const [place, setPlace] = useState('add');
  const [path, setPath] = useState('');
  const id = useId();
  const sources = settings?.skillSources?.sources || [];
  const save = async (next: SkillSource[], where: string, done: string) => {
    if (!settings) return false;
    setBusy(true); setPlace(where); setError(''); setNote('');
    try { setSettings(await api.saveRunnerSettings({ ...settings, skillSources: sourcesOf(next) }, { timeoutMs: 10000 })); setNote(done); return true; }
    catch (e) { setError(settingsError(e)); return false; }
    finally { setBusy(false); }
  };
  const add = async (event: FormEvent) => {
    event.preventDefault();
    const folder = path.trim();
    if (!folder) { setPlace('add'); setNote(''); setError('Give the folder’s full path, such as ~/dev/team-skills.'); return; }
    if (await save([...sources.map(source => chosen(source)), chosen({ path: folder, skills: [] })], 'add', 'Folder added. Choose the skills agents get from it.')) setPath('');
  };
  const toggle = (source: SkillSource, name: string, on: boolean) => void save(
    sources.map(other => other.path === source.path ? chosen(source, on ? [...source.skills.filter(skill => skill !== name), name] : source.skills.filter(skill => skill !== name)) : chosen(other)),
    source.path, on ? `Conversations started from now on get ${name}.` : `Conversations started from now on no longer get ${name}.`);
  const choose = (source: SkillSource, all: boolean) => void save(
    sources.map(other => other.path === source.path ? chosen(source, all ? source.available.map(skill => skill.name) : []) : chosen(other)),
    source.path, all ? 'Conversations started from now on get every skill of this folder.' : 'Conversations started from now on get no skill of this folder.');
  const remove = (source: SkillSource) => void save(sources.filter(other => other.path !== source.path).map(other => chosen(other)), 'add', `${folderName(source.path)} removed. Its skills leave agents at their next start.`);
  const feedback = (where: string) => place === where && <>
    {error && <p className="settings-inline-error" role="alert">{error}</p>}
    {note && <p className="settings-saved" role="status"><Icon name="check" size={14}/>{note}</p>}
  </>;
  return <section className="skill-settings" aria-labelledby="skill-settings-title">
    <SettingsHeader id="skill-settings-title" title="Skills" description="Take skills from a folder someone else maintains, such as a checkout of your team’s shared skills. Agents get the skills you choose, on every Claude and Codex subscription. Your own skills (~/.claude/skills) reach them already."/>
    {!settings && (loadError ? <p className="settings-error" role="alert">{loadError}</p> : <p className="settings-empty" role="status">Loading skills…</p>)}
    {settings && sources.map(source => <SettingsGroup key={source.path} title={folderName(source.path)} className="skill-source"
      description={<><code>{source.path}</code>{source.problem ? <span className="skill-source-problem" role="alert"> · Cannot be read: {source.problem}. Its skills reach no agent until it can be.</span> : <> · {chosenLabel(source)}. Updating the folder updates the skills.</>}</>}>
      <div className="skill-source-actions" role="group" aria-label={`Skills of ${folderName(source.path)}`}>
        {source.available.length > 1 && <button type="button" disabled={busy} onClick={() => choose(source, true)}>Choose all</button>}
        {source.skills.length > 0 && source.available.length > 1 && <button type="button" disabled={busy} onClick={() => choose(source, false)}>Choose none</button>}
        <button type="button" disabled={busy} onClick={() => remove(source)} aria-label={`Remove ${folderName(source.path)}`}><Icon name="close" size={13}/>Remove folder</button>
      </div>
      {source.available.map(skill => <SettingsRow key={skill.name} label={<code>{skill.name}</code>} htmlFor={`${id}-${source.path}-${skill.name}`}
        description={<>{skill.description || 'No description.'}{skill.own && <span className="skill-own"> You have your own skill of this name: agents get yours.</span>}</>}>
        <span className="settings-switch"><input id={`${id}-${source.path}-${skill.name}`} type="checkbox" role="switch" disabled={busy} checked={source.skills.includes(skill.name)} onChange={e => toggle(source, skill.name, e.target.checked)}/></span>
      </SettingsRow>)}
      {feedback(source.path)}
    </SettingsGroup>)}
    {settings && <SettingsGroup title="Add a folder" description="A checkout whose skills are in its skills folder, or a folder of skills: each skill is a folder holding a SKILL.md. Lazybox reads the folder and never writes to it; keep it up to date as you do now.">
      <form className="skill-add" onSubmit={e => void add(e)}>
        <input className="mono" value={path} disabled={busy} spellCheck={false} autoComplete="off" placeholder="~/dev/team-skills" aria-label="Folder of skills on the Runner’s computer" onChange={e => setPath(e.target.value)}/>
        <button type="submit" className="primary" disabled={busy}><Icon name="plus" size={14}/>Add folder</button>
      </form>
      {feedback('add')}
    </SettingsGroup>}
  </section>;
}
