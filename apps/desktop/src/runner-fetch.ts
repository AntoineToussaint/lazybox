import { invoke } from '@tauri-apps/api/core';

/**
 * The window's fetch to its Runners, through the host's one shared HTTP client
 * (src-tauri/src/runner_http.rs): connections are kept alive and reused, and
 * one that cannot be opened fails within seconds. tauri-plugin-http's fetch
 * built a new client, so a new connection, for every request. Same request
 * and response shapes as a browser fetch, streamed bodies included (the
 * Connect transport reads server streams piece by piece).
 */
export const runnerFetch: typeof globalThis.fetch = async (input, init) => {
  // This Request only serializes the payload. Do not subscribe a second
  // dependent signal to the caller's (often window-lifetime) controller.
  const signal = init?.signal === undefined && input instanceof Request ? input.signal : init?.signal;
  const request = new Request(input, { ...init, signal: null });
  if (signal?.aborted) throw new DOMException('The request was cancelled', 'AbortError');
  const id = crypto.randomUUID();
  const body = new Uint8Array(await request.arrayBuffer());
  if (signal?.aborted) throw new DOMException('The request was cancelled', 'AbortError');
  const description = JSON.stringify({ id, method: request.method, url: request.url, headers: [...request.headers.entries()] });
  const cancel = () => { void invoke('runner_fetch_cancel', { id }).catch(() => {}); };
  signal?.addEventListener('abort', cancel, { once: true });
  let answer: { status: number; statusText: string; headers: [string, string][]; rid: number };
  try {
    answer = await invoke('runner_fetch', body, { headers: { 'runner-request': encodeURIComponent(description) } });
  } catch (error) {
    if (signal?.aborted) throw new DOMException('The request was cancelled', 'AbortError');
    // What the host could not do, as a failed fetch says it: a TypeError.
    throw new TypeError(typeof error === 'string' ? error : 'fetch failed');
  } finally { signal?.removeEventListener('abort', cancel); }
  let dropped = false;
  let onAbort: (() => void) | undefined;
  const finish = () => {
    dropped = true;
    if (onAbort) signal?.removeEventListener('abort', onAbort);
    onAbort = undefined;
  };
  const drop = () => { if (dropped) return; finish(); void invoke('runner_fetch_cancel_body', { rid: answer.rid }).catch(() => {}); };
  if (signal?.aborted) { drop(); throw new DOMException('The request was cancelled', 'AbortError'); }
  const empty = [101, 103, 204, 205, 304].includes(answer.status);
  if (empty) drop();
  const stream = empty ? null : new ReadableStream<Uint8Array>({
    start: controller => {
      onAbort = () => { controller.error(new DOMException('The request was cancelled', 'AbortError')); drop(); };
      signal?.addEventListener('abort', onAbort, { once: true });
    },
    pull: async controller => {
      let piece: Uint8Array;
      try { piece = new Uint8Array(await invoke<ArrayBuffer>('runner_fetch_read_body', { rid: answer.rid })); }
      catch (error) { controller.error(new TypeError(typeof error === 'string' ? error : 'the connection was reset')); drop(); return; }
      if (dropped) return;
      // The last byte says whether the body is over (1) or goes on (0).
      if (piece[piece.length - 1] === 1) { finish(); controller.close(); return; }
      controller.enqueue(piece.slice(0, piece.length - 1));
    },
    cancel: drop,
  });
  return new Response(stream, { status: answer.status, statusText: answer.statusText, headers: answer.headers });
};
