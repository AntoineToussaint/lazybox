/**
 * Views for structured results. A sub-agent or skill that hands back a JSON
 * document gets a view made for it when the document has a shape one of these
 * views knows; otherwise it stays a JSON block. Views match on the shape of the
 * data, never on who produced it: a review skill's findings and any other
 * tool's findings read the same. The renderers live in `ResultView.tsx`; this
 * file is pure so the matchers are tested on their own.
 */

import { fileReference } from './file-reference';

/**
 * One finding: a file, what is wrong there, and how it fails. `file` and
 * `line` are read as the chat reads a file reference (a `:155` or `#L155`
 * suffix is the line); `openable` is false when `file` names no file (a URL,
 * a newline), and it then shows as written, never as a link.
 */
export type Finding = {
  file: string;
  line?: number;
  openable: boolean;
  summary: string;
  severity?: string;
  failureScenario?: string;
  category?: string;
  verdict?: string;
};

/** A view: its id, and a strict check of the shape it shows that returns the data typed, or undefined. */
export type ResultView<Id extends string, T> = { id: Id; match(value: unknown): T | undefined };

const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value);
/** A field that may be absent (missing or null) and, when present, is a non-empty string. */
const optionalText = (value: unknown): string | undefined | false =>
  value === undefined || value === null ? undefined : typeof value === 'string' ? value.trim() || undefined : false;

/**
 * One finding, or undefined. `wrapped`: it came under a `findings` key, which
 * says what it is. A bare array of `{file, title}` or `{file, description}` is
 * as often a file catalogue an explorer returns, so outside the wrapper every
 * element must carry what only a finding has: a severity, a failure scenario
 * or a verdict. Every element, not one: a list where some entries say it and
 * others do not is a mixed list, which is not findings.
 */
function finding(value: unknown, wrapped: boolean): Finding | undefined {
  if (!record(value) || typeof value.file !== 'string' || !value.file.trim()) return undefined;
  const summary = [value.summary, value.title, value.description].find(text => typeof text === 'string' && text.trim()) as string | undefined;
  if (!summary) return undefined;
  // Each known field, when present, has its type; anything else is not this shape.
  for (const key of ['summary', 'title', 'description'] as const) if (optionalText(value[key]) === false) return undefined;
  const line = value.line;
  if (line !== undefined && line !== null && !(typeof line === 'number' && Number.isInteger(line) && line >= 0)) return undefined;
  const severity = optionalText(value.severity), scenario = optionalText(value.failure_scenario ?? value.failureScenario);
  const category = optionalText(value.category), verdict = optionalText(value.verdict);
  if (severity === false || scenario === false || category === false || verdict === false) return undefined;
  if (!wrapped && !severity && !scenario && !verdict) return undefined;
  const reference = fileReference(value.file);
  const at = typeof line === 'number' && line > 0 ? line : reference?.line;
  return {
    file: reference?.path ?? value.file.trim(), openable: !!reference, summary: summary.trim(),
    ...(at ? { line: at } : {}),
    ...(severity ? { severity } : {}), ...(scenario ? { failureScenario: scenario } : {}),
    ...(category ? { category } : {}), ...(verdict ? { verdict } : {}),
  };
}

/**
 * Findings: an array of findings, or `{ "findings": [...] }` (with, at most,
 * the `level` and `count` Claude's ReportFindings tool adds). Every element
 * must be one; a mixed array is not findings. A bare empty array says nothing
 * about what it lists, so it is not; `{ "findings": [] }` is "no findings".
 */
const wrapper: Record<string, (value: unknown) => boolean> = {
  findings: Array.isArray, level: value => typeof value === 'string', count: value => typeof value === 'number',
};
export function matchFindings(value: unknown): Finding[] | undefined {
  let list: unknown, wrapped = false;
  if (Array.isArray(value)) { if (!value.length) return undefined; list = value; }
  else if (record(value) && Array.isArray(value.findings) && Object.keys(value).every(key => wrapper[key]?.(value[key]))) { list = value.findings; wrapped = true; }
  else return undefined;
  const findings: Finding[] = [];
  for (const item of list as unknown[]) { const parsed = finding(item, wrapped); if (!parsed) return undefined; findings.push(parsed); }
  return findings;
}

export const findingsView: ResultView<'findings', Finding[]> = { id: 'findings', match: matchFindings };

/** Every view, in the order they are tried: the first that accepts a result shows it. */
export const resultViews = [findingsView] as const;
type View = (typeof resultViews)[number];
export type ResultViewId = View['id'];
/** A result a view accepted: which view, and its data. */
export type MatchedView = View extends ResultView<infer Id, infer T> ? { id: Id; data: T } : never;

/**
 * The JSON document a result is, as written: the whole text, or the whole
 * text inside one ```json fence. Prose around it means it is not a document.
 */
export function jsonDocument(text: string): string | undefined {
  let body = text.trim();
  const fenced = /^```(?:json)?[ \t]*\n([\s\S]*?)\n[ \t]*```$/i.exec(body);
  if (fenced) body = fenced[1].trim();
  return /^[[{]/.test(body) ? body : undefined;
}

/** A result as JSON, if it is a JSON document (see `jsonDocument`). */
export function parseResult(text: string): unknown {
  const body = jsonDocument(text);
  if (body === undefined) return undefined;
  try { return JSON.parse(body); } catch { return undefined; }
}

/** The view a result gets, if any: the first view whose shape it has. */
export function matchResultView(text: string): MatchedView | undefined {
  const value = parseResult(text);
  if (value === undefined) return undefined;
  for (const view of resultViews) {
    const data = view.match(value);
    if (data) return { id: view.id, data } as MatchedView;
  }
  return undefined;
}

// ---- Findings, in words ----------------------------------------------------

export type SeverityTone = 'blocker' | 'major' | 'minor' | 'nit' | '';
const tones: Record<string, SeverityTone> = {
  blocker: 'blocker', critical: 'blocker', high: 'blocker', error: 'blocker', severe: 'blocker',
  important: 'major', pre_existing: 'minor', major: 'major', medium: 'major', warning: 'major', moderate: 'major',
  minor: 'minor', low: 'minor', suggestion: 'minor', info: 'minor',
  nit: 'nit', nitpick: 'nit', trivial: 'nit', style: 'nit',
};
const rank: SeverityTone[] = ['blocker', 'major', 'minor', 'nit', ''];
/** The colour a severity reads in, as the review tray's: whatever words the producer uses. */
export const severityTone = (severity: string | undefined): SeverityTone => tones[(severity || '').trim().toLowerCase().replace(/[ -]+/g, '_')] || '';

/** A severity as words: "important", "pre existing". */
export const severityWord = (severity: string) => severity.trim().toLowerCase().replace(/[_-]+/g, ' ');

/** "file:line", or the file alone: the normalised location the row, Copy and Fix all show. */
export const findingLocation = (finding: Finding) => finding.line ? `${finding.file}:${finding.line}` : finding.file;

/** "3 findings · 2 important · 1 nit": the count, then each severity, most severe first. */
export function findingsHeader(findings: Finding[]): string {
  if (!findings.length) return 'No findings';
  const counts = new Map<string, number>();
  for (const f of findings) if (f.severity) { const word = severityWord(f.severity); counts.set(word, (counts.get(word) || 0) + 1); }
  const severities = [...counts].sort(([a], [b]) => rank.indexOf(severityTone(a)) - rank.indexOf(severityTone(b))).map(([word, n]) => `${n} ${word}`);
  return [`${findings.length} finding${findings.length === 1 ? '' : 's'}`, ...severities].join(' · ');
}

/** A finding as plain text, for the clipboard. */
export function findingText(finding: Finding): string {
  const head = [finding.severity && `[${finding.severity}]`, findingLocation(finding)].filter(Boolean).join(' ');
  return [`${head}: ${finding.summary}`,
    finding.failureScenario && `Failure scenario: ${finding.failureScenario}`,
    finding.category && `Category: ${finding.category}`,
    finding.verdict && `Verdict: ${finding.verdict}`].filter(Boolean).join('\n');
}

/**
 * What Fix puts in the message box: the finding, filed as it was, and the
 * instruction the review tray gives with findings it hands to an agent.
 */
export function findingFixMessage(finding: Finding): string {
  return [
    'Verify this finding against the current workspace, then address it if it still applies.',
    `**${finding.severity ? severityWord(finding.severity).replace(/^./, c => c.toUpperCase()) : 'Finding'}: ${finding.summary}** (${findingLocation(finding)})`,
    finding.failureScenario && `Failure scenario: ${finding.failureScenario}`,
    'When you are done, say how you addressed it, or why it does not apply.',
  ].filter(Boolean).join('\n\n');
}
