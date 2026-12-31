import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { startPreviewFixture } from './fixtures/preview.mjs';

test('each desktop preview gets fresh onboarding, simulated accounts and a local reply', async () => {
  const identities = new Set<string>();
  for (let launch = 0; launch < 2; launch++) {
    const fixture = await startPreviewFixture();
    try {
      const endpoint = JSON.parse(await readFile(fixture.endpoint, 'utf8'));
      assert.match(endpoint.runnerId, /^[a-zA-Z0-9]{16,128}$/);
      identities.add(endpoint.runnerId);
      assert.equal(fixture.sessions.length, 0);
      assert.equal(fixture.collections.length, 0);
      assert.equal(fixture.github.state, 'connected');
      assert.ok(fixture.availability.claude.installed && fixture.availability.codex.installed);
      const id = 'preview-session';
      fixture.sessions.push({ id, status: 'running' });
      const channel = fixture.openEvents(id);
      const response = await fetch(endpoint.url + '/lazybox.bench.v1.RunnerService/Apply', {
        method: 'POST', headers: { authorization: 'Bearer ' + endpoint.token, 'content-type': 'application/json' },
        body: JSON.stringify({ sessionId: id, operationId: 'example', message: { text: 'Suggest three tasks' } }),
      });
      assert.ok(response.ok, await response.text());
      assert.deepEqual(channel.events.map(row => row.event.type), ['operation_accepted', 'turn_started', 'message_delta', 'turn_ended']);
      assert.match(channel.events[2].event.text, /No agent ran/);
    } finally {
      await fixture.close();
    }
    await assert.rejects(readFile(fixture.endpoint), { code: 'ENOENT' });
  }
  assert.equal(identities.size, 2);
});
