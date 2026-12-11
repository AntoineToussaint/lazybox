import type { Extension } from '@lazybox/protocol';
import type { ViewStateStore } from '@lazybox/platform';
import type { ExtensionPanelChoice } from './PanelRegistry';

export type ExtensionPanelLink = { choice: ExtensionPanelChoice; title: string; icon: string; extension: string };

/** The same runnable panels in the workspace menus and command search. Review keeps the old grants. */
export function extensionPanelLinks(extensions: readonly Extension[] = []): ExtensionPanelLink[] {
  return extensions.filter(extension => extension.state === 'enabled' || extension.state === 'review')
    .flatMap(extension => extension.panels.map(panel => ({
      choice: { id: extension.id, panel: panel.id }, title: panel.title,
      icon: panel.icon || 'puzzle', extension: extension.name || extension.id,
    }))).sort((a, b) => a.title.localeCompare(b.title) || a.extension.localeCompare(b.extension));
}

export const extensionChoiceKey = (store?: ViewStateStore) => store ? `${store.key}:extension` : '';

/** Shared with the panel so reopening a named extension focuses its saved container. */
export function readExtensionChoice(store?: ViewStateStore): ExtensionPanelChoice | undefined {
  try {
    const value = JSON.parse(store?.getItem(extensionChoiceKey(store)) || 'null');
    return value && typeof value.id === 'string' ? { id: value.id, panel: typeof value.panel === 'string' ? value.panel : '' } : undefined;
  } catch { return undefined; }
}
