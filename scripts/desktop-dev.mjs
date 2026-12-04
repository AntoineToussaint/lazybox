import { spawn } from 'node:child_process';
import { createServer as createHTTPServer } from 'node:http';
import { realpath } from 'node:fs/promises';
import { randomBytes } from 'node:crypto';
import { uiWatcher } from './ui-watch.mjs';

// Every owned supervisor gets its own group: a child may signal its entire
// group during shutdown without terminating the launcher before cleanup.
export function spawnProcessGroup(command, args, options) {
  return spawn(command, args, { ...options, detached: true });
}
import { join } from 'node:path';

// Watchers can handle SIGTERM without exiting. Only the group created by this
// launcher is signalled, with a bounded grace period before forced cleanup.
export async function stopProcessGroup(child, graceMs = 1500, kill = (pid, signal) => process.kill(pid, signal)) {
  if (!child?.pid) return;
  const signal = name => { try { kill(-child.pid, name); return true; } catch (error) { if (error.code === 'ESRCH') return false; if (name === 0 && error.code === 'EPERM') return true; throw error; } };
  if (!signal('SIGTERM')) return;
  const deadline = Date.now() + graceMs;
  while (Date.now() < deadline) {
    if (!signal(0)) return;
    await new Promise(resolve => setTimeout(resolve, 25));
  }
  signal('SIGKILL');
}

// Vite owns UI watching and React refresh; Tauri owns native-shell rebuilding.
// Bind first so both HTTP and HMR use the actual OS-assigned port.
// `still`: no file watching, so nothing is pushed to the page, for a gate that loads the page
// once and must not have it reloaded by an edit elsewhere in the checkout.
export async function startDesktopDevServer(source, { cacheDir, still = false } = {}) {
  const { createServer } = await import('vite');
  const watcher = uiWatcher();
  const nonce = randomBytes(18).toString('base64');
  source = await realpath(source);
  // Scope private paths below this source. A release's *ancestor* may itself
  // be .cache; rejecting that ancestor would reject every UI asset in a stage.
  const sourceGlob = source.replace(/[?*()[\]{}!+@]/g, '\\$&');
  const privatePaths = ['**/.cache/**', '**/.git/**', '**/.env*', '**/runner.config.json', '**/src-tauri/**', '**/*.{pem,crt}'].map(pattern => `${sourceGlob}/${pattern}`);
  // Standalone Vite installs a SIGTERM handler that exits the entire process.
  // Embedding uses middleware mode: this launcher owns HTTP, HMR and shutdown.
  let vite;
  // Tauri sends its policy only with pages it serves itself; Dev's come from
  // here, so this server sends the same policy (devCsp) with every response.
  // Without it Dev enforced nothing, and a page the packaged policy breaks
  // looked fine until a Working build.
  let policy;
  const http = createHTTPServer((request, response) => {
    if (policy) response.setHeader('Content-Security-Policy', policy);
    if (vite) vite.middlewares(request, response);
    else { response.statusCode = 503; response.end('Starting'); }
  });
  const close = async () => {
    await vite?.close();
    http.closeAllConnections();
    await new Promise((resolve, reject) => http.close(error => error && error.code !== 'ERR_SERVER_NOT_RUNNING' ? reject(error) : resolve()));
  };
  try {
    await new Promise((resolve, reject) => { http.once('error', reject); http.listen(0, '127.0.0.1', resolve); });
    const address = http.address();
    if (!address || typeof address === 'string') throw new Error('Desktop development server has no TCP address');
    policy = desktopDevCsp(`http://127.0.0.1:${address.port}`, nonce);
    vite = await createServer({
      ...(cacheDir ? { cacheDir } : {}),
      root: join(source, 'apps/desktop'),
      configFile: join(source, 'apps/desktop/vite.config.ts'),
      html: { cspNonce: nonce },
      server: {
        // Tauri owns native source/build watching. Do not poll its build tree.
        watch: still ? null : { ...watcher.options, ignored: [`${sourceGlob}/apps/desktop/src-tauri/**`, `${sourceGlob}/**/.cache/**`] },
        middlewareMode: { server: http }, hmr: { server: http },
        host: '127.0.0.1', port: address.port,
        // The app bundles its documentation (Help → Documentation): docs/, nothing else.
        fs: { strict: true, allow: ['apps/desktop', 'packages', 'node_modules', 'docs'].map(path => join(source, path)), deny: privatePaths },
      },
    });
    return { vite, server: { httpServer: http, watcher: vite.watcher, close }, url: `http://127.0.0.1:${address.port}`, nonce, watchBackend: watcher.backend };
  } catch (error) { await close(); throw error; }
}

/** The policy Dev's pages run under: the release policy, plus the Vite origin, its HMR socket and its script nonce. */
export function desktopDevCsp(url, nonce) {
  const parsed = new URL(url);
  if (parsed.protocol !== 'http:' || parsed.hostname !== '127.0.0.1' || !parsed.port || parsed.username || parsed.password || parsed.pathname !== '/' || parsed.search || parsed.hash) throw new Error('Expected the resolved loopback development origin');
  if (typeof nonce !== 'string' || !/^[A-Za-z0-9+/]{24}$/.test(nonce)) throw new Error('Expected the development server script nonce');
  return `default-src 'self'; script-src 'self' 'nonce-${nonce}'; connect-src ipc: http://ipc.localhost wss://platform-api.wisprflow.ai ${parsed.origin} ws://${parsed.host}; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; worker-src 'self' blob:; frame-src http://127.0.0.1:*/x/; base-uri 'none'; form-action 'none'`;
}

export function desktopDevConfig(paths, url, nonce) {
  const parsed = new URL(url);
  return {
    identifier: paths.identifier, productName: paths.productName,
    build: { devUrl: parsed.origin },
    app: { security: { devCsp: desktopDevCsp(url, nonce) } },
  };
}
