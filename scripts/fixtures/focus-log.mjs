// What moved the focus and where typed text landed, printed when a gate fails.
//
// Text filled into a field was lost in rare runs of four WebKit gates
// (conversation-tabs, extensions, navigation-snippets, transcript-polish): a
// note, a search, an edited message (the old text was then sent). It
// did not reproduce on demand: not with late frames, late replies, a late
// insertion, a cold cache or a busy machine, nor in a page without the app.
// The next failure says what happened. This changes no outcome: it retries
// nothing, and prints nothing for a gate that passes.
//
// Each event is sent as it happens, so the log is there however the gate ends
// (a failed assertion ends the process before anything can ask the page).

const KEPT = 80;

function watch(binding) {
  const send = window[binding];
  if (typeof send !== 'function' || window.top !== window) return;
  const name = node => node?.tagName ? `${node.tagName.toLowerCase()}[${node.getAttribute('aria-label') || String(node.className).slice(0, 40)}]` : String(node);
  const say = text => { void send(`${performance.now().toFixed(0)}ms ${text}`).catch(() => {}); };
  const focus = HTMLElement.prototype.focus;
  HTMLElement.prototype.focus = function (...args) {
    const by = (new Error().stack || '').split('\n').slice(1, 5).map(line => line.trim().replace(/https?:\/\/[^/]+/, '').replace(/\?[^:]*/, '')).join(' < ');
    say(`focus() ${name(this)} by ${by}`);
    return focus.apply(this, args);
  };
  for (const type of ['focusin', 'focusout']) document.addEventListener(type, event => say(`${type} ${name(event.target)}`), true);
  for (const type of ['beforeinput', 'input']) document.addEventListener(type, event => say(`${type} ${name(event.target)} data=${JSON.stringify(event.data ?? null)} value=${JSON.stringify(String(event.target.value ?? '').slice(0, 60))}`), true);
  new MutationObserver(changes => {
    for (const change of changes) for (const [what, nodes] of [['added', change.addedNodes], ['removed', change.removedNodes]]) for (const node of nodes) {
      const field = node.nodeType === 1 && (node.matches('input[type=search], dialog') ? node : node.querySelector('input[type=search], dialog'));
      if (field) say(`${what} ${name(field)}`);
    }
  }).observe(document, { subtree: true, childList: true });
}

let logs = 0;

/** Logs `page`'s focus and typing, for a failing gate to print. Call it after collectPageErrors, before the page's first navigation. */
export async function logFocus(page) {
  const kept = [], binding = `__lazyboxFocusLog${logs++}`;
  await page.exposeBinding(binding, (_source, line) => { kept.push(line); if (kept.length > KEPT) kept.shift(); });
  await page.addInitScript(watch, binding);
  process.on('exit', code => {
    if (code) console.error(`Focus and typing before the failure (the last ${kept.length}):\n${kept.map(line => '  ' + line).join('\n')}`);
  });
}
