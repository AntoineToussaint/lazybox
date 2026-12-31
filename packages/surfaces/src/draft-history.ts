import type { RejectedFile } from './attachment-boxes';
import type { FileReference, ReviewDraft } from './view-state';

export type DraftStep = {
  text: string;
  files: File[];
  missing: FileReference[];
  rejected: RejectedFile[];
  snippet?: { key: string; text: string };
  reviews?: ReviewDraft[];
  start: number;
  end: number;
};

function sameItems(a: readonly unknown[], b: readonly unknown[]) {
  return a.length === b.length && a.every((item, i) => item === b[i]);
}

// Keep native text undo until the first attachment action. Thereafter native
// undo would cross attachment boundaries, so both kinds of edits use this log.
export class DraftHistory {
  private steps: DraftStep[] = [];
  private index = -1;
  private typing = '';
  private time = 0;
  private owned = false;

  record(next: DraftStep, now: number, inputType = '') {
    const last = this.steps[this.index];
    const boxes = last && (!sameItems(last.files, next.files) || !sameItems(last.missing, next.missing) || !sameItems(last.rejected, next.rejected));
    if (last && !boxes && next.text === last.text) return;
    if (boxes) this.owned = true;
    this.steps.length = this.index + 1;
    const kind = !boxes && /^(insertText|deleteContentBackward|deleteContentForward)$/.test(inputType) ? inputType : '';
    const contiguous = last && last.start === last.end && next.start === next.end &&
      next.start === last.end + (kind === 'deleteContentForward' ? 0 : next.text.length - last.text.length);
    if (kind && kind === this.typing && now - this.time < 1000 && contiguous) {
      this.steps[this.index] = next;
    } else {
      this.steps.push(next);
      this.index++;
    }
    this.time = now;
    this.typing = kind;
    // File objects are shared across typing steps. Count each blob once and
    // evict oldest steps so removed pictures cannot accumulate indefinitely.
    const seen = new Set<File>();
    let bytes = 0;
    for (let i = this.index; i >= 0; i--) {
      const step = this.steps[i];
      bytes += step.text.length * 2;
      for (const file of step.files) if (!seen.has(file)) { seen.add(file); bytes += file.size; }
      if (this.index - i >= 100 || (bytes > 64 * 1024 * 1024 && i < this.index - 1)) {
        this.steps.splice(0, i + 1);
        this.index -= i + 1;
        break;
      }
    }
  }

  rememberSelection(node: HTMLTextAreaElement | null) {
    const step = this.steps[this.index];
    if (step && node && node.value === step.text) {
      step.start = node.selectionStart;
      step.end = node.selectionEnd;
    }
  }

  // undefined delegates to the native textarea. null consumes the key at
  // the boundary, keeping the browser from resurrecting a discarded edit.
  move(redo: boolean): DraftStep | null | undefined {
    if (!this.owned) return undefined;
    this.typing = '';
    const index = this.index + (redo ? 1 : -1);
    if (!this.steps[index]) return null;
    this.index = index;
    return this.steps[index];
  }
}
