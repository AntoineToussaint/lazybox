// The browsers the UI suites launch: Playwright's, with every page reporting
// macOS when the suites run on another host (CI runs them on Linux).
//
// Lazybox V2 is a macOS app and the suites test its macOS behaviour: they press
// `Meta` for ⌘ and read ⌘ and ⌥ in hints. The app reads the platform from
// `navigator.platform` (Monaco from `navigator.userAgent`), as it must in a real
// non-Mac browser, so on Linux the same page would switch ⌘ to Ctrl. Off macOS,
// every context these browsers open runs an init script, before the page's own,
// that makes those report a Mac. On a Mac nothing changes. The browser's own
// clipboard and undo keys still follow the host: press `ControlOrMeta+V` there.
//
//   import { webkit, chromium, expect } from './fixtures/playwright.mjs';
import { webkit as playwrightWebkit, chromium as playwrightChromium } from '@playwright/test';
import { cpSync, mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join } from 'node:path';

export { devices, expect } from '@playwright/test';

/** Runs in the page before its scripts: the platform and user agent say macOS. */
function reportMac() {
  const mac = value => value.replace(/\((?:X11; )?Linux [^)]*\)/, '(Macintosh; Intel Mac OS X 10_15_7)');
  const define = (name, value) => Object.defineProperty(Navigator.prototype, name, { configurable: true, enumerable: true, get: () => value });
  define('platform', 'MacIntel');
  define('userAgent', mac(navigator.userAgent));
  define('appVersion', mac(navigator.appVersion));
}

// When a UI gate fails, it leaves evidence that explains it: a Playwright trace
// of every browser context (actions, DOM snapshots, screencast, console and
// network), plus each page's final screenshot, DOM and accessibility tree.
// Every context records a trace; closing it writes trace and final state to a
// private staging folder, and only a run that exits non-zero moves them to
// $LAZYBOX_UI_EVIDENCE (the gate runner sets it per gate and attempt), else
// .cache/ui-failures/<suite>/. A passing run deletes them. Capturing never
// fails a gate: every step is bounded and its error only noted on stderr.
// RELEASE_GATES.md, "When a UI gate fails: its evidence".
/**
 * Records evidence for every context the browsers it is given open, staged
 * privately until `finish(exitCode)`: kept in `evidenceDir` for a failing exit,
 * deleted otherwise. Exported for its test (scripts/ui-evidence.test.ts).
 */
export function evidenceRecorder({ evidenceDir, full = false, staging = mkdtempSync(join(tmpdir(), 'lazybox-ui-evidence-')), log = message => process.stderr.write(message), stepMs = 5000 }) {
  let contexts = 0;
  /** A step of evidence capture: bounded, and never the gate's failure. */
  const bounded = async (what, work, ms = stepMs) => {
    let timer;
    try { return await Promise.race([work(), new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('timed out')), ms); })]); }
    catch (error) { log(`evidence: ${what}: ${error.message}\n`); }
    finally { clearTimeout(timer); }
  };
  /** Writes one context's trace and its pages' final state to its staging folder. */
  const keep = async (context, folder) => {
    for (const [index, page] of context.pages().entries()) {
      if (page.isClosed()) continue;
      const name = join(folder, `page-${index + 1}`);
      await bounded('screenshot', () => page.screenshot({ path: `${name}.png`, timeout: 4000 }));
      await bounded('DOM', async () => writeFileSync(`${name}.html`, await page.content()));
      await bounded('accessibility tree', async () => writeFileSync(`${name}.aria.yml`, `# ${page.url()}\n${await page.locator('body').ariaSnapshot({ timeout: 4000 })}\n`));
    }
    await bounded('trace', () => context.tracing.stop({ path: join(folder, 'trace.zip') }), stepMs * 4);
  };
  return {
    staging,
    record(browser) {
      const newContext = browser.newContext.bind(browser), close = browser.close.bind(browser), open = new Set();
      browser.newContext = async (...options) => {
        const context = await newContext(...options), folder = join(staging, `context-${++contexts}`);
        mkdirSync(folder, { recursive: true });
        // Lean by default: every action with its timing and wait log, console,
        // network and page errors. A DOM snapshot of every action (`full`) cost
        // passing suites a fifth to a quarter of their time, so the gate runner
        // asks for it only on a retry, which runs only after a failure.
        await bounded('start trace', () => context.tracing.start({ screenshots: false, snapshots: full }));
        const closeContext = context.close.bind(context);
        let kept;
        const settle = () => (kept ??= keep(context, folder).finally(() => open.delete(settle)));
        open.add(settle);
        context.close = async (...args) => { await settle(); return closeContext(...args); };
        return context;
      };
      browser.close = async (...args) => { await Promise.all([...open].map(settle => settle())); return close(...args); };
      return browser;
    },
    /** Synchronous: it runs in the process's exit handler. */
    finish(code) {
      try {
        if (code !== 0 && readdirSync(staging).length) {
          rmSync(evidenceDir, { recursive: true, force: true });
          mkdirSync(dirname(evidenceDir), { recursive: true });
          cpSync(staging, evidenceDir, { recursive: true });
          log(`UI failure evidence: ${evidenceDir} (open a trace with: npx playwright show-trace <file>)\n`);
        }
      } catch (error) { log(`UI failure evidence was not kept: ${error.message}\n`); }
      rmSync(staging, { recursive: true, force: true });
    },
  };
}

const recorder = evidenceRecorder({ evidenceDir: process.env.LAZYBOX_UI_EVIDENCE || join('.cache', 'ui-failures', basename(process.argv[1] || 'suite', '.mjs')), full: process.env.LAZYBOX_UI_TRACE === 'full' });
process.on('exit', code => recorder.finish(code));

function browserType(type) {
  const mac = process.platform !== 'darwin';
  return new Proxy(type, {
    get(target, name) {
      if (name !== 'launch') { const value = Reflect.get(target, name, target); return typeof value === 'function' ? value.bind(target) : value; }
      return async (...args) => {
        const browser = await target.launch(...args);
        if (mac) {
          const newContext = browser.newContext.bind(browser);
          // Browser.newPage creates its context through newContext, so both get the script.
          browser.newContext = async (...options) => { const context = await newContext(...options); await context.addInitScript(reportMac); return context; };
        }
        return recorder.record(browser);
      };
    },
  });
}

export const webkit = browserType(playwrightWebkit);
export const chromium = browserType(playwrightChromium);
