// Native CloseRequested is synchronous. Hold it while the owning page drains
// its draft, then permit one close through the normal layout/return handler.
use std::{collections::HashMap, sync::Mutex, time::Duration};
use tauri::{Emitter, Manager, Webview, Window};
use tokio::sync::oneshot;

#[derive(Default)]
pub struct ChatCloses {
    next: u64,
    windows: HashMap<String, Phase>,
}

enum Phase {
    Waiting(u64, Option<oneshot::Sender<()>>),
    Allowed(&'static str),
}

type Drain = (u64, oneshot::Receiver<()>);

impl ChatCloses {
    fn start(&mut self, label: &str) -> Option<Drain> {
        if self.windows.contains_key(label) {
            return None;
        }
        self.next += 1;
        let (tx, rx) = oneshot::channel();
        self.windows
            .insert(label.into(), Phase::Waiting(self.next, Some(tx)));
        Some((self.next, rx))
    }

    fn acknowledge(&mut self, label: &str, id: u64) {
        if let Some(Phase::Waiting(n, sender)) = self.windows.get_mut(label)
            && *n == id
            && let Some(tx) = sender.take()
        {
            let _ = tx.send(());
        }
    }

    // A stale reply or timer cannot close a reopened window with the same label.
    fn finish(&mut self, label: &str, id: u64, saved: bool) -> bool {
        if !matches!(self.windows.get(label), Some(Phase::Waiting(n, _)) if *n == id) {
            return false;
        }
        if saved {
            self.windows.insert(label.into(), Phase::Allowed("closed"));
        } else {
            self.windows.remove(label);
        }
        true
    }

    fn permission(&mut self, label: &str) -> Option<&'static str> {
        let Phase::Allowed(reason) = self.windows.get(label)? else {
            return None;
        };
        let reason = *reason;
        self.windows.remove(label);
        Some(reason)
    }
}

fn closes(window: &Window) -> std::sync::MutexGuard<'_, ChatCloses> {
    window
        .state::<Mutex<ChatCloses>>()
        .inner()
        .lock()
        .unwrap_or_else(|e| e.into_inner())
}

#[tauri::command]
pub fn chat_draft_drained(window: Webview, id: u64) {
    closes(&window.window()).acknowledge(window.label(), id);
}

pub fn permission(window: &Window) -> Option<&'static str> {
    closes(window).permission(window.label())
}

pub fn forget(window: &Window) {
    closes(window).windows.remove(window.label());
}

fn close(window: &Window) -> Result<(), String> {
    window.close().map_err(|error| {
        forget(window);
        error.to_string()
    })
}

// The page has already drained for its own close button and Put back.
pub fn close_saved(window: &Window, reason: &'static str) -> Result<(), String> {
    let mut state = closes(window);
    if state.windows.contains_key(window.label()) {
        return Err("Chat is already closing".into());
    }
    state
        .windows
        .insert(window.label().into(), Phase::Allowed(reason));
    drop(state);
    close(window)
}

pub fn request(window: Window) {
    let Some(drain) = closes(&window).start(window.label()) else {
        return;
    };
    tauri::async_runtime::spawn(async move {
        if let Err(error) = wait_and_close(&window, drain).await {
            crate::host::report(window.app_handle(), error);
        }
    });
}

pub async fn drain_and_close(window: Window) -> Result<(), String> {
    let drain = closes(&window)
        .start(window.label())
        .ok_or("Chat is already closing")?;
    wait_and_close(&window, drain).await
}

async fn wait_and_close(window: &Window, (id, rx): Drain) -> Result<(), String> {
    let label = window.label();
    let result = async {
        window.app_handle().emit_to(tauri::EventTarget::webview(label), "drain-chat-draft", id)
            .map_err(|e| e.to_string())?;
        tokio::time::timeout(Duration::from_secs(10), rx).await
            .map_err(|_| "Still waiting for the chat draft to save. The window stayed open. Try closing again.")?
            .map_err(|_| "Chat window closed while saving".to_string())
    }.await;
    if !closes(window).finish(label, id, result.is_ok()) {
        return Err("Chat window changed while saving".into());
    }
    result?;
    close(window)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn chat_close_requires_its_own_drain_and_consumes_permission_once() {
        let mut closes = ChatCloses::default();
        let (id, mut rx) = closes.start("chat-a").unwrap();
        assert!(closes.permission("chat-a").is_none());
        assert!(closes.start("chat-a").is_none());
        closes.acknowledge("chat-b", id);
        assert!(rx.try_recv().is_err());
        closes.acknowledge("chat-a", id);
        assert_eq!(rx.try_recv(), Ok(()));
        assert!(closes.finish("chat-a", id, true));
        assert_eq!(closes.permission("chat-a"), Some("closed"));
        assert!(closes.permission("chat-a").is_none());
    }

    #[test]
    fn chat_close_drops_late_answers_after_timeout_or_reopen() {
        let mut closes = ChatCloses::default();
        let (old, _) = closes.start("chat-a").unwrap();
        assert!(closes.finish("chat-a", old, false));
        assert!(closes.permission("chat-a").is_none());
        let (_, mut rx) = closes.start("chat-a").unwrap();
        closes.acknowledge("chat-a", old);
        assert!(rx.try_recv().is_err());
        assert!(!closes.finish("chat-a", old, true));
        assert!(closes.permission("chat-a").is_none());
    }
}
