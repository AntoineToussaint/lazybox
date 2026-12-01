type Write = { kind: 'save' | 'share'; key: string; value: string };

/** Keep native writes ordered, replacing obsolete pending versions of a draft.
 * A share is a barrier: preferences are saved before other windows hear them.
 * There is no typing timer. The first save starts immediately, and the latest
 * pending value follows as soon as the native writer can accept it.
 */
export class ViewStateWriter {
  private pending: Write[] = [];
  private running?: Promise<void>;

  constructor(
    private saveNative: (key: string, value: string) => Promise<void>,
    private shareNative: (key: string, value: string) => Promise<void>,
    private onError: (error: unknown) => void,
  ) {}

  save(key: string, value: string): void {
    const last = this.pending.at(-1);
    if (last?.kind === 'save' && last.key === key) last.value = value;
    else this.pending.push({ kind: 'save', key, value });
    this.start();
  }

  share(key: string, value: string): void {
    this.pending.push({ kind: 'share', key, value });
    this.start();
  }

  /** Wait for all queued saves and shares, including ones added during a save. */
  flush(): Promise<void> {
    return this.running || Promise.resolve();
  }

  private start(): void {
    if (this.running) return;
    this.running = Promise.resolve().then(async () => {
      while (this.pending.length) {
        const write = this.pending.shift()!;
        try {
          await (write.kind === 'save' ? this.saveNative : this.shareNative)(write.key, write.value);
        } catch (error) {
          if (write.kind === 'save') this.onError(error);
        }
      }
      this.running = undefined;
    });
  }
}
