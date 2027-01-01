// Serve the checkout's actual web client against the UI gates' disposable Runner.
import { fileURLToPath, pathToFileURL } from 'node:url';
import { createServer } from 'vite';
import react from '@vitejs/plugin-react';
import { startRunnerFixture } from './fixtures/runner-ui.mjs';
import { testViteCache } from './fixtures/vite-cache.mjs';

export async function startLab(port = 0, serve = createServer) {
  const fixture = await startRunnerFixture();
  let server;
  async function close() {
    try { await server?.close(); } finally { await fixture.close(); }
  }
  try {
    const session = fixture.sessions[0];
    fixture.runnerSettings.developer = { mode: 'on', experiments: [] };
    const initial = new URLSearchParams({ view: 'workspace', collection: session.collectionId, session: session.id });
    server = await serve({
      ...testViteCache(import.meta.url), configFile: false, envDir: false,
      root: fileURLToPath(new URL('../apps/web', import.meta.url)),
      plugins: [react(), {
        name: 'lazybox-ui-lab',
        transformIndexHtml() {
          return [{ tag: 'script', injectTo: 'head-prepend', children:
            "sessionStorage.setItem('runner-token'," + JSON.stringify(fixture.token) + ");" +
            "if (!location.search) history.replaceState(null,'','?" + initial + "');" +
            '(' + diagnostics.toString() + ')();' }];
        },
      }],
      server: { host: '127.0.0.1', port, strictPort: true, cors: false,
        proxy: { '/lazybox.bench.v1.RunnerService/': { target: fixture.url } } },
    });
    await server.listen();
    return { url: 'http://127.0.0.1:' + server.httpServer.address().port, close };
  } catch (error) { await close(); throw error; }
}

// Never collect request bodies, headers or the query string.
function diagnostics() {
  const panel = document.createElement('details');
  panel.style.cssText = 'position:fixed;bottom:6px;left:50%;transform:translateX(-50%);z-index:2147483647;background:#19202b;color:#fff;font:12px/1.5 monospace;padding:4px 10px;border:1px solid #648597;border-radius:8px;max-width:90vw';
  const label = document.createElement('summary');
  label.style.cursor = 'pointer';
  label.title = 'Hide or restore with Alt+Shift+L';
  addEventListener('keydown', event => {
    if (event.altKey && event.shiftKey && event.code === 'KeyL') {
      event.preventDefault();
      panel.hidden = !panel.hidden;
    }
  });
  const output = document.createElement('pre');
  output.style.cssText = 'max-height:40vh;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere';
  const errors = [], calls = [];
  function render() {
    label.textContent = 'UI lab · Simulated' + (errors.length ? ' · Errors (' + errors.length + ')' : '');
    output.textContent = [innerWidth + ' × ' + innerHeight, 'Console errors', ...errors, 'Recent simulated Runner calls', ...calls].join('\n');
  }
  function record(list, message) {
    list.unshift(String(message).slice(0, 300));
    list.length = Math.min(list.length, 12);
    render();
  }
  panel.append(label, output);
  addEventListener('DOMContentLoaded', () => document.body.append(panel));
  addEventListener('resize', render);
  addEventListener('error', e => record(errors, e.message));
  addEventListener('unhandledrejection', e => record(errors, e.reason));
  const log = console.error;
  console.error = (...args) => { log(...args); record(errors, args.join(' ')); };
  const original = window.fetch;
  window.fetch = async (input, options) => {
    const path = new URL(input instanceof Request ? input.url : input, location.href).pathname;
    const method = path.match(/^\/lazybox\.bench\.v1\.RunnerService\/(\w+)$/)?.[1];
    try {
      const response = await original(input, options);
      // A missing delivery contract is a normal 400. Keep all RPC statuses
      // in the call history and surface server failures separately.
      if (method) {
        record(calls, response.status + ' ' + method);
        if (response.status >= 500) record(errors, response.status + ' ' + method);
      }
      return response;
    } catch (error) {
      if (method && error?.name !== 'AbortError') record(errors, 'Network failure · ' + method);
      throw error;
    }
  };
  render();
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const lab = await startLab(Number(process.env.LAZYBOX_PORT || 0));
  console.log('Lazybox UI lab · simulated Runner at ' + lab.url);
  for (const signal of ['SIGTERM', 'SIGINT']) process.once(signal, lab.close);
}
