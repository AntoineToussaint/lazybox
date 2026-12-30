import { invoke } from '@tauri-apps/api/core';

export function closeDetachedWindow(): Promise<void> {
  return invoke<void>('close_detached_window');
}
