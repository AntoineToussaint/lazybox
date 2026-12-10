/**
 * File edits while the agent is still writing them. The Runner sends a
 * running Edit, MultiEdit or Write call's input as it is generated (live
 * events, `tool_input_live`: never journaled, never replayed); this folds
 * those chunks per call, reads the unfinished JSON tolerantly, and says what
 * the change looks like so far: the lines removed, and the lines added as
 * they are written. When the call's record arrives (its `tool_call`) the
 * preview settles into that call's line. Pure, so the reader and the view
 * share it and tests drive it without a Runner.
 */

import { PATCH_LIMIT, type ToolEntry } from './tool-lines';

/** One call being written: its input JSON text so far. */
export type LiveEdit = {
  id: string;
  name: string;
  text: string;
  /** The Runner stopped forwarding it (its bound): the rest comes with the call. */
  truncated?: boolean;
  /** A chunk was missed (the reader joined late, or fell behind): it stops growing. */
  broken?: boolean;
};
export type LiveEdits = { edits: readonly LiveEdit[]; /** Calls already recorded: a late chunk of one is dropped. */ settled: readonly string[] };
export const NO_LIVE_EDITS: LiveEdits = { edits: [], settled: [] };

/** Calls followed at once (the newest), and recorded ones remembered. */
const EDITS_LIMIT = 8, SETTLED_LIMIT = 64;
/** Input kept per call: what the worker forwards at most (live-input.ts LIMIT). */
export const LIVE_TEXT_LIMIT = 64 << 10;
const TOOLS = new Set(['Edit', 'MultiEdit', 'Write']);

/** A live event's data ({id, name, offset, delta, truncated}) applied. */
export function applyLiveInput(state: LiveEdits, data: unknown): LiveEdits {
  const d = data && typeof data === 'object' ? data as Record<string, unknown> : {};
  const { id, name, offset, delta } = d;
  if (typeof id !== 'string' || !id || typeof name !== 'string' || !TOOLS.has(name) || typeof offset !== 'number' || typeof delta !== 'string') return state;
  if (state.settled.includes(id)) return state;
  const at = state.edits.findIndex(e => e.id === id);
  const truncated = d.truncated === true || undefined;
  if (at < 0) {
    // Joined in the middle of a call: its start is gone, so nothing is shown.
    if (offset !== 0) return state;
    const edit: LiveEdit = { id, name, text: delta.slice(0, LIVE_TEXT_LIMIT), ...(truncated && { truncated }) };
    return { ...state, edits: [...state.edits, edit].slice(-EDITS_LIMIT) };
  }
  const edit = state.edits[at];
  if (edit.broken || edit.truncated) return state;
  let next: LiveEdit;
  if (offset === edit.text.length) next = { ...edit, text: (edit.text + delta).slice(0, LIVE_TEXT_LIMIT), ...(truncated && { truncated }) };
  else if (offset + delta.length <= edit.text.length) return state; // Already have it.
  else next = { ...edit, broken: true };
  const edits = [...state.edits]; edits[at] = next;
  return { ...state, edits };
}

/** The calls `ids` were recorded: their previews end, and later chunks of them are dropped. */
export function settleLiveEdits(state: LiveEdits, ids: readonly string[]): LiveEdits {
  const gone = ids.filter(id => state.edits.some(e => e.id === id));
  if (!gone.length) return state;
  return { edits: state.edits.filter(e => !gone.includes(e.id)), settled: [...state.settled, ...gone].slice(-SETTLED_LIMIT) };
}

/** A turn ended (or the conversation did): nothing is being written any more. */
export const endLiveEdits = (state: LiveEdits): LiveEdits => state.edits.length ? { edits: [], settled: [...state.settled, ...state.edits.map(e => e.id)].slice(-SETTLED_LIMIT) } : state;

/** The call ids a batch of records settles, and whether it ends the turn. */
export function settlingRecords(events: readonly { event?: { type: string; agentId: string; providerDataJson: Uint8Array } }[]): { ids: string[]; ended: boolean } {
  const ids: string[] = []; let ended = false;
  for (const record of events) {
    const event = record.event;
    if (!event) continue;
    const root = !event.agentId || event.agentId === 'root';
    if (root && (event.type === 'turn_ended' || event.type === 'session_closed')) ended = true;
    if (event.type !== 'tool_activity') continue;
    try {
      const payload = JSON.parse(new TextDecoder().decode(event.providerDataJson));
      const id = payload?.type === 'tool_result' ? payload.tool_use_id : payload?.id;
      if (typeof id === 'string' && id) ids.push(id);
    } catch { /* not a call */ }
  }
  return { ids, ended };
}

const ESCAPES: Record<string, string> = { '"': '"', '\\': '\\', '/': '/', b: '\b', f: '\f', n: '\n', r: '\r', t: '\t' };

/**
 * The value an unfinished JSON text holds so far: an object with the keys
 * whose values have begun, a string cut where the text ends (an escape cut
 * in half left out), an array of the items so far. A number or literal still
 * being written is left out; so is anything after text that is not JSON.
 * Linear in the text.
 */
export function parsePartialJson(text: string): unknown {
  let i = 0;
  const n = text.length;
  type Parsed = { value: unknown; done: boolean } | undefined;
  const space = () => { while (i < n && (text[i] === ' ' || text[i] === '\n' || text[i] === '\r' || text[i] === '\t')) i++; };
  const string = (): { value: string; done: boolean } => {
    i++;
    let out = '';
    while (i < n) {
      let run = i;
      while (run < n && text[run] !== '"' && text[run] !== '\\') run++;
      out += text.slice(i, run); i = run;
      if (i >= n) break;
      if (text[i] === '"') { i++; return { value: out, done: true }; }
      // An escape, perhaps cut where the text ends.
      if (i + 1 >= n) { i = n; break; }
      const e = text[i + 1];
      if (e === 'u') {
        const hex = text.slice(i + 2, i + 6);
        if (hex.length < 4) { i = n; break; }
        if (!/^[0-9a-fA-F]{4}$/.test(hex)) { i = n; break; }
        out += String.fromCharCode(parseInt(hex, 16)); i += 6;
      } else { out += ESCAPES[e] ?? e; i += 2; }
    }
    return { value: out, done: false };
  };
  const value = (): Parsed => {
    space();
    if (i >= n) return undefined;
    const c = text[i];
    if (c === '"') return string();
    if (c === '{') {
      i++;
      const out: Record<string, unknown> = {};
      for (;;) {
        space();
        if (i >= n) return { value: out, done: false };
        if (text[i] === '}') { i++; return { value: out, done: true }; }
        if (text[i] === ',') { i++; continue; }
        if (text[i] !== '"') { i = n; return { value: out, done: false }; }
        const key = string();
        if (!key.done) return { value: out, done: false };
        space();
        if (text[i] !== ':') { i = n; return { value: out, done: false }; }
        i++;
        const item = value();
        if (item) out[key.value] = item.value;
        if (!item?.done) return { value: out, done: false };
      }
    }
    if (c === '[') {
      i++;
      const out: unknown[] = [];
      for (;;) {
        space();
        if (i >= n) return { value: out, done: false };
        if (text[i] === ']') { i++; return { value: out, done: true }; }
        if (text[i] === ',') { i++; continue; }
        const item = value();
        if (item) out.push(item.value);
        if (!item?.done) return { value: out, done: false };
      }
    }
    const literal = /^(?:-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null)/.exec(text.slice(i, i + 64));
    if (!literal) { i = n; return undefined; }
    i += literal[0].length;
    // A number at the very end may go on.
    if (i >= n && /\d$/.test(literal[0])) return undefined;
    return { value: JSON.parse(literal[0]), done: true };
  };
  return value()?.value;
}

export type LiveLine = { sign: '+' | '-' | ' '; text: string };
/** A change so far: its file, and its lines (context, removed, added) in order. */
export type LiveChange = { path: string; lines: LiveLine[]; added: number; removed: number };

const linesOf = (text: string) => text ? text.split('\n') : [];

/**
 * One old → new pair so far. Only the start they share is context: the end of
 * the new text is not written yet. While the new text has not begun, the old
 * one shows as removed.
 */
function pair(old: string, next: string | undefined): LiveLine[] {
  const a = linesOf(old);
  if (next === undefined) return a.map(text => ({ sign: '-', text }));
  const b = next.split('\n');
  // The last new line may still be growing: it never counts as shared.
  let start = 0;
  while (start < a.length && start < b.length - 1 && a[start] === b[start]) start++;
  return [
    ...a.slice(Math.max(0, start - 1), start).map(text => ({ sign: ' ' as const, text })),
    ...a.slice(start).map(text => ({ sign: '-' as const, text })),
    ...b.slice(start).map(text => ({ sign: '+' as const, text })),
  ];
}

/** What the call's input so far changes, when it names a file. */
export function liveChange(name: string, input: unknown): LiveChange | undefined {
  const i = input && typeof input === 'object' && !Array.isArray(input) ? input as Record<string, unknown> : {};
  const path = typeof i.file_path === 'string' ? i.file_path : '';
  if (!path) return undefined;
  const str = (v: unknown) => typeof v === 'string' ? v : undefined;
  let lines: LiveLine[] = [];
  if (name === 'Write') lines = linesOf(str(i.content) ?? '').map(text => ({ sign: '+', text }));
  else if (name === 'Edit') lines = pair(str(i.old_string) ?? '', str(i.new_string));
  else if (name === 'MultiEdit' && Array.isArray(i.edits)) {
    for (const e of i.edits) {
      const edit = e && typeof e === 'object' ? e as Record<string, unknown> : {};
      lines.push(...pair(str(edit.old_string) ?? '', str(edit.new_string)));
    }
  }
  let added = 0, removed = 0;
  for (const line of lines) { if (line.sign === '+') added++; else if (line.sign === '-') removed++; }
  return { path, lines, added, removed };
}

/** The newest lines of a change, within PATCH_LIMIT characters and `count` lines, and how many came before them. */
export function tailLines(lines: readonly LiveLine[], count: number): { shown: LiveLine[]; before: number } {
  let start = Math.max(0, lines.length - count), size = 0;
  for (let k = lines.length - 1; k >= start; k--) {
    size += lines[k].text.length + 2;
    if (size > PATCH_LIMIT) { start = k + 1; break; }
  }
  return { shown: lines.slice(start), before: start };
}

/** A call being written as the call line it will settle into: running, with its change so far. */
export function liveEntry(edit: LiveEdit): ToolEntry & { live: LiveChange | undefined } {
  const input = parsePartialJson(edit.text);
  const change = liveChange(edit.name, input);
  const path = change?.path;
  return {
    id: edit.id, name: edit.name, status: 'running',
    input: path ? { file_path: path } : {},
    ...(change && { diff: { added: change.added, removed: change.removed, files: [change.path] } }),
    live: change,
  };
}
