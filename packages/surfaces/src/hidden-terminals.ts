/**
 * Terminals a panel of its own shows (a run in an extension's panel): the
 * workspace's Terminal panel neither lists them nor switches to them, so one
 * starting never changes what the person is looking at. They are this
 * window's: after a reload they are ordinary terminals, so none is lost.
 */
const hidden = new Set<string>();
const opening = new Map<string, Set<Promise<unknown>>>();

/** Opens a terminal the Terminal panel does not list. */
export async function openHidden<T extends { id: string }>(workspaceId: string, open: () => Promise<T>): Promise<T> {
  const started = open().then(terminal => { hidden.add(terminal.id); return terminal; });
  const waiting = opening.get(workspaceId) || new Set();
  opening.set(workspaceId, waiting.add(started));
  try { return await started; }
  finally { waiting.delete(started); }
}

/** The terminals the Terminal panel lists. The Runner can list one before this window has heard its id, so it waits for those. */
export async function listedTerminals<T extends { id: string }>(workspaceId: string, terminals: T[]): Promise<T[]> {
  await Promise.allSettled([...opening.get(workspaceId) || []]);
  return terminals.filter(terminal => !hidden.has(terminal.id));
}

/** The person asked to see it in the Terminal panel. */
export function unhide(terminalId: string) { hidden.delete(terminalId); }
