import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { SDKMessage } from '@anthropic-ai/claude-agent-sdk';
import { LIMIT, LiveToolInput, THROTTLE_MS } from './live-input.js';
import { NativeStatus } from './status.js';

const message = (value: object) => value as SDKMessage;
const stream = (event: object, parent_tool_use_id?: string) => message({ type: 'stream_event', parent_tool_use_id, event });

test('an edit’s input is forwarded at most once per interval, every chunk in order, the rest when the block ends', () => {
  let now = 0;
  const live = new LiveToolInput(() => now);
  live.start(1, { type: 'tool_use', id: 'call-1', name: 'Edit' });
  assert.deepEqual(live.delta(1, '{"file_'), { id: 'call-1', name: 'Edit', offset: 0, delta: '{"file_' });
  now += 10;
  assert.equal(live.delta(1, 'path":"a.go",'), undefined);
  assert.equal(live.delta(1, '"old_string":"x'), undefined);
  now += THROTTLE_MS;
  assert.deepEqual(live.delta(1, '",'), { id: 'call-1', name: 'Edit', offset: 7, delta: 'path":"a.go","old_string":"x",' });
  now += 1;
  assert.equal(live.delta(1, '"new_string":"y"}'), undefined);
  assert.deepEqual(live.stop(1), { id: 'call-1', name: 'Edit', offset: 37, delta: '"new_string":"y"}' });
  assert.equal(live.delta(1, 'late'), undefined, 'a stopped block is forgotten');
});

test('only Edit, MultiEdit and Write are followed', () => {
  const live = new LiveToolInput(() => 0);
  live.start(0, { type: 'tool_use', id: 'bash', name: 'Bash' });
  live.start(1, { type: 'text' });
  assert.equal(live.delta(0, '{"command":"ls"}'), undefined);
  assert.equal(live.stop(0), undefined);
  for (const name of ['MultiEdit', 'Write']) {
    live.start(2, { type: 'tool_use', id: name, name });
    assert.equal(live.delta(2, '{')?.id, name);
  }
});

test('one call forwards at most LIMIT characters, then says it stopped', () => {
  let now = 0;
  const live = new LiveToolInput(() => now);
  live.start(0, { type: 'tool_use', id: 'big', name: 'Write' });
  let forwarded = 0, last;
  for (let i = 0; i < 100; i++) {
    now += THROTTLE_MS;
    const out = live.delta(0, 'x'.repeat(4096));
    if (out) { assert.equal(out.offset, forwarded); forwarded += out.delta.length; last = out; }
  }
  assert.equal(forwarded, LIMIT);
  assert.equal(last?.truncated, true);
  assert.equal(live.delta(0, 'more'), undefined);
  assert.equal(live.stop(0), undefined);
});

test('the main agent’s edit streams as a live event; a sub-agent’s does not', () => {
  let now = 0;
  const status = new NativeStatus(() => now);
  status.normalize(stream({ type: 'content_block_start', index: 0, content_block: { type: 'tool_use', id: 'edit-1', name: 'Write', input: {} } }));
  const [live] = status.normalize(stream({ type: 'content_block_delta', index: 0, delta: { type: 'input_json_delta', partial_json: '{"file_path":"a' } }));
  assert.equal(live.type, 'tool_input_live');
  assert.deepEqual(live.data, { id: 'edit-1', name: 'Write', offset: 0, delta: '{"file_path":"a' });
  now += 1;
  assert.deepEqual(status.normalize(stream({ type: 'content_block_delta', index: 0, delta: { type: 'input_json_delta', partial_json: '.go"}' } })), []);
  const stopped = status.normalize(stream({ type: 'content_block_stop', index: 0 }));
  assert.deepEqual(stopped.map(e => e.data), [{ id: 'edit-1', name: 'Write', offset: 15, delta: '.go"}' }]);

  status.normalize(stream({ type: 'content_block_start', index: 0, content_block: { type: 'tool_use', id: 'child-edit', name: 'Edit', input: {} } }, 'task'));
  const child = status.normalize(stream({ type: 'content_block_delta', index: 0, delta: { type: 'input_json_delta', partial_json: '{"file_path":"b' } }, 'task'));
  assert.ok(!child.some(e => e.type === 'tool_input_live'));
});
