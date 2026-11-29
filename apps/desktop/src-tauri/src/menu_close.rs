//! What closing from the menu bar needs from AppKit. The menu takes a key
//! before the page does (every page is a child webview), so the page cannot
//! ignore the repeats of a held key: they are dropped before the menu.
use std::sync::Mutex;

/// The keys that act once a press, as the menu's accelerators name them.
static ONCE: Mutex<Vec<String>> = Mutex::new(Vec::new());

/// Holding one of these keys (⌘W) acts once, not on one panel or window after another.
pub fn set_keys_that_act_once(keys: Vec<String>) {
    if let Ok(mut once) = ONCE.lock() {
        *once = keys;
    }
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
struct Modifiers {
    command: bool,
    control: bool,
    option: bool,
    shift: bool,
}

/// Whether `accelerator` ("Cmd+Shift+W") is this key with these modifiers.
fn names(accelerator: &str, held: Modifiers, key: &str) -> bool {
    let Some((modifiers, name)) = accelerator.rsplit_once('+') else {
        return false;
    };
    let mut wanted = Modifiers::default();
    for modifier in modifiers.split('+') {
        match modifier {
            "Cmd" | "CmdOrCtrl" => wanted.command = true,
            "Ctrl" => wanted.control = true,
            "Alt" => wanted.option = true,
            "Shift" => wanted.shift = true,
            _ => return false,
        }
    }
    wanted == held && name.eq_ignore_ascii_case(key)
}

/// Drops the repeats of the keys that act once, before the menu sees them.
#[cfg(target_os = "macos")]
pub fn watch_held_keys() {
    use block2::RcBlock;
    use objc2_app_kit::{NSEvent, NSEventMask, NSEventModifierFlags as Flags};
    use std::ptr::NonNull;

    let filter = RcBlock::new(|pressed: NonNull<NSEvent>| -> *mut NSEvent {
        // SAFETY: AppKit passes a valid event; only key-down events, which
        // `isARepeat` and the characters require, match the mask.
        let event = unsafe { pressed.as_ref() };
        if event.isARepeat() {
            let flags = event.modifierFlags();
            let held = Modifiers {
                command: flags.contains(Flags::Command),
                control: flags.contains(Flags::Control),
                option: flags.contains(Flags::Option),
                shift: flags.contains(Flags::Shift),
            };
            let key = event
                .charactersIgnoringModifiers()
                .map(|key| key.to_string())
                .unwrap_or_default();
            if ONCE
                .lock()
                .is_ok_and(|once| once.iter().any(|name| names(name, held, &key)))
            {
                return std::ptr::null_mut();
            }
        }
        pressed.as_ptr()
    });
    // SAFETY: the block returns the valid event it was given, or null to drop it.
    let monitor = unsafe {
        NSEvent::addLocalMonitorForEventsMatchingMask_handler(NSEventMask::KeyDown, &filter)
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
    fn a_key_is_matched_with_exactly_its_modifiers() {
        let command = Modifiers {
            command: true,
            ..Default::default()
        };
        let shifted = Modifiers {
            shift: true,
            ..command
        };
        assert!(names("Cmd+W", command, "w"));
        assert!(names("CmdOrCtrl+Shift+W", shifted, "W"));
        assert!(!names("Cmd+W", shifted, "W"));
        assert!(!names("Cmd+Shift+W", command, "w"));
        assert!(!names("Cmd+W", command, "t"));
        assert!(!names("Cmd+W", Modifiers::default(), "w"));
        assert!(!names("W", Modifiers::default(), "w"));
    }
}
