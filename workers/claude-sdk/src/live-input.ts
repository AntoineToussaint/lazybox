/**
 * A file edit's input while Claude is still writing it: the `input_json_delta`
 * chunks of an Edit, MultiEdit or Write tool_use block, forwarded so the
 * conversation can show the change as it is written.
 *
 * These events are live only: the Runner never journals them (agent
 * LiveToolInputEvent), and the finished call (`tool_call`, with its whole
 * input) is what the conversation keeps. So they are throttled (one event per
 * THROTTLE_MS at most, carrying every chunk since the last) and bounded
 * (at most LIMIT characters of one call's input are forwarded; past that the
 * view waits for the finished call).
 */
export const LIVE_TOOLS = new Set(['Edit', 'MultiEdit', 'Write']);
export const THROTTLE_MS = 100;
export const LIMIT = 64 << 10;
export const LIVE_TOOL_INPUT = 'tool_input_live';

export type LiveInput = { id: string; name: string; offset: number; delta: string; truncated?: boolean };
type Block = { id: string; name: string; sent: number; pending: string; at: number; truncated: boolean };

export class LiveToolInput {
  private blocks = new Map<number, Block>();
  constructor(private now: () => number = Date.now) {}
  /** A content block starts: an edit's tool_use is followed, anything else forgotten. */
  start(index: number, block: { type: string; id?: string; name?: string }) {
    this.blocks.delete(index);
    if (block.type === 'tool_use' && block.id && block.name && LIVE_TOOLS.has(block.name)) this.blocks.set(index, { id: block.id, name: block.name, sent: 0, pending: '', at: -Infinity, truncated: false });
  }
  /** A chunk of the block's input: what to forward now, if anything. */
  delta(index: number, chunk: string): LiveInput | undefined {
    const block = this.blocks.get(index);
    if (!block || block.truncated) return;
    block.pending += chunk;
    return this.now() - block.at >= THROTTLE_MS ? this.flush(block) : undefined;
  }
  /** The block is complete: what it still holds back. */
  stop(index: number): LiveInput | undefined {
    const block = this.blocks.get(index);
    this.blocks.delete(index);
    return block && !block.truncated && block.pending ? this.flush(block) : undefined;
  }
  /** A message ended (or the turn did): nothing of it is followed any more. */
  clear() { this.blocks.clear(); }
  private flush(block: Block): LiveInput {
    const room = LIMIT - block.sent;
    const truncated = block.pending.length > room;
    const delta = truncated ? block.pending.slice(0, room) : block.pending;
    const out: LiveInput = { id: block.id, name: block.name, offset: block.sent, delta, ...(truncated && { truncated }) };
    block.sent += delta.length; block.pending = ''; block.at = this.now(); block.truncated = truncated;
    return out;
  }
}
