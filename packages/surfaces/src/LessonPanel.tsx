import { useLayoutEffect, useRef } from 'react';
import type { ViewStateStore } from '@lazybox/platform';
import { ChatPanel } from './AgentWindow';
import { DraggableDialog, DialogHeader } from './DraggableDialog';
import { Icon } from './Icons';
import type { ViewTarget } from './workspace-model';

export function LessonPanel({ target, viewState, onClose }: {
  target: ViewTarget; viewState?: ViewStateStore; onClose(): void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => { dialog.current?.showModal(); }, []);
  return <DraggableDialog ref={dialog} className="lesson-panel" aria-label="Lessons" onCancel={onClose} onClose={onClose}>
    <DialogHeader>
      <h2><Icon name="notes" size={18}/> Lessons</h2>
      <button type="button" aria-label="Close Lessons" title="Hide panel and keep the review" onClick={onClose}>×</button>
    </DialogHeader>
    <ChatPanel onLessonFinished={onClose} key={target.sessionId} embedded showCommands={false} allowStart={false}
      initialSessionId={target.sessionId} collectionId={target.collectionId} viewState={viewState}/>
  </DraggableDialog>;
}
