import type { RetiredExtension } from '@lazybox/protocol';

/**
 * The extensions Lazybox retired (it no longer ships them) that this window
 * has not shown yet: Settings → Extensions says so once, until dismissed.
 * Seen is kept per extensions folder, so each Runner's are their own.
 */
const key = (directory: string) => `lazybox:extensions-retired-seen:${directory}`;

export function unseenRetired(retired: readonly RetiredExtension[], seenAt: bigint): RetiredExtension[] {
  return retired.filter(r => r.retiredAtUnixMillis > seenAt);
}

export function readRetiredSeen(directory: string, storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): bigint {
  try { const value = storage?.getItem(key(directory)); return value && /^\d+$/.test(value) ? BigInt(value) : 0n; } catch { return 0n; }
}

/** Marks every one shown; answers the mark, kept by the caller for this window should storage fail. */
export function writeRetiredSeen(directory: string, retired: readonly RetiredExtension[], storage: Pick<Storage, 'setItem'> | undefined = globalThis.localStorage): bigint {
  const latest = retired.reduce((max, r) => r.retiredAtUnixMillis > max ? r.retiredAtUnixMillis : max, 0n);
  try { storage?.setItem(key(directory), String(latest)); } catch { /* the next window shows it again: storage is a convenience */ }
  return latest;
}

export function retiredSummary(retired: readonly RetiredExtension[]): string {
  const n = retired.length;
  return `Lazybox retired ${n} extension${n === 1 ? '' : 's'} it no longer ships.`;
}
