import { DialogHeader, DraggableDialog } from './DraggableDialog';
import { useEffect, useRef, useState } from 'react';
import { Icon } from './Icons';

const scenes = [
  ['Give your agent a task', 'Tell Claude or Codex what you want to change. Try fixing a shopping cart that says “1 items”.', 'Run example'],
  ['Your agent is working', 'The Runner on your computer handles the task. Try closing the example window while the agent fixes the label.', 'Close example window'],
  ['The work continues', 'Even when you quit Lazybox, your agent keeps working as long as the computer running it stays awake.', 'Reopen example'],
  ['Review the fix', 'Come back to the same conversation, inspect the change and see which tests passed.', 'Done'],
] as const;

/** A local simulation. The window folds away while the Runner stays in place. */
export function WelcomeTour({ onFinish }: { onFinish(): void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const primary = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal();
    primary.current?.focus();
  }, []);
  const [scene, setScene] = useState(0);
  const [title, lead, action] = scenes[scene];
  const closed = scene === 2, done = scene === 3;
  return <DraggableDialog ref={dialog} className="onboarding-welcome guided-tour" aria-label="Guided tour"
    onCancel={event => { event.preventDefault(); onFinish(); }}>
    <DialogHeader><span className="setup-count">Guided tour · {scene + 1} of {scenes.length}</span>
      <button type="button" className="onboarding-close" aria-label="Close tour" onClick={onFinish}><Icon name="close" size={16}/></button>
    </DialogHeader>
    <div className="setup-screen">
      <div aria-live="polite" aria-atomic="true">
        <h2>{title}</h2>
        <p className="setup-lead">{lead}</p>
      </div>
      <div className="tour-stage" key={scene} data-scene={scene}>
        <div className="tour-window" aria-hidden={closed}>
          <div className="tour-caption"><i aria-hidden="true"/>Cart · Example task</div>
          {done ? <div className="tour-diff">
            <del>− 1 items</del><ins>+ 1 item</ins>
            <strong>✓ 2 tests passed</strong>
          </div> : <div className="tour-message">
            <span>Fix “1 items” in the cart and test both singular and plural.</span>
            {scene > 0 && <strong>Checking the cart label…</strong>}
          </div>}
        </div>
        {closed && <strong className="tour-away">Window closed</strong>}
        <div className="tour-line" aria-hidden="true"/>
        <div className="tour-runner"><Icon name={done ? 'check' : 'sparkle'} size={16}/>
          {['Runner ready', 'Runner working', 'Runner testing', 'Runner finished'][scene]}
        </div>
      </div>
      <p className="setup-note">Interactive demo · No files change and no agent credits are used.</p>
    </div>
    <footer>
      {scene > 0 && <button type="button" onClick={() => setScene(scene - 1)}>Back</button>}
      <span/>
      <button type="button" ref={primary} className="primary" onClick={() => done ? onFinish() : setScene(scene + 1)}>{action}</button>
    </footer>
  </DraggableDialog>;
}
