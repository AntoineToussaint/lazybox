import assert from 'node:assert/strict';
import { test } from 'node:test';
import { opinionOptions } from './opinion.js';

test('an opinion has no workspace, resume state, tools, settings or connectors', () => {
  const options = opinionOptions({ cwd: '/fresh', instructions:'short', prompt:'excerpt', model:'sonnet' });
  assert.equal(options.cwd, '/fresh');
  assert.equal(options.model, 'sonnet');
  assert.equal(options.systemPrompt, 'short');
  assert.equal(options.resume, undefined);
  assert.equal(options.persistSession, false);
  assert.deepEqual(options.tools, []);
  assert.deepEqual(options.plugins, []);
  assert.deepEqual(options.settingSources, []);
  assert.deepEqual(options.mcpServers, {});
  assert.equal(options.strictMcpConfig, true);
  assert.equal(options.maxTurns, 1);
});
