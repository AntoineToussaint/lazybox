//! The files attached to unsent messages, kept beside the saved views
//! (viewstate.rs). A page's IndexedDB belongs to its web origin, and Dev's
//! origin has a new port at every launch: a draft kept there loses its files
//! while its text, saved natively, comes back.

use sha2::{Digest, Sha256};
use std::{
    fs,
    io::Write,
    path::{Path, PathBuf},
};
use tauri::{
    Manager, Webview,
    ipc::{InvokeBody, Request, Response},
};

/// Above the Runner's limit for one message, with room for the files' names.
const MAX_BYTES: usize = 64 << 20;

/// One opaque value for each draft, by the draft's view key.
struct Repository {
    directory: PathBuf,
    scope: String,
}
impl Repository {
    fn new(root: &Path, scope: &str) -> Self {
        Self {
            directory: root.join(format!("draft-files-{scope}")),
            scope: scope.into(),
        }
    }
    fn path(&self, key: &str) -> Result<PathBuf, String> {
        if !key.starts_with(&format!("{}:", self.scope)) || key.len() > 1024 {
            return Err("Invalid draft scope".into());
        }
        // A key names a session: hashed, it can never name another path.
        let name = crate::host::hex(&Sha256::digest(key.as_bytes()));
        Ok(self.directory.join(name))
    }
    /// The draft's files; empty when it has none.
    fn load(&self, key: &str) -> Result<Vec<u8>, String> {
        match fs::read(self.path(key)?) {
            Ok(bytes) => Ok(bytes),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(Vec::new()),
            Err(e) => Err(e.to_string()),
        }
    }
    /// Replaces the draft's files at once; an empty value removes them.
    fn save(&self, key: &str, bytes: &[u8]) -> Result<(), String> {
        let path = self.path(key)?;
        if bytes.len() > MAX_BYTES {
            return Err("The draft's files are too large to save".into());
        }
        if bytes.is_empty() {
            return match fs::remove_file(path) {
                Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e.to_string()),
                _ => Ok(()),
            };
        }
        fs::create_dir_all(&self.directory).map_err(|e| e.to_string())?;
        // Created readable by its owner only.
        let mut file =
            tempfile::NamedTempFile::new_in(&self.directory).map_err(|e| e.to_string())?;
        file.write_all(bytes).map_err(|e| e.to_string())?;
        file.as_file().sync_all().map_err(|e| e.to_string())?;
        file.persist(path).map_err(|e| e.to_string())?;
        Ok(())
    }
}

fn repository(webview: &Webview) -> Result<Repository, String> {
    crate::host::allow(
        crate::host::is_app_window(webview.label()),
        "only the app's own pages keep draft files",
    )?;
    let app = webview.app_handle();
    let root = app.path().app_local_data_dir().map_err(|e| e.to_string())?;
    Ok(Repository::new(
        &root,
        &app.state::<crate::host::Host>().authority,
    ))
}

/// Keeps a draft's files: the payload, under the key in the `draft-key` header.
#[tauri::command]
pub async fn save_draft_files(webview: Webview, request: Request<'_>) -> Result<(), String> {
    let repository = repository(&webview)?;
    let key = request
        .headers()
        .get("draft-key")
        .and_then(|value| value.to_str().ok())
        .and_then(crate::runner_http::urlencoding_decode)
        .ok_or("the request did not name its draft")?;
    // An empty payload removes the files, so never take another kind for one.
    let InvokeBody::Raw(bytes) = request.body() else {
        return Err("the draft's files did not arrive as bytes".into());
    };
    let bytes = bytes.clone();
    tauri::async_runtime::spawn_blocking(move || repository.save(&key, &bytes))
        .await
        .map_err(|e| e.to_string())?
}

/// A draft's files as they were saved; empty when it has none.
#[tauri::command]
pub async fn load_draft_files(webview: Webview, key: String) -> Result<Response, String> {
    let repository = repository(&webview)?;
    tauri::async_runtime::spawn_blocking(move || repository.load(&key))
        .await
        .map_err(|e| e.to_string())?
        .map(Response::new)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn draft_files_survive_a_restart_stay_scoped_and_leave_with_the_draft() {
        let root = tempfile::tempdir().expect("fixture");
        let key = "runner-one:main:draft:session";
        let repository = Repository::new(root.path(), "runner-one");
        assert!(repository.load(key).expect("no files").is_empty());
        repository.save(key, b"\0drawing\xff").expect("save");

        let restarted = Repository::new(root.path(), "runner-one");
        assert_eq!(restarted.load(key).expect("restored"), b"\0drawing\xff");
        assert!(
            restarted
                .load("runner-one:main:draft:../session")
                .expect("other draft")
                .is_empty()
        );
        assert!(restarted.load("runner-two:main:draft:session").is_err());
        assert!(restarted.save("runner-two:main", b"wrong").is_err());
        assert!(restarted.save(key, &vec![1; MAX_BYTES + 1]).is_err());
        assert_eq!(restarted.load(key).expect("kept"), b"\0drawing\xff");

        restarted.save(key, b"").expect("remove");
        restarted.save(key, b"").expect("remove again");
        assert!(restarted.load(key).expect("removed").is_empty());
        let left = fs::read_dir(&restarted.directory)
            .expect("directory")
            .count();
        assert_eq!(left, 0, "nothing stays on disk");
    }
}
