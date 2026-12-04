import { useSyncExternalStore } from 'react';

export type Speaker = { id: string; name: string };
const prefix = 'lazybox:voice-floor:';
const focusKey = prefix + 'focus';
const activeKey = prefix + 'active';
export const floorLock = prefix + 'audio';
export const replyLock = prefix + 'replies';

export function workspaceSpeaker(runner: string | undefined, id: string, name: string): Speaker {
  return { id: JSON.stringify([runner || '', id]), name };
}
export const focus = () => localStorage.getItem(focusKey) || '';
export const acceptsSpeaker = (speaker?: Speaker) => !speaker || !focus() || focus() === speaker.id;
export function changeFocus(id: string) { write(focusKey, id); }
export const quickKey = (speaker: Speaker, conversation: string) => prefix + 'quick:' + JSON.stringify([speaker.id, conversation]);
export const quickEnabled = (key: string) => localStorage.getItem(key) === '1';
export function write(key: string, value: string) {
  localStorage.setItem(key, value);
  window.dispatchEvent(new Event(prefix));
}
export function subscribe(listener: () => void) {
  window.addEventListener(prefix, listener);
  window.addEventListener('storage', listener);
  return () => { window.removeEventListener(prefix, listener); window.removeEventListener('storage', listener); };
}
export function useFloorValue(get: () => string) { return useSyncExternalStore(subscribe, get); }
export function announceSpeaker(speaker?: Speaker) {
  const before = localStorage.getItem(prefix + 'previous');
  const id = speaker?.id || '';
  write(activeKey, speaker?.name || 'Lazybox');
  localStorage.setItem(prefix + 'previous', id);
  return speaker?.name && before !== id ? speaker.name + '. ' : '';
}
export function releaseSpeaker() { write(activeKey, ''); }
export function activeSpeaker() { return localStorage.getItem(activeKey) || ''; }

let stopOrphanedSpeech: (() => Promise<void>) | undefined;
export function registerFloorRecovery(stop?: () => Promise<void>) { stopOrphanedSpeech = stop; }

// Web Locks are shared by all same-origin desktop windows. The browser drops
// an owner's locks if its window closes, including pending requests.
export function withFloor<T>(key: string, signal: AbortSignal, work: () => Promise<T>) {
  if (!navigator.locks) return Promise.reject(new Error('This window does not support shared voice playback.'));
  return navigator.locks.request(key, { signal }, async () => {
    // A webview can disappear during native macOS playback. Its browser lock
    // is gone, but AVSpeechSynthesizer belongs to the desktop process.
    if (key === floorLock && activeSpeaker()) {
      await stopOrphanedSpeech?.();
      releaseSpeaker();
    }
    return work();
  });
}
export function microphoneLease(signal: AbortSignal): Promise<() => void> {
  return new Promise((resolve, reject) => {
    void withFloor(floorLock, signal, () => new Promise<void>(release => resolve(release))).catch(reject);
  });
}

const yieldKey = prefix + 'yield';
export function requestQuietMicrophone() { write(yieldKey, crypto.randomUUID()); }
export function onQuietMicrophoneRequest(yieldMic: () => void) {
  let seen = localStorage.getItem(yieldKey);
  return subscribe(() => {
    const value = localStorage.getItem(yieldKey);
    if (seen !== value) { seen = value; yieldMic(); }
  });
}
