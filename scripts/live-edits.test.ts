import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyLiveInput, endLiveEdits, liveChange, liveEntry, NO_LIVE_EDITS, parsePartialJson, settleLiveEdits, settlingRecords, tailLines, type LiveEdits } from '../packages/surfaces/src/live-edits.ts';
import { PATCH_LIMIT } from '../packages/surfaces/src/tool-lines.ts';

const chunk = (id: string, offset: number, delta: string, name = 'Edit', extra = {}) => ({ id, name, offset, delta, ...extra });
const feed = (text: string, name = 'Edit', id = 'call-1', size = 7): LiveEdits => {
  let state = NO_LIVE_EDITS;
  for (let at = 0; at < text.length; at += size) state = applyLiveInput(state, chunk(id, at, text.slice(at, at + size), name));
  return state;
};

test('unfinished JSON reads as far as it goes, at every cut', () => {
  const whole = { file_path: '/w/a.go', old_string: 'a "quoted"\n\tline é', new_string: 'b\\cé\n', n: 12, ok: true, edits: [{ old_string: 'x', new_string: 'y' }] };
  const text = JSON.stringify(whole);
  for (let cut = 0; cut <= text.length; cut++) {
    const value = parsePartialJson(text.slice(0, cut)) as Record<string, any> | undefined;
    if (value === undefined) { assert.ok(cut < 2, `nothing read at ${cut}`); continue; }
    for (const [key, got] of Object.entries(value)) {
      const want = (whole as Record<string, any>)[key];
      if (typeof want === 'string') assert.ok(want.startsWith(got), `${key} at ${cut}: ${JSON.stringify(got)}`);
      else if (typeof want !== 'object') assert.equal(got, want, `${key} at ${cut}`);
    }
  }
  assert.deepEqual(parsePartialJson(text), whole);
  assert.deepEqual(parsePartialJson('{"a":"x\\'), { a: 'x' }, 'an escape cut in half is left out');
  assert.deepEqual(parsePartialJson('{"a":"\\u00'), { a: '' });
  assert.deepEqual(parsePartialJson('{"n":12'), {}, 'a number still being written is left out');
  assert.deepEqual(parsePartialJson('{"file_pa'), {}, 'an unfinished key is left out');
  assert.equal(parsePartialJson('not json'), undefined);
});

test('a Write grows line by line; an Edit shows what it removes, then what it adds', () => {
  const write = liveEntry(feed(JSON.stringify({ file_path: '/w/new.ts', content: 'one\ntwo\nthr' }), 'Write').edits[0]);
  assert.deepEqual(write.live?.lines, [{ sign: '+', text: 'one' }, { sign: '+', text: 'two' }, { sign: '+', text: 'thr' }]);
  assert.deepEqual(write.diff, { added: 3, removed: 0, files: ['/w/new.ts'] });
  assert.equal(write.status, 'running');
  assert.deepEqual(write.input, { file_path: '/w/new.ts' }, 'the call’s input is never shown as JSON');

  const before = '{"file_path":"/w/a.go","old_string":"keep\\nold one\\nold two","new_string":"keep\\nnew';
  const removing = liveChange('Edit', parsePartialJson(before.slice(0, before.indexOf(',"new_string'))));
  assert.deepEqual(removing?.lines.map(l => l.sign + l.text), ['-keep', '-old one', '-old two']);
  const adding = liveChange('Edit', parsePartialJson(before));
  assert.deepEqual(adding?.lines.map(l => l.sign + l.text), [' keep', '-old one', '-old two', '+new'], 'the shared start is context, the line being written is added');
  assert.equal(adding?.added, 1); assert.equal(adding?.removed, 2);

  const multi = liveChange('MultiEdit', parsePartialJson('{"file_path":"/w/m.go","edits":[{"old_string":"a","new_string":"b"},{"old_string":"c"'));
  assert.deepEqual(multi?.lines.map(l => l.sign + l.text), ['-a', '+b', '-c']);
  assert.equal(liveChange('Edit', parsePartialJson('{"old_string":"a"')), undefined, 'no file named yet: nothing to show');
});

test('chunks join in order; a missed one stops the preview; a late joiner shows nothing; a repeat is ignored', () => {
  let state = applyLiveInput(NO_LIVE_EDITS, chunk('c', 0, '{"file_path":'));
  state = applyLiveInput(state, chunk('c', 13, '"/w/a.go"'));
  assert.equal(state.edits[0].text, '{"file_path":"/w/a.go"');
  assert.equal(applyLiveInput(state, chunk('c', 13, '"/w/a.go"')), state, 'a chunk already held changes nothing');
  const gap = applyLiveInput(state, chunk('c', 40, 'x'));
  assert.equal(gap.edits[0].broken, true);
  assert.equal(applyLiveInput(gap, chunk('c', 22, ',')), gap, 'a broken preview stops growing');
  assert.equal(applyLiveInput(NO_LIVE_EDITS, chunk('late', 50, 'x')), NO_LIVE_EDITS, 'joined in the middle of a call');
  assert.equal(applyLiveInput(NO_LIVE_EDITS, chunk('bash', 0, '{', 'Bash')), NO_LIVE_EDITS, 'only edits are previewed');
  const truncated = applyLiveInput(state, chunk('c', 22, ',', 'Edit', { truncated: true }));
  assert.equal(truncated.edits[0].truncated, true);
  assert.equal(applyLiveInput(truncated, chunk('c', 23, 'x')), truncated);
});

test('a recorded call settles its preview, and a late chunk of it is dropped; a turn’s end settles every one', () => {
  let state = applyLiveInput(applyLiveInput(NO_LIVE_EDITS, chunk('a', 0, '{')), chunk('b', 0, '{'));
  state = settleLiveEdits(state, ['a', 'unrelated']);
  assert.deepEqual(state.edits.map(e => e.id), ['b']);
  assert.equal(applyLiveInput(state, chunk('a', 0, '{')), state, 'a chunk after the record is late');
  assert.equal(settleLiveEdits(state, ['unrelated']), state);
  const ended = endLiveEdits(state);
  assert.deepEqual(ended.edits, []);
  assert.ok(ended.settled.includes('b'));
});

test('the records that settle previews: a call’s tool activity, the main agent’s turn end', () => {
  const record = (type: string, data: object = {}, agentId = '') => ({ event: { type, agentId, providerDataJson: new TextEncoder().encode(JSON.stringify(data)) } });
  assert.deepEqual(settlingRecords([record('tool_activity', { type: 'tool_call', id: 'x', status: 'running' }), record('message_delta')]), { ids: ['x'], ended: false });
  assert.deepEqual(settlingRecords([record('turn_ended', {}, 'claude-tool:t')]), { ids: [], ended: false }, 'a sub-agent’s turn is not the conversation’s');
  assert.deepEqual(settlingRecords([record('turn_ended')]), { ids: [], ended: true });
});

test('the newest lines are shown, bounded by PATCH_LIMIT, and say how many came before', () => {
  const lines = Array.from({ length: 20 }, (_, i) => ({ sign: '+' as const, text: `line ${i}` }));
  const { shown, before } = tailLines(lines, 8);
  assert.equal(before, 12); assert.equal(shown[0].text, 'line 12'); assert.equal(shown.at(-1)?.text, 'line 19');
  const long = [{ sign: '+' as const, text: 'x'.repeat(PATCH_LIMIT) }, { sign: '+' as const, text: 'tail' }];
  assert.deepEqual(tailLines(long, 8).shown.map(l => l.text), ['tail']);
});

test('the previews followed at once are bounded: the newest stay', () => {
  let state = NO_LIVE_EDITS;
  for (let i = 0; i < 20; i++) state = applyLiveInput(state, chunk(`c${i}`, 0, '{'));
  assert.equal(state.edits.length, 8);
  assert.equal(state.edits.at(-1)?.id, 'c19');
});
