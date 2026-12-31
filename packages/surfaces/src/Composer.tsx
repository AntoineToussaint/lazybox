import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type DragEvent, type FormEvent, type KeyboardEvent, type ReactNode, type RefObject } from 'react';
import { Drawing } from './Drawing';
import { conversationName } from './conversation-model';
import { ComposerAttachment } from './AttachmentThumbnail';
import { ErrorBox } from './AttachmentBox';
import { LinkCards } from './LinkCards';
import { keepPastedLinks, linksIn, pastedLinks, rememberLinks, shownLinks } from './link-cards';
import { fileKey, pastedFiles } from './attachment-images';
import { insertText, shouldBoxPaste, withoutPromptGlyphs } from './attachment-boxes';
import type { ComposerAttachments } from './useComposerAttachments';
import type { Session } from '@lazybox/protocol';
import type { ViewStateStore } from '@lazybox/platform';
import type { VimMode } from './composer-vim';
import { SnippetChip, useSnippetParts } from './SnippetPrompt';
import { Icon } from './Icons';
import { leaderKeys, useVimPreferences, type Keymap } from './keyboard';
import { useComposerVim } from './useComposerVim';
import type { TranscriptMessage } from './transcript-model';
import { DraftCorrection } from './voice/DraftCorrection';
import { SilentDictation } from './voice/SilentDictation';
import { DictationOverlay, useComposerDictation } from './voice/ComposerDictation';
import { bindings, displayBinding, isLoneModifier } from './actions';
import type { FileReference } from './view-state';

/**
 * The message box of a conversation: attached and missing files, the text
 * (with Vim editing and prompt recall), and the send, attach, snippet and
 * interrupt controls. The draft itself is owned by the chat.
 */
export function Composer({ correctionContext, workingTurn, textarea, fileInput, agentName, embedded, session, sessionID, viewState, keymap, limited, message, files, attachments, missingFiles, uncertainSend, handedOver, sending, canCompose, canAttach, canSend, permissionPrompt, onSubmit, onChange, onDictate, onRecallKey, onOpinion, onOpenPromptHistory, onRemoveMissingFile, onDropMissingFiles, onDismissHandover, onOpenSnippets, onSelectFiles, onInterrupt, interruptInBar = false, onError, slash, info, talkButton }: {
  correctionContext: { workspace: string; title: string; messages: readonly TranscriptMessage[] };
  talkButton?: ReactNode;
  workingTurn: boolean;
  textarea: RefObject<HTMLTextAreaElement | null>;
  fileInput: RefObject<HTMLInputElement | null>;
  agentName: string;
  embedded: boolean;
  session?: Session;
  sessionID: string;
  viewState?: ViewStateStore;
  keymap: Keymap;
  /** At a subscription limit: a message waits until the conversation continues. */
  limited: boolean;
  message: string;
  files: File[];
  /** The boxes of the files: paste, undo, move, edit, error boxes (useComposerAttachments). */
  attachments: ComposerAttachments;
  missingFiles: FileReference[];
  /** The operation ID of a send that was not confirmed. */
  uncertainSend: string;
  /** Why the draft just grew (a run handed over from a terminal). */
  handedOver: string;
  sending: boolean;
  canCompose: boolean;
  canAttach: boolean;
  canSend: boolean;
  /** Shown under the message box: confirming an agent restart for a permission change. */
  permissionPrompt?: ReactNode;
  onSubmit(event: FormEvent): void;
  onChange(text: string): void;
  /** Dictated words shown before they are kept (not saved); `onChange` keeps the result. */
  onDictate?(text: string): void;
  onOpinion?(): void;
  onOpenPromptHistory?(): void;
  /** Prompt recall (↑/↓); true when it handled the key. */
  onRecallKey(event: KeyboardEvent<HTMLTextAreaElement>, vimMode?: VimMode): boolean;
  onRemoveMissingFile(index: number): void;
  /** Send without the files a restored draft could not bring back. */
  onDropMissingFiles(): void;
  onDismissHandover(): void;
  onOpenSnippets(): void;
  /** Files chosen, dropped or pasted. */
  onSelectFiles(files: FileList | File[] | null): void;
  onInterrupt(): void;
  /** The live bar above offers the right stop for the running turn: no second Interrupt here. */
  interruptInBar?: boolean;
  onError(message: string): void;
  /** Slash commands: the menu above the box, and its keys before any other. */
  slash?: { onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>, vimMode?: VimMode): boolean; above: ReactNode; textareaProps: Record<string, unknown> };
  /** The agent, model and context, first on the controls' row (ComposerInfo.tsx). */
  info?: ReactNode;
}) {
  // Keep native edits in the textarea. Reapplying a controlled value on a
  // background render can replace a WebKit insert before its input handler
  // sees it. Only external edits (restore, recall, dictation, send) write back.
  const lastInput = useRef<string | undefined>(undefined);
  useLayoutEffect(() => {
    const box = textarea.current;
    if (!box || message === lastInput.current) return;
    if (box.value !== message) box.value = message;
    lastInput.current = message;
  }, [message, textarea]);
  const vimEditing = useVimPreferences(viewState).composer;
  const reservedKeys = useMemo(() => leaderKeys(keymap), [keymap]);
  const vim = useComposerVim({ textarea, enabled: vimEditing, value: message, resetKey: sessionID, reserved: reservedKeys, onSend: () => { if (canSend || missingFiles.length > 0 || !!message.trim()) textarea.current?.form?.requestSubmit(); } });
  const dictation = useComposerDictation({ textarea, store: viewState, destination: conversationName(session), value: message, enabled: canCompose && !sending, onPreview: text => (onDictate || onChange)(text), onCommit: onChange,
    onSend: () => textarea.current?.form?.requestSubmit() });
  const snippetParts = useSnippetParts(message, sessionID);
  const [editingSnippet, setEditingSnippet] = useState(false);
  useEffect(() => { if (!snippetParts) setEditingSnippet(false); }, [snippetParts]);
  const folded = !!snippetParts && !editingSnippet && !dictation.active;
  const spans = useMemo(() => {
    let offset = 0;
    return (snippetParts ?? []).map(part => {
      const start = offset;
      offset += typeof part === 'string' ? part.length : part.body.length;
      return { part, start, end: offset };
    });
  }, [snippetParts]);
  const removedChip = useRef<{ session: string; before: string; after: string; start: number; end: number; undone: boolean } | undefined>(undefined);
  useEffect(() => {
    const edit = removedChip.current;
    if (edit && (edit.session !== sessionID || (edit.undone ? edit.before : edit.after) !== message)) removedChip.current = undefined;
  }, [message, sessionID]);
  const removeRange = (start: number, end: number) => {
    const box = textarea.current;
    if (!box || !canCompose) return;
    removedChip.current = { session: sessionID, before: box.value, after: box.value.slice(0,start)+box.value.slice(end), start, end, undone: false };
    box.focus({ preventScroll: true });
    box.setSelectionRange(start, end);
    // Native deletion also records the whole chip as one undo step.
    if (!document.execCommand('delete')) {
      box.setRangeText('', start, end, 'start');
      onChange(box.value);
    }
  };
  // Mobile keyboards can send beforeinput without a keydown. Extend their
  // deletion range to whole chips before the native edit is applied.
  const selectChipsForDeletion = (box: HTMLTextAreaElement, backward: boolean) => {
    const from = box.selectionStart, to = box.selectionEnd;
    const hits = spans.filter(({ part, start, end }) => typeof part !== 'string' &&
      (from === to ? (backward ? start < from && from <= end : start <= from && from < end) : start < to && from < end));
    if (!hits.length) return false;
    box.setSelectionRange(Math.min(from, hits[0].start), Math.max(to, hits[hits.length - 1].end));
    return true;
  };
  useEffect(() => {
    const box = textarea.current;
    if (!folded || !box) return;
    const prepare = (event: InputEvent) => {
      if (event.inputType.startsWith('delete') && !event.isComposing) selectChipsForDeletion(box, event.inputType.endsWith('Backward'));
    };
    box.addEventListener('beforeinput', prepare);
    return () => box.removeEventListener('beforeinput', prepare);
  }, [folded, spans, textarea]);
  const [selection, setSelection] = useState({ start: 0, end: 0 });
  const caret = selection.end;
  const syncSelection = (box: HTMLTextAreaElement) => {
    let start = box.selectionStart, end = box.selectionEnd;
    if (folded && (!vim.mode || vim.mode === 'insert')) {
      for (const span of spans) {
        if (typeof span.part === 'string') continue;
        if (start === end && span.start < start && start < span.end) {
          start = end = start < selection.start ? span.start : span.end;
        } else {
          if (span.start < start && start < span.end) start = span.start;
          if (span.start < end && end < span.end) end = span.end;
        }
      }
      if (start !== box.selectionStart || end !== box.selectionEnd) box.setSelectionRange(start,end,box.selectionDirection);
    }
    setSelection({start,end});
  };
  const draftKey = (event: KeyboardEvent<HTMLElement>) => {
    const mod = event.metaKey || event.ctrlKey;
    const key = event.key.toLowerCase();
    if (canCompose && !sending && !event.nativeEvent.isComposing && mod && !event.altKey &&
        (key === 'z' || (event.ctrlKey && key === 'y')) && attachments.undo(event.shiftKey || key === 'y')) {
      event.preventDefault(); event.stopPropagation(); removedChip.current = undefined; return true;
    }
    return false;
  };
  // Native Edit menus and mobile keyboards can request undo without a key.
  useEffect(() => {
    const box = textarea.current;
    if (!box || sending || !canCompose) return;
    const history = (event: InputEvent) => {
      if (event.cancelable && (event.inputType === 'historyUndo' || event.inputType === 'historyRedo') &&
          attachments.undo(event.inputType === 'historyRedo')) {
        event.preventDefault();
        removedChip.current = undefined;
      }
    };
    box.addEventListener('beforeinput', history);
    return () => box.removeEventListener('beforeinput', history);
  }, [attachments, textarea, sending, canCompose]);
  const keyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    const box = event.currentTarget;
    if (folded && !event.nativeEvent.isComposing && (!vim.mode || vim.mode === 'insert')) {
      if ((event.key === 'Backspace' || event.key === 'Delete') && selectChipsForDeletion(box, event.key === 'Backspace')) {
        event.preventDefault();
        removeRange(box.selectionStart,box.selectionEnd);
        return;
      }
      if (!event.shiftKey && !event.altKey && !event.ctrlKey && !event.metaKey && box.selectionStart === box.selectionEnd && ['ArrowLeft','ArrowRight'].includes(event.key)) {
        const left = event.key === 'ArrowLeft', pos = box.selectionStart;
        const hit = spans.find(({part,start,end}) => typeof part !== 'string' && (left ? start < pos && pos <= end : start <= pos && pos < end));
        if (hit) { event.preventDefault(); const edge = left ? hit.start : hit.end; box.setSelectionRange(edge, edge); return; }
      }
    }
    const mod = event.metaKey || event.ctrlKey;
    if (draftKey(event)) return;
    const removed = removedChip.current;
    if (removed && removed.session === sessionID && mod && !event.altKey && event.key.toLowerCase() === 'z' &&
        removed.undone === event.shiftKey && box.value === (removed.undone ? removed.before : removed.after)) {
      // WebKit can coalesce native undo across drafts. Keep this chip edit
      // together for both undo and redo, including the insertion point.
      event.preventDefault();
      removed.undone = !removed.undone;
      const restored = removed.undone ? removed.before : removed.after;
      const pos = removed.undone ? removed.end : removed.start;
      box.value = restored;
      box.setSelectionRange(pos, pos);
      onChange(restored);
      return;
    }
    if (slash?.onKeyDown(event, vim.mode)) return; if (onRecallKey(event, vim.mode)) return; vim.textareaProps.onKeyDown?.(event);
  };
  // Text the paste handler cleaned goes in as typing does: the browser's undo
  // keeps it, and the textarea's own input handler (dictation, the draft) sees it.
  const insertAtSelection = (node: HTMLTextAreaElement, text: string) => {
    if (document.execCommand('insertText', false, text)) return;
    const { message: next, caret } = insertText(node.value, text, node.selectionStart, node.selectionEnd);
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(node, next);
    node.setSelectionRange(caret, caret);
    node.dispatchEvent(new Event('input', { bubbles: true }));
  };
  // Links pasted into each conversation's message: each still in it has a card.
  const [linksChanged, setLinksChanged] = useState(0);
  const changeLinks = (change: (links: readonly string[]) => string[]) => { keepPastedLinks(sessionID, change(pastedLinks(sessionID))); setLinksChanged(count => count + 1); };
  const linkCards = useMemo(() => shownLinks(pastedLinks(sessionID), message), [linksChanged, sessionID, message]);
  // A pasted image (a screenshot, say) attaches like a dropped file; a large
  // text paste becomes a box; a short one stays a native paste.
  const paste = (event: ClipboardEvent<HTMLTextAreaElement>) => {
    const pasted = pastedFiles(event.clipboardData);
    if (!pasted.length) {
      const raw = event.clipboardData.getData('text/plain');
      // A copied terminal prompt carries its theme's icons, which draw as empty boxes here.
      const text = withoutPromptGlyphs(raw), cleaned = text !== raw;
      // Nothing but icons: nothing to paste, and the selection stays.
      if (cleaned && !text) { event.preventDefault(); return; }
      const node = event.currentTarget;
      // A plain-text paste belongs to the next draft while attachments are in flight, and stays text.
      if (!sending && shouldBoxPaste(text) && attachments.pasteText(text, node.selectionStart, node.selectionEnd)) { event.preventDefault(); return; }
      const links = linksIn(text);
      if (links.length) changeLinks(current => rememberLinks(current, links));
      if (!sending) vim.textareaProps.onPaste?.(event, text);
      if (cleaned && !event.defaultPrevented) { event.preventDefault(); insertAtSelection(node, text); }
      return;
    }
    event.preventDefault();
    if (!canAttach) { onError('This conversation cannot accept files right now.'); return; }
    onSelectFiles(pasted);
  };
  // A box dragged onto another takes its place (Alt+← and Alt+→ do the same from the keyboard).
  const [dragged, setDragged] = useState(-1);
  const BOX_DRAG = 'application/x-lazybox-attachment';
  const boxDrag = (index: number) => ({
    draggable: !sending,
    onDragStart: (event: DragEvent<HTMLLIElement>) => { event.dataTransfer.setData(BOX_DRAG, String(index)); event.dataTransfer.effectAllowed = 'move'; setDragged(index); },
    onDragEnd: () => setDragged(-1),
    onDragOver: (event: DragEvent<HTMLLIElement>) => { if (event.dataTransfer.types.includes(BOX_DRAG)) { event.preventDefault(); event.dataTransfer.dropEffect = 'move'; } },
    onDrop: (event: DragEvent<HTMLLIElement>) => {
      if (!event.dataTransfer.types.includes(BOX_DRAG)) return;
      event.preventDefault(); event.stopPropagation();
      const from = Number(event.dataTransfer.getData(BOX_DRAG)); setDragged(-1);
      if (Number.isInteger(from) && from !== index) attachments.move(from, index);
    },
  });
  const [drawing, setDrawing] = useState<{ session: string; file?: File }>();
  const sendLabel = sending ? 'Sending…' : workingTurn ? 'Queue follow-up' : 'Send message';

  const sendKeys = bindings(keymap['chat.send']);
  const sendKey = sendKeys[0] || 'Enter';
  const newlineHint = sendKeys.includes('Shift+Enter') || bindings(keymap['chat.send-now']).includes('Shift+Enter')
    ? '' : ' · Shift+Enter for a new line';
  const immediateKey = bindings(keymap['chat.send-now'])[0];
  const immediateLabel = immediateKey && displayBinding(immediateKey).join(' ');
  const immediateHint = session?.capabilities?.steer
    ? `Steer (${immediateLabel}) adds to this turn`
    : `Send now (${immediateLabel}) prioritizes in send order`;
  const busyHint = workingTurn && immediateKey ? `${displayBinding(sendKey).join(' ')} queues for later · ${immediateHint}` : '';
  const dictateKey = bindings(keymap['voice.dictate'])[0];
  const dictateHint = dictateKey ? `Dictate · hold ${displayBinding(dictateKey).join(' ')} to talk, tap it ${isLoneModifier(dictateKey) ? 'twice ' : ''}to keep listening` : 'Dictate';
  // Sending while listening (↵, ⌘↵, Send) waits for the last words, then sends through this same form.
  return <>{drawing?.session === sessionID && drawing && canAttach && <Drawing file={drawing.file} onMask={drawing.file && !drawing.file.name.endsWith('.excalidraw.png') ? mask => {
    if (!attachments.select([mask])) throw new Error('The edit mask exceeds the conversation’s attachment limits.');
    setDrawing(undefined);
  } : undefined} onClose={() => setDrawing(undefined)} onAttach={file => {
    const index = drawing.file ? files.indexOf(drawing.file) : -1;
    const accepted = index >= 0 ? attachments.replace(index, file) : attachments.select([file]);
    if (!accepted) throw new Error('This drawing exceeds the conversation’s attachment limits.');
    setDrawing(undefined);
  }}/>}<form className="composer" onKeyDown={event => {
    const target = event.target;
    if (!event.defaultPrevented && target instanceof HTMLButtonElement && event.currentTarget.contains(target)) draftKey(event);
  }} onSubmit={event => { if (dictation.finishAndSend()) { event.preventDefault(); return; } onSubmit(event); }}>
    {(files.length > 0 || attachments.rejected.length > 0) && <ul className="attached-files" aria-label="Attached files" aria-live="polite">
      {files.map((file, i) => <ComposerAttachment key={fileKey(file, i, files)} file={file} disabled={sending} item={{ ...boxDrag(i), ...(dragged === i ? { 'data-dragging': true } : {}) }}
        onAnnotate={canAttach ? () => setDrawing({ session: sessionID, file }) : undefined} onRemove={() => attachments.remove(i)}
        onMove={files.length > 1 ? by => attachments.move(i, Math.max(0, Math.min(files.length - 1, i + by))) : undefined}
        onReplace={next => attachments.replace(i, next)} onInline={text => attachments.inline(i, text)}/>)}
      {attachments.rejected.map((file, i) => <ErrorBox key={`rejected-${i}-${file.name}`} name={file.name} reason={file.reason} onDismiss={() => attachments.dismiss(i)}/>)}
    </ul>}
    <LinkCards key={sessionID} links={linkCards} onRemove={link => changeLinks(links => links.filter(value => value !== link))}/>
    {missingFiles.length > 0 && <div className="restore-files" role="group" aria-label="Files to attach again">
      <p>The window reloaded, so {missingFiles.length === 1 ? 'this file needs' : 'these files need'} to be attached again (or removed) before sending:</p>
      <ul>
        {missingFiles.map((file, i) => <li key={i}><span>{file.name}</span><button type="button" onClick={() => onRemoveMissingFile(i)}>Remove {file.name}</button></li>)}
      </ul>
      <div className="restore-files-actions">
        {canAttach && <button type="button" className="primary" onClick={() => fileInput.current?.click()}>Attach again…</button>}
        <button type="button" onClick={onDropMissingFiles}>{missingFiles.length === 1 ? 'Send without it' : 'Send without them'}</button>
      </div>
    </div>}
    {uncertainSend && !sending && <small className="composer-hint">The previous send was not confirmed. Retrying the unchanged message checks the same operation.</small>}
    {handedOver && <p className="composer-handover" role="status">{handedOver}<button type="button" aria-label="Dismiss" onClick={onDismissHandover}>×</button></p>}
    {slash?.above}
    {folded && <div className="snippet-draft-summary">{spans.map(({part,start,end}, i) => typeof part === 'string'
      ? <span key={i} onClick={event => {
        const sel = window.getSelection();
        let offset = end;
        if (sel?.focusNode && event.currentTarget.contains(sel.focusNode)) {
          const range = document.createRange();
          range.selectNodeContents(event.currentTarget);
          range.setEnd(sel.focusNode, sel.focusOffset);
          offset = start + range.toString().length;
        }
        textarea.current?.focus(); textarea.current?.setSelectionRange(offset,offset);
      }}>{caret >= start && caret <= end
        ? <>{part.slice(0, caret-start)}<i className="snippet-caret"/>{part.slice(caret-start)}</> : part}</span>
      : <span key={i} className="snippet-token" data-selected={selection.start < end && selection.end > start || undefined}>{caret === start && (i === 0 || typeof spans[i-1].part !== 'string') && <i className="snippet-caret"/>}
        <SnippetChip snippet={part} draft disabled={!canCompose} onRemove={() => removeRange(start,end)}/>
        {caret === end && i === spans.length-1 && <i className="snippet-caret"/>}</span>)}
      <button type="button" className="text-button" onClick={() => { setEditingSnippet(true); textarea.current?.focus(); }}>Edit prompt</button>
    </div>}
    <textarea ref={textarea} data-agent-composer data-folded-snippet={folded || undefined} aria-label="Message" placeholder={dictation.active ? 'Listening… speak now' : limited ? `Message ${agentName}… (sent when the conversation continues)` : `Message ${agentName}… (/ for commands)`}
      className={dictation.active ? 'is-dictating' : undefined}
      aria-busy={dictation.active || undefined}
      onChange={e => { if (!sending) attachments.noteInput((e.nativeEvent as InputEvent).inputType);
        const text = e.currentTarget.value; lastInput.current = text; dictation.takeOver(); onChange(text); }}
      disabled={!canCompose}
      {...vim.textareaProps}
      {...slash?.textareaProps}
      onSelect={event => { vim.textareaProps.onSelect?.(); syncSelection(event.currentTarget); }}
      onKeyDown={keyDown}
      onPaste={paste}/>
    {editingSnippet && snippetParts && <button type="button" className="text-button" onClick={() => { setEditingSnippet(false); textarea.current?.focus(); }}>Collapse snippet text</button>}
    <DictationOverlay textarea={textarea} text={message} range={dictation.live}/>
    {dictation.draftCorrections && canCompose && !sending && !snippetParts && !uncertainSend &&
      <DraftCorrection key={`correction:${sessionID}`} {...correctionContext} value={message} textarea={textarea} listening={dictation.active} onChange={onChange}/>}
    {permissionPrompt}
    {(vim.mode || (session?.instructionsPending && !session.closed)) && <div className="composer-notices">
        {vim.mode && <span className="vim-mode-chip" data-mode={vim.mode} role="status" aria-label={`Vim ${vim.mode} mode`} title="Vim editing: Esc for normal mode, i to type, Enter in normal mode sends. Turn it off in Settings → Shortcuts.">{vim.status}</span>}
        {session?.instructionsPending && !session.closed && <span className="composer-chip" role="status" title="What Lazybox tells agents changed since this conversation started. Only what changed goes to the agent, with your next message that starts a turn.">Instructions updated</span>}
    </div>}
    <div className="row">
      {info}
      {onOpinion && <button type="button" className="icon-button" aria-label="Second opinion" title={`Get a second opinion on the selected text or draft · ${keymap['chat.opinion']}`} onMouseDown={e=>e.preventDefault()} onClick={onOpinion}><Icon name="sparkle"/></button>}
      {onOpenPromptHistory && <button type="button" className="icon-button" aria-label="Prompt history" title="Prompt history · ↑ and ↓ recall sent prompts" disabled={sending} onClick={onOpenPromptHistory}><Icon name="history"/></button>}
      <button type="button" className="icon-button" aria-label="Snippets" title={`Snippets · ${keymap['snippets.open']}`} disabled={!canCompose || sending} onClick={onOpenSnippets}><Icon name="snippets"/></button>
      <button type="button" className="attachment" aria-label={embedded ? 'Attach files' : undefined} disabled={!canAttach} onClick={() => fileInput.current?.click()}>{embedded ? <><Icon name="attach"/> <span className="attachment-label">Attach</span></> : '+ Attach files'}</button>
      <button type="button" className={embedded ? 'attachment' : undefined} aria-label={embedded ? 'Draw' : undefined} title="Draw and attach a picture" disabled={!canAttach} onClick={() => setDrawing({ session: sessionID })}>{embedded ? <><Icon name="pencil"/> <span className="attachment-label">Draw</span></> : 'Draw'}</button>
      <input ref={fileInput} hidden aria-label="Attach files" type="file" multiple onChange={e => { onSelectFiles(e.target.files); e.target.value = ''; }}/>
      <small className="composer-hint keyboard-hint">{vim.mode === 'insert' ? `${busyHint || `${sendKey} to send`} · Esc for normal mode` : vim.mode ? vim.hint : busyHint || `${sendKey} to send${newlineHint}`}</small>
      {!interruptInBar && (!embedded || session?.busy) && <button type="button" onClick={onInterrupt} disabled={!session?.busy || session.closed}>Interrupt</button>}
      <div className="composer-send-actions">
        {talkButton}
        {canCompose && !sending && !dictation.active && <SilentDictation key={sessionID} textarea={textarea} value={message} onCommit={onChange}/>}
        {dictation.supported && <button type="button" className={'icon-button composer-mic' + (dictation.active ? ' is-active' : '')} aria-label={dictation.active ? 'Stop dictation' : 'Dictate'} title={dictation.active ? 'Stop and keep the draft' : dictateHint} disabled={!canCompose || sending} onClick={dictation.active ? dictation.stop : dictation.start}><Icon name={dictation.active ? 'stop' : 'mic'}/></button>}
        <button className="primary send-button" aria-label={sendLabel} disabled={!canSend}>{embedded ? <Icon name="send" size={18}/> : sendLabel}</button>
      </div>
    </div>
  </form></>;
}
