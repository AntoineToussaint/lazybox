// No view shows a failure in the transport's own words ("ConnectError:
// [unavailable] Runner unreachable: error sending request for url …"): every
// failure a person reads goes through humanError, and a panel's failed poll
// through panelError (human-error.ts), which keeps a Runner briefly away off
// the screen. This catches the shapes that put String(error) on screen.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Code, ConnectError } from '@connectrpc/connect';
import { humanError, panelError } from '../packages/surfaces/src/human-error.ts';

const ERROR = String.raw`(?:e|error|err|failure|reason|refusal)`;
const shapes: [string, RegExp][] = [
  ['a setter, onError or notice given String(error)', new RegExp(String.raw`\b(?:set[A-Z]\w*|onError|showMenuNotice|showToast)\(String\(${ERROR}\)`)],
  ['String(error) in a template a setter shows', new RegExp(String.raw`\b(?:set[A-Z]\w*|onError|showMenuNotice|showToast)\([^;]*\$\{String\(${ERROR}\)`)],
  ['a stream status carrying the error', /Disconnected: \$\{/],
];

function sources(root: string): string[] {
  return readdirSync(root).flatMap(name => {
    const path = join(root, name);
    if (statSync(path).isDirectory()) return sources(path);
    return /\.(ts|tsx)$/.test(name) ? [path] : [];
  });
}

test('no view shows a failure in the transport’s own words', () => {
  const found: string[] = [];
  for (const file of sources(fileURLToPath(new URL('../packages/surfaces/src', import.meta.url)))) {
    readFileSync(file, 'utf8').split('\n').forEach((line, index) => {
      for (const [what, shape] of shapes) if (shape.test(line)) found.push(`${file.split('/src/').at(-1)}:${index + 1}: ${what}`);
    });
  }
  assert.deepEqual(found, [], 'use humanError (or panelError for a poll) instead');
});

test('a panel keeps quiet about a Runner briefly away, and says anything else in plain words', () => {
  const away = new ConnectError('Runner unreachable', Code.Unavailable, undefined, undefined, new TypeError('error sending request for url (http://localhost:58422/…)'));
  assert.equal(panelError(away), '');
  assert.equal(panelError(new ConnectError('slow', Code.DeadlineExceeded)), '');
  assert.equal(panelError(new ConnectError('gone', Code.Canceled)), '');
  assert.equal(panelError(new ConnectError('workspace not found', Code.NotFound)), 'workspace not found');
  assert.doesNotMatch(humanError(away), /error sending request|localhost/);
});
