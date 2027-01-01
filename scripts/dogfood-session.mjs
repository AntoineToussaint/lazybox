// The interactive session and the release gate run the same two clients and story.
import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { createServer, testViteCache } from './fixtures/vite-cache.mjs';
import { startPhoneFixture } from './mobile-fixture.mjs';

export async function startDogfoodSession() {
  const phone = await startPhoneFixture();
  let server;
  async function close() {
    // Disconnect the event streams before waiting for Vite's proxy to drain.
    try { await phone.close(); } finally { await server?.close(); }
  }
  try {
    const target = phone.gateway;
    const link = new URL(phone.link);
    const routes = new Map([
      ['/desktop', '/?view=workspace#token=' + phone.f.token],
      ['/phone', link.pathname + link.search + link.hash],
    ]);
    const entry = {
      name: 'dogfood-entry',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          const location = routes.get(req.url);
          if (!location) return next();
          res.writeHead(302, { location, 'cache-control': 'no-store' }).end();
        });
      },
    };
    server = await createServer({
      ...testViteCache(import.meta.url), configFile: false,
      root: fileURLToPath(new URL('../apps/web', import.meta.url)), plugins: [entry, react()],
      server: { host: '127.0.0.1', port: 0, proxy: {
        '/lazybox.bench.v1.RunnerService/': { target }, '/remote/v1/': { target },
      } },
    });
    await server.listen();
    const origin = 'http://127.0.0.1:' + server.httpServer.address().port;
    phone.f.remote.phoneUrl = origin;
    return {
      desktop: origin + '/desktop',
      mobile: origin + '/phone',
      fixture: phone.f, close,
    };
  } catch (error) {
    await close();
    throw error;
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const session = await startDogfoodSession();
  console.log('Simulated Runner and agents. Open each link in its own browser window.');
  console.log('Desktop', session.desktop);
  console.log('Phone', session.mobile);
  console.log('Pair the phone and approve Bump dependencies. Check the result on desktop.');
  const stop = async () => {
    clearTimeout(expiry);
    await session.close();
  };
  const expiry = setTimeout(stop, 30 * 60_000);
  process.once('SIGTERM', stop);
  process.once('SIGINT', stop);
}
