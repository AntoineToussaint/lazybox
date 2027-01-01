import { useEffect } from 'react';
import { draftFilesSaved } from '@lazybox/surfaces';
import { invoke } from '@tauri-apps/api/core';

export function closeDetachedWindow(): Promise<void> {
  return invoke<void>('close_detached_window');
}

/** The toolbar initiates close. A native request held by the host needs only its receipt. */
export function useDetachedClose(kind: string, writer: { flush(): Promise<void> },
  subscribe: (event: string, listener: (id: number) => void) => () => void, onError: (error: string) => void) {
  useEffect(() => {
    if (kind !== 'chat') return;
    return subscribe('drain-chat-draft', id => {
      void draftFilesSaved(() => writer.flush())
        .then(() => invoke<void>('chat_draft_drained', { id }))
        .catch(error => onError(String(error)));
    });
  }, [kind, writer, subscribe, onError]);
  return async () => {
    if (kind === 'chat') await draftFilesSaved(() => writer.flush());
    await closeDetachedWindow();
  };
}
