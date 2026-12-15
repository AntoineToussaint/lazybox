// The desktop's fetch to its Runners goes through the host's one shared HTTP
// client (apps/desktop/src/runner-fetch.ts, src-tauri/src/runner_http.rs),
// not tauri-plugin-http, which built a new connection for every request.
// Here the host is a fake behind Tauri's invoke.
import test from 'node:test';
import assert from 'node:assert/strict';

type Call = { command: string; args: unknown; options?: { headers?: Record<string, string> } };
function fakeHost(answer: (call: Call) => unknown) {
  const calls: Call[] = [];
  (globalThis as unknown as { window: unknown }).window = { __TAURI_INTERNALS__: { invoke: async (command: string, args: unknown, options?: Call['options']) => { const call = { command, args, options }; calls.push(call); return answer(call); } } };
  return calls;
}
const { runnerFetch } = await import('../apps/desktop/src/runner-fetch.ts');

test('a request goes to the host with its method, address, headers and body, and its streamed body comes back piece by piece', async () => {
  const pieces = [[104, 105, 0], [33, 0], [1]];
  const calls = fakeHost(({ command }) => {
    if (command === 'runner_fetch') return { status: 200, statusText: 'OK', headers: [['content-type', 'application/connect+json']], rid: 7 };
    if (command === 'runner_fetch_read_body') return new Uint8Array(pieces.shift()!).buffer;
  });
  const response = await runnerFetch('http://127.0.0.1:4000/lazybox.bench.v1.RunnerService/Info', { method: 'POST', headers: { authorization: 'Bearer t' }, body: '{}' });
  assert.equal(response.status, 200);
  assert.equal(response.headers.get('content-type'), 'application/connect+json');
  assert.equal(await response.text(), 'hi!');
  const sent = calls.find(call => call.command === 'runner_fetch')!;
  const description = JSON.parse(decodeURIComponent(sent.options!.headers!['runner-request']));
  assert.equal(description.method, 'POST');
  assert.equal(description.url, 'http://127.0.0.1:4000/lazybox.bench.v1.RunnerService/Info');
  assert.ok(description.headers.some(([name, value]: [string, string]) => name === 'authorization' && value === 'Bearer t'));
  assert.deepEqual([...new Uint8Array(sent.args as Uint8Array)], [...new TextEncoder().encode('{}')]);
});

test('a request the host could not make fails as a fetch does, and a cancelled one is stopped on the host', async () => {
  fakeHost(({ command }) => { if (command === 'runner_fetch') throw 'connection refused'; });
  await assert.rejects(runnerFetch('http://127.0.0.1:4000/lazybox.bench.v1.RunnerService/Info', { method: 'POST' }), (error: unknown) => error instanceof TypeError && /connection refused/.test(error.message));
  let release!: () => void;
  const calls = fakeHost(({ command }) => command === 'runner_fetch' ? new Promise((_, reject) => { release = () => reject('the request was cancelled'); }) : undefined);
  const control = new AbortController();
  const pending = runnerFetch('http://127.0.0.1:4000/lazybox.bench.v1.RunnerService/Info', { method: 'POST', signal: control.signal });
  await new Promise(resolve => setTimeout(resolve, 0));
  control.abort(); release();
  await assert.rejects(pending, (error: unknown) => error instanceof DOMException && error.name === 'AbortError');
  assert.ok(calls.some(call => call.command === 'runner_fetch_cancel'), 'the host was not told to stop the request');
});

test('completed and cancelled response bodies release listeners on a long-lived signal', async () => {
  const { getEventListeners } = await import('node:events');
  const { signal } = new AbortController();
  fakeHost(({ command }) => command === 'runner_fetch'
    ? { status: 200, statusText: 'OK', headers: [], rid: 7 }
    : new Uint8Array([1]).buffer);
  for (let i = 0; i < 20; i++) {
    const response = await runnerFetch('http://localhost/test', { signal });
    if (i % 2) await response.body!.cancel();
    else await response.text();
  }
  assert.equal(getEventListeners(signal, 'abort').length, 0);
});
