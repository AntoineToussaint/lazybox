/**
 * A message asked to go once the one being sent is confirmed (Enter, Send now
 * or Steer pressed during a send): what to do with that request now.
 *
 * - "wait": it still applies but cannot go yet (a send still in flight, the
 *   conversation refreshing, an uncertain send to settle). It is kept, never
 *   dropped: a request dropped on a passing condition left a typed message
 *   silently unsent in the box.
 * - "drop": it no longer applies (another conversation, or the draft was
 *   edited: an edit withdraws the request to send that particular text).
 * - "send": it goes now.
 */
export type NextSendRequest = { session: string; text: string };
export type NextSendState = { sending: boolean; session: string; message: string; uncertainSend: boolean; canSend: boolean };

export function nextSendDecision(request: NextSendRequest | undefined, now: NextSendState): 'none' | 'wait' | 'drop' | 'send' {
  if (!request) return 'none';
  if (now.sending) return 'wait';
  if (request.session !== now.session || request.text !== now.message) return 'drop';
  if (now.uncertainSend || !now.canSend) return 'wait';
  return 'send';
}
