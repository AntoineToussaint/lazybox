import type { ReactNode } from 'react';
import type { AboutSuggestion, AboutYou, Expertise } from '@lazybox/protocol';
import { Icon } from './Icons';
import { SettingsGroup, SettingsRow } from './settings-parts';

/** Levels, least to most, as the Runner names them (ABOUT_YOU.md). */
export const EXPERTISE_LEVELS = [
  { value: 'new', label: 'New to it', hint: 'Agents explain concepts and the commands they use.' },
  { value: 'working', label: 'Working knowledge', hint: 'Agents skip the basics and explain decisions that are not obvious.' },
  { value: 'expert', label: 'Expert', hint: 'Agents talk in trade-offs; your judgment carries weight.' },
] as const;
export const MAX_EXPERTISE = 32;
/** As the Runner's preferences.StaleAfter: 180 days. */
const STALE_SECONDS = 180 * 24 * 3600;

export const emptyAbout = (): AboutYou => ({ $typeName: 'lazybox.bench.v1.AboutYou', background: '', expertise: [], strengths: '', growing: '', communication: '', reviewedAt: 0n, stale: false, confirm: false, lines: [] });
const area = (name = '', level = 'working'): Expertise => ({ $typeName: 'lazybox.bench.v1.Expertise', area: name, level, since: 0n });

const fieldNames: Record<string, string> = { background: 'Background', expertise: 'Expertise', strengths: 'Strength', growing: 'Growing in', communication: 'How to talk to you' };
type AboutText = 'background' | 'strengths' | 'growing' | 'communication';
const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();

/** Whether the profile already says what s proposes. */
export function accepted(about: AboutYou, s: AboutSuggestion) {
  return s.field === 'expertise' ? about.expertise.some(e => same(e.area, s.text) && e.level === s.level)
    : (about[s.field as AboutText] || '').split('\n').some(line => same(line, s.text));
}

/** The profile with s accepted: an area set to its level, or a line added to its field. */
export function accept(about: AboutYou, s: AboutSuggestion): AboutYou {
  if (accepted(about, s)) return about;
  if (s.field !== 'expertise') { const key = s.field as AboutText; return { ...about, [key]: [about[key].trim(), s.text].filter(Boolean).join('\n') }; }
  const entry = area(s.text, s.level);
  return { ...about, expertise: about.expertise.some(e => same(e.area, s.text)) ? about.expertise.map(e => same(e.area, s.text) ? entry : e) : [...about.expertise, entry] };
}

/** How a proposed entry reads: "Expertise: Go · Expert". */
export function suggestionLabel(s: AboutSuggestion) {
  const level = EXPERTISE_LEVELS.find(l => l.value === s.level)?.label;
  return `${fieldNames[s.field] || s.field}: ${s.text}${level ? ` · ${level}` : ''}`;
}

/**
 * Proposed profile entries, each with the person's own words it rests on.
 * Add puts one in the profile being edited; nothing is saved until the form is.
 */
export function AboutSuggestions({ legend, note, suggestions, about, onChange, onDismiss }: { legend: string; note: ReactNode; suggestions: readonly AboutSuggestion[]; about: AboutYou; onChange(next: AboutYou): void; onDismiss?(s: AboutSuggestion): void }) {
  if (!suggestions.length) return null;
  return <fieldset className="about-suggestions"><legend>{legend}</legend>
    <p>{note}</p>
    <ul>{suggestions.map(s => { const label = suggestionLabel(s), done = accepted(about, s);
      return <li key={s.id || s.field + '/' + s.text}>
        <div><strong>{label}</strong><q>{s.evidence}</q>{(s.reason || s.source) && <small>{[s.reason, s.source && `From ${s.source}`].filter(Boolean).join(' · ')}</small>}</div>
        <span className="about-suggestion-actions">
          <button type="button" disabled={done} aria-label={`Add ${label}`} onClick={() => onChange(accept(about, s))}>{done ? 'Added' : 'Add'}</button>
          {onDismiss && !done && <button type="button" aria-label={`Dismiss ${label}`} onClick={() => onDismiss(s)}>Dismiss</button>}
        </span>
      </li>; })}</ul>
  </fieldset>;
}

const month = (seconds: bigint) => new Date(Number(seconds) * 1000).toLocaleDateString('en-US', { month: 'short', year: 'numeric' });

/** What the save compares, so an unchanged profile is not "Unsaved changes". */
export const aboutKey = (a?: AboutYou) => a ? [a.background, a.strengths, a.growing, a.communication, a.confirm, ...a.expertise.flatMap(e => [e.area, e.level])] : [];

/**
 * Settings → Agents & workspaces → About you: the person agents work for.
 * Agent personality (behavior profiles) says how an agent acts; this says
 * who it acts with, so it can calibrate explanations per area.
 */
export function AboutYouSettings({ about, onChange, suggestions = [], onDismiss }: { about: AboutYou; onChange(next: AboutYou): void; suggestions?: readonly AboutSuggestion[]; onDismiss?(s: AboutSuggestion): void }) {
  const set = (patch: Partial<AboutYou>) => onChange({ ...about, ...patch });
  const setArea = (index: number, patch: Partial<Expertise>) => set({ expertise: about.expertise.map((e, i) => i === index ? { ...e, ...patch } : e) });
  // A line the person wrote long ago and has not touched since is named, so they know what to reread.
  const old = (key: AboutText) => {
    const dated = about.lines.filter(l => l.field === key && about[key].split('\n').some(line => line.trim() === l.text) && Date.now() / 1000 - Number(l.since) > STALE_SECONDS);
    if (!dated.length) return null;
    const oldest = dated.reduce((a, b) => a.since < b.since ? a : b);
    return <span className="about-old-line"> {dated.length === 1 ? 'One line' : `${dated.length} lines`} unchanged since {month(oldest.since)}: “{oldest.text}”</span>;
  };
  const text = (key: 'background' | 'strengths' | 'growing' | 'communication', label: string, description: string, placeholder: string) =>
    <SettingsRow stacked label={label} htmlFor={`about-${key}`} description={<>{description}{old(key)}</>}>
      <textarea id={`about-${key}`} rows={2} maxLength={1536} placeholder={placeholder} value={about[key]} onChange={e => set({ [key]: e.target.value })}/>
    </SettingsRow>;
  return <SettingsGroup id="about-you" title="About you" className="about-you" description="What every new agent knows about you, so it pitches its explanations and questions to you. It describes you: it never grants a permission, and agents are told it is no reason to agree with you. Running conversations hear a change with their next message. Settings → Agents &amp; workspaces and Know Me (Settings → Extensions) show this same profile, and Know Me can suggest entries from your conversations.">
    {about.stale && !about.confirm && <p className="settings-callout tone-warn about-stale" role="note">You last reviewed this in {month(about.reviewedAt)}. Skills change, and agents are told it may be out of date. <button type="button" onClick={() => set({ confirm: true })}>Still accurate</button></p>}
    {about.confirm && <p className="settings-callout about-stale" role="status">Marked as still accurate. Save to confirm.</p>}
    <AboutSuggestions legend="Suggested by your agents" note="Each quotes a message you sent. Add puts it in your profile when you save; an agent never writes it." suggestions={suggestions} about={about} onChange={onChange} onDismiss={onDismiss}/>
    {text('background', 'Background', 'Your role, your experience, the kind of work you do.', 'Founder and backend engineer, 15 years; I own the architecture.')}
    <SettingsRow stacked label="Expertise by area" description="Seniority is per area: an expert in one is new to another. Agents explain more where you are new and get to the point where you are expert.">
      <div className="about-expertise" role="group" aria-label="Expertise by area">
        {about.expertise.map((e, i) => <div className="about-expertise-row" key={i}>
          <input type="text" aria-label={`Area ${i + 1}`} maxLength={80} placeholder="Go, React, Kubernetes, SQL…" value={e.area} onChange={ev => setArea(i, { area: ev.target.value.replace(/[\r\n]/g, ' ') })}/>
          <select aria-label={`Level in ${e.area || `area ${i + 1}`}`} value={e.level} title={[EXPERTISE_LEVELS.find(l => l.value === e.level)?.hint, e.since ? `Set in ${month(e.since)}.` : ''].filter(Boolean).join(' ')} onChange={ev => setArea(i, { level: ev.target.value, since: 0n })}>
            {EXPERTISE_LEVELS.map(l => <option key={l.value} value={l.value}>{l.label}</option>)}
          </select>
          <button type="button" className="icon-button" aria-label={`Remove ${e.area || `area ${i + 1}`}`} onClick={() => set({ expertise: about.expertise.filter((_, j) => j !== i) })}><Icon name="close" size={14}/></button>
        </div>)}
        <button type="button" disabled={about.expertise.length >= MAX_EXPERTISE} onClick={() => set({ expertise: [...about.expertise, area()] })}><Icon name="plus" size={14}/>Add an area</button>
      </div>
    </SettingsRow>
    {text('strengths', 'Strengths', 'Where agents can lean on you.', 'System design, debugging production incidents.')}
    {text('growing', 'Growing in', 'What you are learning: agents explain their reasoning there.', 'Frontend testing, CSS layout.')}
    {text('communication', 'How to talk to you', 'Length, tone, language, habits an agent should not misread.', 'Short answers, a recommendation rather than options. I type in capitals for emphasis, not anger.')}
  </SettingsGroup>;
}
