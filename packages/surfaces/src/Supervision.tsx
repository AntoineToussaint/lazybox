import { useState } from 'react';
import type { Collection, Session } from '@lazybox/protocol';
import type { ViewStateStore } from '@lazybox/platform';
import { readPreference, writePreference } from './view-state';
import { ConfirmCheckbox, ConfirmDialog } from './ConfirmDialog';
import { useRunner } from './RunnerContext';
import { conversationName } from './conversation-model';

const preference = 'setup.continue-full-access';
export function readAutoContinue(store?: ViewStateStore) {
  try { return readPreference(store, preference) !== 'off'; }
  catch { return true; }
}
export function rememberAutoContinue(store: ViewStateStore | undefined, enabled: boolean) {
  writePreference(store, preference, enabled ? 'on' : 'off');
}

export function AutoContinueChoice({ enabled, disabled, change }: { enabled: boolean; disabled: boolean; change(value: boolean): void }) {
  return <label className="auto-continue-choice">
    <input type="checkbox" disabled={disabled} checked={enabled} onChange={event => change(event.target.checked)}/>
    <span>Continue until done<small>Checks the Definition of done after each turn. Uses up to six extra turns per request on your account, even with chat closed.</small></span>
  </label>;
}

export function SupervisionDialog({ workspace, current, close, saved }: {
  workspace: Collection; current?: Session; close(): void; saved(): void;
}) {
  const { api, refresh } = useRunner();
  const eligible = current && current.collectionId === workspace.id && !current.closed && !current.historical &&
    (!current.purpose || current.purpose === 'coding') && !current.followThrough?.source && !current.followThrough?.enabled &&
    current.workflow !== 'plan' && current.behaviorProfile !== 'check-in-first-v1';
  const [include, setInclude] = useState(!!eligible);
  const [archive, setArchive] = useState(workspace.archiveWhenDone);
  return <ConfirmDialog title="Supervise workspace" subject={workspace.name} tone="primary"
    confirm={workspace.supervision === 'supervised' ? 'Save supervision' : 'Supervise'} working="Saving…" onClose={close}
    details={busy => <>
      {eligible && <ConfirmCheckbox label={<>Include {conversationName(current)}</>} checked={include} disabled={busy} onChange={setInclude}/>}
      <ConfirmCheckbox label="Archive when finished" hint="Wait for completed checklists and closed sessions. Keeps files and never ends a session." checked={archive} disabled={busy} onChange={setArchive}/>
    </>}
    kept="Existing permissions, explicit stops and approval checkpoints still apply."
    onConfirm={async () => {
      await api.setWorkspaceSupervision({ collectionId: workspace.id, mode: 'supervised', archiveWhenDone: archive, sessionId: eligible && include ? current.id : '' });
      saved(); refresh(); close();
    }}>
    Keep new coding conversations moving while you’re away. The Runner follows each checklist and waits for dependencies. Each request can use up to six extra turns on your account. Supervised workspaces share 24 extra turns per hour.
  </ConfirmDialog>;
}
