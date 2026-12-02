// Taking over a directory lock whose owner is gone, so that two contenders can
// never both end up holding it.
//
// The launchers' locks are directories made with mkdir (atomic): whoever makes
// the directory holds the lock. Taking over a lock left by a dead owner is the
// hard part. "Look, then remove, then mkdir" lets two contenders both look at
// the same dead lock; the first removes it and takes the lock, and the second
// then removes the first one's live lock and takes it too.
//
// Here the right to remove a lock belongs to exactly one contender, decided by
// another mkdir: `<lock>.stale-<inode of the lock directory>`. That name is
// particular to the one directory that was judged, so a contender that judged
// an older directory cannot touch a newer one, and the dead lock is moved into
// it rather than deleted, which keeps its inode from being given to a later
// lock while the name exists. The Runner's relocation follows the same steps
// (internal/relocate, takeLauncherLock): change both together.
import { lstat, mkdir, rename, rmdir } from 'node:fs/promises';
import { join } from 'node:path';

/** How old an empty `.stale-` directory must be before it is taken to be left by a contender that died mid-takeover. */
export const ABANDONED_TAKEOVER_MS = 30_000;

/**
 * Moves the lock directory at `path` aside when `isStale(path)` says its owner
 * is gone, and returns where it went; returns undefined when the lock is held,
 * is being taken over by someone else, or changed while it was judged (the
 * caller then reports the lock as held). A lock that has vanished returns ''.
 * It never removes a lock it did not judge. `hooks.judged` is for tests.
 */
export async function setAsideStaleLock(path, isStale, hooks = {}) {
  let seen;
  try { seen = await lstat(path); }
  catch (error) { if (error.code === 'ENOENT') return ''; throw error; }
  if (!(await isStale(path))) return undefined;
  await hooks.judged?.();
  const aside = `${path}.stale-${seen.ino}`;
  if (!(await claim(aside))) return undefined;
  // Only the maker of `aside` may move the directory with that inode. It is
  // moved only if it is still that directory and still stale: a contender held
  // up since its first look could otherwise act on a later lock.
  let now;
  try { now = await lstat(path); }
  catch (error) { if (error.code !== 'ENOENT') throw error; }
  if (!now || now.ino !== seen.ino || !(await isStale(path))) {
    await rmdir(aside).catch(() => {});
    return now ? undefined : '';
  }
  await rename(path, join(aside, 'lock'));
  return aside;
}

// Makes `aside`, the right to move one lock. An empty one left long ago by a
// contender that died between making it and moving the lock is removed first;
// removing a fresh one only makes its maker fail, never two contenders succeed.
async function claim(aside) {
  for (let attempt = 0; attempt < 2; attempt++) {
    try { await mkdir(aside, { mode: 0o700 }); return true; }
    catch (error) { if (error.code !== 'EEXIST') throw error; }
    try {
      if (Date.now() - (await lstat(aside)).mtimeMs < ABANDONED_TAKEOVER_MS) return false;
      await rmdir(aside);
    } catch (error) { if (error.code !== 'ENOENT') return false; }
  }
  return false;
}
