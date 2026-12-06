import test from 'node:test';
import assert from 'node:assert/strict';
import { selected } from './ci-changes.mjs';

test('a desktop-only change runs the desktop checks on a pull request, and nothing else extra', () => {
  assert.deepEqual(selected(['apps/desktop/src-tauri/src/runner_http.rs']), { desktop: true, launcher: false, race: false });
  assert.equal(selected(['tools/lazybox-snippets/src/main.rs']).desktop, true);
});

test('a launcher script change runs the macOS launcher suite; a restart package change runs the race checks', () => {
  assert.deepEqual(selected(['scripts/environments.mjs']), { desktop: false, launcher: true, race: false });
  assert.equal(selected(['scripts/release/install.mjs']).launcher, true);
  assert.deepEqual(selected(['services/runner/code/internal/sessionhost/host.go']), { desktop: false, launcher: false, race: true });
  assert.equal(selected(['services/runner/code/internal/runner/engine/held.go']).race, true);
});

test('a change to what drives every check runs them all; an unrelated one runs none', () => {
  assert.deepEqual(selected(['Makefile']), { desktop: true, launcher: true, race: true });
  assert.deepEqual(selected(['.github/workflows/ci.yml']), { desktop: true, launcher: true, race: true });
  assert.deepEqual(selected(['packages/surfaces/src/AgentWindow.tsx', 'docs/guides/chat.md']), { desktop: false, launcher: false, race: false });
  assert.deepEqual(selected([]), { desktop: false, launcher: false, race: false });
});
