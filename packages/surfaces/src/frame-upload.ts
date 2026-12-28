// A single producer feeds encoded frames. The caller owns capture, timing,
// encoding and RPC cancellation. Never retry a batch or send two concurrently.
export function frameUpload({
  signal, push, fail, batchSize, maxBatch, capacity,
}: {
  signal: AbortSignal;
  push: (frames: Uint8Array[], finish: boolean) => Promise<void>;
  fail: (error: unknown) => void;
  batchSize: number;
  maxBatch: number;
  capacity: number;
}) {
  if (![batchSize, maxBatch, capacity].every(Number.isSafeInteger) ||
      batchSize < 1 || batchSize > maxBatch || maxBatch > capacity) {
    throw new RangeError('Invalid frame queue limits.');
  }
  const pending: Uint8Array[] = [];
  let uploading = false, finishing = false, closed = signal.aborted;
  const close = () => {
    closed = true;
    pending.length = 0;
    signal.removeEventListener('abort', close);
  };
  if (!closed) signal.addEventListener('abort', close, { once: true });
  const drain = async () => {
    if (uploading || closed) return;
    uploading = true;
    try {
      while (!closed && pending.length >= (finishing ? 1 : batchSize)) {
        await push(pending.splice(0, maxBatch), false);
      }
      if (finishing && !closed) {
        await push([], true);
        close();
      }
    } catch (error) {
      if (!closed) {
        close();
        fail(error);
      }
    } finally {
      uploading = false;
    }
  };
  return {
    enqueue(frames: Uint8Array[]) {
      if (closed || finishing || pending.length + frames.length > capacity) return false;
      pending.push(...frames);
      void drain();
      return true;
    },
    finish() {
      finishing = true;
      void drain();
    },
  };
}
