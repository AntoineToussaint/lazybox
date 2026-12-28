//! Optional on-device voice packs. Only the desktop chooses the executable,
//! script and model files. Neither the webview nor a pack supplies commands.
use crate::voice::{SpeakOptions, Voice};
use std::{
    io::Write,
    path::{Path, PathBuf},
    process::{Child, ChildStdin, Command, Stdio},
    sync::Mutex,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Manager};

const ENGINE: &str = "runtime/bin/python";
const SCRIPT: &str = include_str!("local_speech.py");
const PACKS: &[(&str, &str, &[&str])] = &[
    (
        "local:glados",
        "GLaDOS",
        &["glados.onnx", "glados.onnx.json"],
    ),
    (
        "local:vader",
        "Darth Vader",
        &[
            "ryan.onnx",
            "ryan.onnx.json",
            "vader.safetensors",
            "vader.json",
            "contentvec.safetensors",
        ],
    ),
    ("local:hal", "HAL 9000", &["hal.onnx", "hal.onnx.json"]),
];

pub fn directory(app: &AppHandle) -> Option<PathBuf> {
    if !cfg!(all(target_os = "macos", target_arch = "aarch64")) {
        return None;
    }
    app.path()
        .app_local_data_dir()
        .ok()
        .map(|p| p.join("voices"))
}

pub fn available(root: &Path) -> impl Iterator<Item = Voice> + '_ {
    let present = move |name: &str| {
        root.join(name)
            .metadata()
            .is_ok_and(|file| file.is_file() && file.len() > 0)
    };
    PACKS
        .iter()
        .filter(move |(_, _, files)| present(ENGINE) && files.iter().all(|file| present(file)))
        .map(|(id, name, _)| Voice {
            id: (*id).into(),
            name: (*name).into(),
            language: "en-US".into(),
            premium: false,
        })
}

const FAILED: &str =
    "Local voice failed. Check the installed voice pack or choose another narrator.";
const UNAVAILABLE: &str =
    "Local voice unavailable. Reinstall the voice pack or choose another narrator.";

// One child for all desktop windows, from synthesis through the end of playback.
// Never hold the lock while feeding the pipe or waiting for audio to finish.
static ACTIVE: Mutex<Option<Child>> = Mutex::new(None);

pub fn stop() {
    if let Some(mut child) = ACTIVE.lock().unwrap().take() {
        let _ = child.kill();
        let _ = child.wait();
    }
}

pub fn speaking() -> bool {
    ACTIVE.lock().unwrap().is_some()
}

pub struct Playback {
    pid: u32,
    input: ChildStdin,
    text: String,
}

pub fn start(root: &Path, options: SpeakOptions) -> Result<Playback, String> {
    if !available(root).any(|v| v.id == options.voice) {
        return Err(UNAVAILABLE.into());
    }
    let mut cmd = Command::new(root.join(ENGINE));
    cmd.env_clear()
        .env("HF_HUB_OFFLINE", "1")
        .current_dir(root)
        .args([
            "-I",
            "-X",
            "utf8",
            "-c",
            SCRIPT,
            &options.voice,
            &options.rate.clamp(0.5, 2.0).to_string(),
        ]);
    launch(cmd, options.text)
}

fn launch(mut cmd: Command, text: String) -> Result<Playback, String> {
    let mut child = cmd
        .stdin(Stdio::piped())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|_| UNAVAILABLE.to_string())?;
    let playback = Playback {
        pid: child.id(),
        input: child.stdin.take().expect("piped stdin"),
        text,
    };
    *ACTIVE.lock().unwrap() = Some(child);
    Ok(playback)
}

impl Playback {
    pub fn wait(self) -> Result<(), String> {
        let mut input = self.input;
        let sent = input.write_all(self.text.as_bytes()).is_ok();
        drop(input);
        let deadline = Instant::now() + Duration::from_secs(1800);
        loop {
            {
                let mut slot = ACTIVE.lock().unwrap();
                let Some(child) = slot.as_mut().filter(|c| c.id() == self.pid) else {
                    return Ok(()); // stopped or replaced
                };
                match child.try_wait() {
                    Ok(Some(status)) => {
                        *slot = None;
                        return if sent && status.success() {
                            Ok(())
                        } else {
                            Err(FAILED.into())
                        };
                    }
                    Ok(None) if sent && Instant::now() < deadline => {}
                    _ => {
                        let _ = child.kill();
                        let _ = child.wait();
                        *slot = None;
                        return Err(FAILED.into());
                    }
                }
            }
            std::thread::sleep(Duration::from_millis(50));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn catalog_requires_complete_packs_and_rejects_unknown_ids() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path();
        std::fs::create_dir_all(root.join("runtime/bin")).unwrap();
        for name in [ENGINE, "glados.onnx", "ryan.onnx"] {
            std::fs::write(root.join(name), "data").unwrap();
        }
        assert_eq!(available(root).count(), 0);
        std::fs::write(root.join("glados.onnx.json"), "").unwrap();
        assert_eq!(available(root).count(), 0);
        std::fs::write(root.join("glados.onnx.json"), "{}").unwrap();
        assert_eq!(
            available(root).map(|v| v.id).collect::<Vec<_>>(),
            ["local:glados"]
        );
        for name in PACKS[1].2 {
            std::fs::write(root.join(name), "data").unwrap();
        }
        assert_eq!(available(root).count(), 2);
        std::fs::write(root.join("hal.onnx"), "data").unwrap();
        assert_eq!(available(root).count(), 2);
        std::fs::write(root.join("hal.onnx.json"), "{}").unwrap();
        assert_eq!(
            available(root).map(|v| v.id).collect::<Vec<_>>(),
            ["local:glados", "local:vader", "local:hal"]
        );
        assert!(
            start(
                root,
                SpeakOptions {
                    voice: "local:../other".into(),
                    text: "hello".into(),
                    rate: 1.0
                }
            )
            .is_err()
        );
    }

    #[test]
    fn render_ahead_waits_for_playback_and_propagates_device_errors() {
        let output = Command::new("python3")
            .args([
                "-I",
                "-S",
                "-c",
                include_str!("test_local_speech.py"),
                SCRIPT,
            ])
            .output()
            .unwrap();
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
    }

    #[cfg(unix)]
    #[test]
    fn playback_waits_for_completion_reports_failure_and_reaps_on_stop() {
        let run = |script: &str| {
            let mut cmd = Command::new("/bin/sh");
            cmd.args(["-c", script]);
            launch(cmd, "private text".into()).unwrap()
        };
        run("test \"$(cat)\" = 'private text'").wait().unwrap();
        assert!(run("exit 1").wait().is_err());
        let first = run("exec /bin/sleep 15");
        assert!(speaking());
        stop();
        let next = run("exec /bin/sleep 15");
        first.wait().unwrap();
        assert!(speaking());
        stop();
        next.wait().unwrap();
        assert!(!speaking());
    }
}
