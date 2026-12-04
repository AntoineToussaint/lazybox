import { useEffect, useRef } from 'react';
import type { ViewTarget } from './workspace-model';

/**
 * Requests that cross panels or windows:
 * - a detached window (a chat on its own) asks the main window to show a
 *   conversation or workspace. Windows of one Runner share localStorage, and a
 *   write raises a `storage` event in every other window;
 * - the palette asks the Missions panel to show a mission, now or once mounted.
 */
const navigateKey = (root: string) => `${root}:navigate-request`;
const fresh = 10_000;

/** Where another window asks this one to go: a conversation or workspace, or an artifact of a workspace. */
export type NavigationRequest = ViewTarget & { artifactId?: string };

export function requestNavigation(root: string, target: NavigationRequest) {
  try { localStorage.setItem(navigateKey(root), JSON.stringify({ ...target, at: Date.now(), nonce: crypto.randomUUID() })); } catch { /* storage unavailable: nothing to deliver it */ }
}
/** The main window: show what another window of this Runner asked for. */
export function useNavigationRequests(root: string, enabled: boolean, show: (target: NavigationRequest) => void) {
  const ref = useRef(show); ref.current = show;
  useEffect(() => {
    if (!enabled || !root) return;
    const key = navigateKey(root);
    const deliver = () => {
      try {
        const raw = localStorage.getItem(key);
        if (!raw) return;
        localStorage.removeItem(key);
        const value = JSON.parse(raw);
        const age = Date.now() - value.at;
        if (typeof value?.collectionId !== 'string' || typeof value.sessionId !== 'string' || !(age >= 0 && age < fresh)) return;
        ref.current({ collectionId: value.collectionId, sessionId: value.sessionId, commandId: typeof value.commandId === 'string' ? value.commandId : '', ...(typeof value.artifactId === 'string' ? { artifactId: value.artifactId } : {}) });
      } catch { /* unavailable storage or malformed request */ }
    };
    const listener = (event: StorageEvent) => { if (event.key === key && event.newValue) deliver(); };
    window.addEventListener('storage', listener);
    // A detached mission may have just reopened the main window.
    deliver();
    return () => window.removeEventListener('storage', listener);
  }, [root, enabled]);
}

/**
 * An artifact's own window is reused when that artifact is opened again
 * (one window per artifact), yet its list may have moved it to another
 * artifact: the opener says which it asked for, and that window shows it again.
 */
const artifactWindowKey = (root: string) => `${root}:artifact-window-request`;
export type ArtifactWindowRequest = { collectionId: string; artifactId: string };
export function requestArtifactWindow(root: string, target: ArtifactWindowRequest) {
  try { localStorage.setItem(artifactWindowKey(root), JSON.stringify({ collectionId: target.collectionId, artifactId: target.artifactId, at: Date.now(), nonce: crypto.randomUUID() })); } catch { /* storage unavailable: the window keeps what it shows */ }
}
/** An artifact window: hears that an artifact was asked for in its own window. */
export function useArtifactWindowRequests(root: string, show: (target: ArtifactWindowRequest) => void) {
  const ref = useRef(show); ref.current = show;
  useEffect(() => {
    if (!root) return;
    const key = artifactWindowKey(root);
    const listener = (event: StorageEvent) => {
      if (event.key !== key || !event.newValue) return;
      try {
        const value = JSON.parse(event.newValue);
        const age = Date.now() - value.at;
        if (typeof value?.collectionId === 'string' && typeof value.artifactId === 'string' && age >= 0 && age < fresh) ref.current({ collectionId: value.collectionId, artifactId: value.artifactId });
      } catch { /* malformed request */ }
    };
    window.addEventListener('storage', listener);
    return () => window.removeEventListener('storage', listener);
  }, [root]);
}

const PAGE = 'lazybox-missions-page';
/** Ask the workspace to show the missions board as a page of its own. */
export function showMissionsPage() { window.dispatchEvent(new CustomEvent(PAGE)); }
/** The workspace: open (or bring forward) the Missions page when asked. */
export function useMissionsPageHost(show: () => void) {
  const ref = useRef(show); ref.current = show;
  useEffect(() => {
    const listener = () => ref.current();
    window.addEventListener(PAGE, listener);
    return () => window.removeEventListener(PAGE, listener);
  }, []);
}

const SELECT = 'lazybox-select-mission';
type MissionSelection = { id: string; post?: string };
let pendingMission: MissionSelection | undefined;
/** Hold a contextual request until the mission panel mounts. */
export function selectMission(id: string, post?: string) {
  pendingMission = {id, post};
  window.dispatchEvent(new CustomEvent(SELECT, {detail: pendingMission}));
}
export function useMissionSelection(select: (missionId: string, post?: string) => void) {
  const ref = useRef(select); ref.current = select;
  useEffect(() => {
    const deliver = () => {
      if (!pendingMission) return;
      const request = pendingMission;
      pendingMission = undefined;
      ref.current(request.id, request.post);
    };
    deliver();
    window.addEventListener(SELECT, deliver);
    return () => window.removeEventListener(SELECT, deliver);
  }, []);
}
