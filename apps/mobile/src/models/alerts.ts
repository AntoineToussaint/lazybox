import type { AgentEvent } from '@lazybox/protocol';
import { stillPending } from '@lazybox/surfaces/models';
import type { RunnerClient } from '@lazybox/client-core';

// A banner can only lead to this pairing's conversation. No arbitrary deep
// links, and no mutation from an OS callback, including on a cold start.
export async function alertSession(api: Pick<RunnerClient, 'getSession' | 'getPushSettings'>, device: string, data: Record<string, unknown>) {
  if (data.device !== device || typeof data.runner !== 'string' || !data.runner || typeof data.url !== 'string') return;
  const match = /^\/\?view=remote&session=([^&#]+)$/.exec(data.url);
  if (!match) return;
  const sessionId = decodeURIComponent(match[1].replace(/\+/g, ' '));
  const settings = await api.getPushSettings({}, { timeoutMs: 8000 });
  if (!settings.subscribed || settings.nativeRunnerKey !== data.runner) return;
  const { session } = await api.getSession({ sessionId }, { timeoutMs: 8000 });
  return session?.id === sessionId ? sessionId : undefined;
}

export async function requirePending(api: Pick<RunnerClient, 'getSession'>, sessionId: string, requestId: string, type: 'approval' | 'question', displayed: AgentEvent | undefined) {
  const { session } = await api.getSession({ sessionId }, { timeoutMs: 8000 });
  if (!requestId || session?.id !== sessionId || displayed?.requestId !== requestId ||
      displayed.type !== type || !stillPending(session, displayed)) {
    throw new Error('This request is no longer waiting. Refresh the conversation.');
  }
}

// An offline Runner must never prevent the user from deleting local keys.
export async function removeAlerts(api: Pick<RunnerClient, 'setPushSettings'> | undefined, clear: () => Promise<void>) {
  try {
    await api?.setPushSettings({ unsubscribe: true }, { timeoutMs: 5000 });
  } catch {
    // The device can also be revoked from Settings → Devices on the Mac.
  }
  await clear();
}
