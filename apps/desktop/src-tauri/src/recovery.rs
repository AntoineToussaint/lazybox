//! macOS WebKit may terminate an inactive renderer under memory pressure.
//! Reload the affected page only. A load notification can mean an empty
//! document, so use the app's bootstrap as the acknowledgement instead.
use std::collections::HashMap;
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};
use tauri::{Manager, Webview};

#[derive(Default)]
struct Attempts(HashMap<String, (Instant, bool)>);

impl Attempts {
    fn start(&mut self, label: &str, now: Instant) -> bool {
        self.0
            .retain(|_, (at, _)| now.duration_since(*at) < Duration::from_secs(60));
        if self.0.contains_key(label) {
            return false;
        }
        self.0.insert(label.to_owned(), (now, true));
        true
    }

    fn pending(&self, label: &str, started: Instant) -> bool {
        self.0.get(label) == Some(&(started, true))
    }

    fn forget(&mut self, label: &str) {
        self.0.remove(label);
    }

    fn ready(&mut self, label: &str) {
        if let Some((_, pending)) = self.0.get_mut(label) {
            *pending = false;
        }
    }
}

fn attempts() -> std::sync::MutexGuard<'static, Attempts> {
    static STATE: OnceLock<Mutex<Attempts>> = OnceLock::new();
    STATE
        .get_or_init(Default::default)
        .lock()
        .unwrap_or_else(|e| e.into_inner())
}

pub fn bootstrapped(label: &str) {
    attempts().ready(label);
}

pub fn forget(label: &str) {
    attempts().forget(label);
}

pub fn terminated(view: &Webview) {
    let label = view.label().to_owned();
    if !crate::host::is_app_window(&label) || label == crate::release::SETUP_LABEL {
        // Preserve Tauri's default handling for external content and setup.
        let _ = view.reload();
        return;
    }
    view.state::<crate::runner_http::Requests>().discard(&label);
    let started = Instant::now();
    if !attempts().start(&label, started) {
        eprintln!(
            "Repeated renderer termination in {label}. Use Surfaces → Reconnect This Window."
        );
        return;
    }
    let app = view.app_handle().clone();
    tauri::async_runtime::spawn(async move {
        // Let WebKit finish tearing down its previous process first.
        for delay in [250, 10_000] {
            tokio::time::sleep(Duration::from_millis(delay)).await;
            if !attempts().pending(&label, started) {
                return;
            }
            let Some(window) = app.get_webview(&label) else {
                return;
            };
            eprintln!("Reloading {label} after renderer termination");
            if let Err(err) = window.reload() {
                eprintln!("Renderer recovery failed: {err}");
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn retry_only_the_missing_window_and_bound_crash_loops() {
        let now = Instant::now();
        let mut attempts = Attempts::default();
        assert!(attempts.start("main", now));
        assert!(attempts.start("chat-1", now));
        attempts.ready("chat-1");
        assert!(attempts.pending("main", now));
        assert!(!attempts.pending("chat-1", now));
        assert!(!attempts.start("chat-1", now + Duration::from_secs(5)));
        // Closing and reopening a chat reuses its label, not its retry budget.
        attempts.forget("chat-1");
        let reopened = now + Duration::from_secs(6);
        assert!(attempts.start("chat-1", reopened));
        assert!(!attempts.pending("chat-1", now));
        assert!(attempts.pending("chat-1", reopened));
        attempts.forget("chat-1");
        assert!(!attempts.pending("chat-1", reopened));
        assert!(attempts.pending("main", now));
        assert!(attempts.start("main", now + Duration::from_secs(61)));
        assert!(!attempts.pending("main", now));
    }
}
