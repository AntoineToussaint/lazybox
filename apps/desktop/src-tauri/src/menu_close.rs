//! What closing from the menu bar needs from AppKit. The menu takes a key
//! before the page does (every page is a child webview), and its events reach
//! the host later, through the event loop.
use std::{
    sync::Mutex,
    time::{Duration, Instant},
};

/// When a held key last repeated.
static REPEATED: Mutex<Option<Instant>> = Mutex::new(None);

/// A menu event follows its key at once; a click never follows a repeat this closely.
const FOLLOWS: Duration = Duration::from_millis(100);

fn follows(repeated: Option<Instant>, now: Instant) -> bool {
    repeated.is_some_and(|at| now.saturating_duration_since(at) < FOLLOWS)
}

/// Whether the menu event being handled comes from a key held down, so that
/// holding ⌘W closes one panel or window, not one after another.
pub fn from_held_key() -> bool {
    REPEATED
        .lock()
        .is_ok_and(|repeated| follows(*repeated, Instant::now()))
}

/// Notes every repeat of a held key, before the menu sees it.
#[cfg(target_os = "macos")]
pub fn watch_held_keys() {
    use block2::RcBlock;
    use objc2_app_kit::{NSEvent, NSEventMask};
    use std::ptr::NonNull;

    let note = RcBlock::new(|event: NonNull<NSEvent>| -> *mut NSEvent {
        // SAFETY: AppKit passes a valid event; only key-down events, which
        // `isARepeat` requires, match the mask. The event goes on unchanged.
        if unsafe { event.as_ref() }.isARepeat()
            && let Ok(mut repeated) = REPEATED.lock()
        {
            *repeated = Some(Instant::now());
        }
        event.as_ptr()
    });
    // SAFETY: the block returns the valid event it was given.
    let monitor = unsafe {
        NSEvent::addLocalMonitorForEventsMatchingMask_handler(NSEventMask::KeyDown, &note)
    };
    // It watches for as long as the app runs.
    std::mem::forget(monitor);
}
#[cfg(not(target_os = "macos"))]
pub fn watch_held_keys() {}

/// Asks the window in front to close, as the platform's own Close Window item
/// does: a Lazybox window (`CloseRequested`) or a macOS panel such as About.
#[cfg(target_os = "macos")]
pub fn close_front(_app: &tauri::AppHandle) -> Result<(), String> {
    use objc2::{MainThreadMarker, sel};
    use objc2_app_kit::NSApplication;

    let mtm = MainThreadMarker::new().ok_or("Windows close on the main thread only")?;
    // SAFETY: `performClose:` takes any sender; with no target AppKit finds
    // who answers it, starting from the key window.
    unsafe {
        NSApplication::sharedApplication(mtm).sendAction_to_from(sel!(performClose:), None, None)
    };
    Ok(())
}
#[cfg(not(target_os = "macos"))]
pub fn close_front(app: &tauri::AppHandle) -> Result<(), String> {
    use tauri::Manager;
    app.get_focused_window()
        .map_or(Ok(()), |window| window.close().map_err(|e| e.to_string()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_an_event_right_after_a_repeat_comes_from_a_held_key() {
        let at = Instant::now();
        assert!(!follows(None, at));
        assert!(follows(Some(at), at + Duration::from_millis(5)));
        assert!(!follows(Some(at), at + FOLLOWS));
    }
}
