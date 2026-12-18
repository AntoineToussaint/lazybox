import { bindings, canonicalBinding, isMac } from './actions';

/**
 * Shortcuts the operating system or the browser takes before Lazybox sees
 * them (COMMANDS.md): binding one to an action is allowed, since people
 * remap their systems, but Settings says what the system does with it. These
 * are the systems' defaults: Lazybox cannot read the person's own system
 * settings, so a shortcut they changed there is not known here.
 */
export type SystemEnvironment = {
  mac: boolean;
  /** Lazybox runs in a browser tab, not in its desktop app: the browser's own shortcuts come first. */
  browser: boolean;
};
const MAC: Record<string, string> = {
  'Meta+q': 'macOS quits the app',
  'Meta+Tab': 'macOS switches apps',
  'Meta+Shift+Tab': 'macOS switches apps',
  'Meta+`': 'macOS switches between the app’s windows',
  'Meta+Space': 'macOS opens Spotlight',
  'Meta+Alt+Space': 'macOS opens a Finder search',
  'Ctrl+Space': 'macOS switches the input source, when you have more than one',
  'Ctrl+Meta+Space': 'macOS opens the emoji picker',
  'Meta+h': 'macOS hides the app',
  'Meta+Alt+h': 'macOS hides the other apps',
  'Meta+m': 'macOS minimizes the window',
  'Meta+Alt+Escape': 'macOS opens Force Quit',
  'Ctrl+Meta+q': 'macOS locks the screen',
  'Ctrl+Meta+f': 'macOS makes the window full screen',
  'Meta+Shift+3': 'macOS takes a screenshot',
  'Meta+Shift+4': 'macOS takes a screenshot',
  'Meta+Shift+5': 'macOS opens the screenshot tools',
  'Meta+Alt+d': 'macOS shows or hides the Dock',
  'Ctrl+ArrowUp': 'macOS opens Mission Control',
  'Ctrl+ArrowDown': 'macOS shows the app’s windows',
  'Ctrl+ArrowLeft': 'macOS moves to the Space on the left',
  'Ctrl+ArrowRight': 'macOS moves to the Space on the right',
  F11: 'macOS shows the desktop',
};
const OTHER: Record<string, string> = {
  'Alt+Tab': 'the system switches windows',
  'Alt+Shift+Tab': 'the system switches windows',
  'Alt+F4': 'the system closes the window',
  'Alt+Space': 'the system opens the window menu',
  'Ctrl+Alt+Delete': 'the system takes it',
  'Ctrl+Shift+Escape': 'Windows opens Task Manager',
  'Meta+l': 'the system locks the screen',
  'Meta+d': 'the system shows the desktop',
  'Meta+e': 'Windows opens File Explorer',
  'Meta+r': 'Windows opens Run',
  'Meta+Tab': 'the system opens its window overview',
  'Ctrl+Escape': 'Windows opens the Start menu',
};
/** What a browser keeps for itself, by the letter after ⌘ (Mac) or Ctrl. A page cannot take these. */
const BROWSER: Record<string, string> = {
  t: 'the browser opens a tab',
  n: 'the browser opens a window',
  w: 'the browser closes the tab',
  'Shift+t': 'the browser reopens a closed tab',
  'Shift+n': 'the browser opens a private window',
  'Shift+w': 'the browser closes the window',
  Tab: 'the browser moves to the next tab',
  'Shift+Tab': 'the browser moves to the previous tab',
};
/** True in a browser tab; the desktop app (Tauri) sees every key first. */
export const inBrowserTab = () => typeof window !== 'undefined' && !('__TAURI_INTERNALS__' in window);
export const systemEnvironment = (): SystemEnvironment => ({ mac: isMac, browser: inBrowserTab() });

/**
 * What the system does with one binding, or '' when it is free. Only a
 * single chord can be taken: a sequence (`] ] s`) starts with a plain key.
 */
export function systemUse(binding: string, env: SystemEnvironment): string {
  const key = canonicalBinding(binding);
  if (!key || key.includes(' ')) return '';
  const system = (env.mac ? MAC : OTHER)[key];
  if (system) return system;
  if (!env.browser) return '';
  const mod = env.mac ? 'Meta+' : 'Ctrl+';
  // Ctrl+Tab is the browser's on a Mac too.
  const tab = /^Ctrl\+(Shift\+)?Tab$/.test(key) ? key.slice('Ctrl+'.length) : '';
  const rest = tab || (key.startsWith(mod) ? key.slice(mod.length) : '');
  return rest && BROWSER[rest] ? `in a browser tab, ${BROWSER[rest]}` : '';
}
/** What the system does with a keymap value's alternatives: one sentence per taken binding, each binding named. */
export function systemWarnings(value: string, env: SystemEnvironment): string[] {
  return bindings(value).flatMap(binding => {
    const use = systemUse(binding, env);
    return use ? [`${canonicalBinding(binding)}: ${use}, so Lazybox may never see it.`] : [];
  });
}
