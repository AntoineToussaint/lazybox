import assert from 'node:assert/strict';
import test from 'node:test';
import { ScenarioClock } from '../scenarios/lib/clock.ts';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';

test('scenario dates stay local to the fixture even beyond the browser timer range', async t => {
  const realNow = Date.now;
  const clock = new ScenarioClock(realNow() - 30 * 86_400_000);
  assert.equal(Date.now, realNow);
  const fixture = await startRunnerFixture(() => clock.now);
  t.after(() => fixture.close());
  const profile = fixture.profiles.find(p => p.id === 'codex-default');
  assert.equal(profile.availability.observedAtUnixMillis, clock.ms());
  clock.advance(60_000);
  assert.equal(Date.now, realNow);
  assert.equal(clock.now, clock.start + 60_000);
});
