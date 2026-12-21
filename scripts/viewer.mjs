import { spawnSync } from 'node:child_process';
import { createServer } from 'vite';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const endpointPath = process.env.LAZYBOX_V2_ENDPOINT;
if (!endpointPath) throw new Error('Set LAZYBOX_V2_ENDPOINT to the Runner endpoint file');
const endpoint = JSON.parse(readFileSync(endpointPath, 'utf8'));
const server = await createServer({ root: fileURLToPath(new URL('../apps/web', import.meta.url)), server: { host: '127.0.0.1', port: 0 } });
await server.listen();
const address = server.httpServer.address();
const wand = process.env.VIEW === 'wand';
const url = `http://127.0.0.1:${address.port}/${wand ? '?view=wand' : ''}#token=${endpoint.token}`;

// Use the normal fragment sign-in. Pass the private URL via stdin so it
// stays out of process arguments and the console when auto-opening on Mac.
function openOnMac() {
  const script = `
    ObjC.import('AppKit');
    const data = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
    const link = $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding);
    if (!$.NSWorkspace.sharedWorkspace.openURL($.NSURL.URLWithString(link))) {
      throw new Error('Browser launch failed');
    }
  `;
  return spawnSync('/usr/bin/osascript', ['-l', 'JavaScript', '-e', script], {
    input: url, timeout: 10000, stdio: ['pipe', 'ignore', 'ignore'],
  }).status === 0;
}

if (wand && process.platform === 'darwin' && process.env.OPEN === '1' && openOnMac()) {
  console.log('Magic wand opened in your default browser. Keep this command running.');
} else {
  console.log(`${wand ? 'Magic wand' : 'Agent window'}: ${url}`);
}
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, async () => { await server.close(); process.exit(); });
