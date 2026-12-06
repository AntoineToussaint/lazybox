import { Code, ConnectError } from '@lazybox/client-core';
import type { PlannedMission } from '@lazybox/protocol';

type Envelope = { missionId: string; expectedGeneration: bigint; operationId: string };

/** A retry after a lost reply carries the original generation and operation key. */
export async function missionOperation<T extends object, R>(
  mission: PlannedMission,
  method: string,
  payload: T,
  send: (request: T & Envelope) => Promise<R>,
): Promise<R> {
  const bytes = new TextEncoder().encode(
    JSON.stringify(payload, (_, value) => (typeof value === 'bigint' ? value.toString() : value)),
  );
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
  const key =
    'mission-operation/' +
    mission.id +
    '/' +
    method +
    '/' +
    Array.from(digest, (byte) => byte.toString(16).padStart(2, '0')).join('');
  const previous = sessionStorage.getItem(key);
  const saved = previous
    ? (JSON.parse(previous) as { generation: string; id: string })
    : { generation: mission.generation.toString(), id: crypto.randomUUID() };
  sessionStorage.setItem(key, JSON.stringify(saved));
  try {
    const result = await send({
      ...payload,
      missionId: mission.id,
      expectedGeneration: BigInt(saved.generation),
      operationId: saved.id,
    });
    sessionStorage.removeItem(key);
    return result;
  } catch (error) {
    if (
      ![Code.Canceled, Code.DeadlineExceeded, Code.Unavailable, Code.Unknown, Code.Internal].includes(
        ConnectError.from(error).code,
      )
    )
      sessionStorage.removeItem(key);
    throw error;
  }
}
