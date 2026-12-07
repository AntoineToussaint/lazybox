import type { RetiredExtension, UpdatedExtension } from '@lazybox/protocol';

/**
 * The extensions Lazybox retired (it no longer ships them) or updated (to the
 * version it ships now) that this window has not shown yet: Settings →
 * Extensions says so once, until dismissed. Seen is one mark, the time of the
 * latest shown, kept per extensions folder, so each Runner's are their own.
 */
const key = (directory: string) => `lazybox:extensions-retired-seen:${directory}`;

export function unseenRetired(retired: readonly RetiredExtension[], seenAt: bigint): RetiredExtension[] {
  return retired.filter(r => r.retiredAtUnixMillis > seenAt);
}

export function unseenUpdated(updated: readonly UpdatedExtension[], seenAt: bigint): UpdatedExtension[] {
  return updated.filter(u => u.updatedAtUnixMillis > seenAt);
}

export function readRetiredSeen(directory: string, storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): bigint {
  try { const value = storage?.getItem(key(directory)); return value && /^\d+$/.test(value) ? BigInt(value) : 0n; } catch { return 0n; }
}

/** Marks every one shown, retired and updated; answers the mark, kept by the caller for this window should storage fail. */
export function writeRetiredSeen(directory: string, retired: readonly RetiredExtension[], storage: Pick<Storage, 'setItem'> | undefined = globalThis.localStorage, updated: readonly UpdatedExtension[] = []): bigint {
  const times = [...retired.map(r => r.retiredAtUnixMillis), ...updated.map(u => u.updatedAtUnixMillis)];
  const latest = times.reduce((max, at) => at > max ? at : max, 0n);
  try { storage?.setItem(key(directory), String(latest)); } catch { /* the next window shows it again: storage is a convenience */ }
  return latest;
}

export function retiredSummary(retired: readonly RetiredExtension[]): string {
  const n = retired.length;
  return `Lazybox retired ${n} extension${n === 1 ? '' : 's'} it no longer ships.`;
}

export function updatedSummary(updated: readonly UpdatedExtension[]): string {
  const n = updated.length;
  return `Lazybox updated ${n} extension${n === 1 ? '' : 's'}.`;
}

/** "Clone Me 1.1.0 → Know Me 1.2.0", the name said once when it did not change. */
export function updatedLine(u: UpdatedExtension): string {
  const from = [u.oldName || u.id, u.oldVersion].filter(Boolean).join(' ');
  const to = u.name && u.name !== u.oldName ? [u.name, u.version].filter(Boolean).join(' ') : u.version;
  return `${from} → ${to || u.name || u.id}`;
}

/** The notice's name, for what it says. */
export function noticeLabel(retired: number, updated: number): string {
  return retired && updated ? 'Updated and retired extensions' : updated ? 'Updated extensions' : 'Retired extensions';
}
