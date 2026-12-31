//! The app's requests to its Runners, over one shared HTTP client.
//!
//! tauri-plugin-http builds a new client for every request, so each RPC of a
//! window (dozens of polls a minute) opened its own TCP connection, with no
//! connect timeout. On a loaded machine that piles connections onto a Runner
//! that is already slow to accept them. These commands keep the plugin's
//! request shape (the page's fetch, `runner-fetch.ts`) but send every request
//! through one client: connections to a Runner are kept alive and reused, a
//! connection that cannot be made fails after CONNECT_TIMEOUT, and nothing
//! follows a redirect. Only a Runner's RPC path is reachable, for a Runner
//! this app may call (its own, or one the Runners list allowed), from the
//! app's own pages.
use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Mutex, OnceLock};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::ipc::{InvokeBody, Request, Response};
use tauri::{Manager, State, Webview};
use tauri_plugin_http::reqwest;

/// How long a connection to a Runner may take to open before the request fails.
const CONNECT_TIMEOUT: Duration = Duration::from_secs(3);

fn client() -> &'static reqwest::Client {
    static CLIENT: OnceLock<reqwest::Client> = OnceLock::new();
    CLIENT.get_or_init(|| {
        reqwest::Client::builder()
            .connect_timeout(CONNECT_TIMEOUT)
            .tcp_keepalive(Duration::from_secs(30))
            .pool_idle_timeout(Duration::from_secs(90))
            .redirect(reqwest::redirect::Policy::none())
            .build()
            .expect("the HTTP client builds with static settings")
    })
}

/// Requests in flight (cancellable by their id) and response bodies being read.
#[derive(Default)]
pub struct Requests {
    next: AtomicU64,
    sending: Mutex<HashMap<(String, String), tauri::async_runtime::JoinHandle<()>>>,
    bodies: Mutex<HashMap<(String, u64), Body>>,
}

// Keep a cancellation handle in the registry even during an asynchronous
// read. Removing it wakes a quiet stream and prevents a late reinsertion.
enum Body {
    Idle(reqwest::Response),
    Reading {
        _cancel: tokio::sync::oneshot::Sender<()>,
    },
}

impl Requests {
    pub fn discard(&self, label: &str) {
        if let Ok(mut sending) = self.sending.lock() {
            sending.retain(|(owner, _), task| {
                if owner == label {
                    task.abort();
                }
                owner != label
            });
        }
        if let Ok(mut bodies) = self.bodies.lock() {
            bodies.retain(|(owner, _), _| owner != label);
        }
    }
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct Meta {
    id: String,
    method: String,
    url: String,
    headers: Vec<(String, String)>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Answer {
    status: u16,
    status_text: String,
    headers: Vec<(String, String)>,
    rid: u64,
}

/// Whether `url` is the RPC path of a Runner this app may call.
pub fn allowed(url: &str, origins: &[String]) -> bool {
    let Ok(parsed) = url::Url::parse(url) else {
        return false;
    };
    if parsed.scheme() != "http" || !parsed.username().is_empty() || parsed.password().is_some() {
        return false;
    }
    origins.iter().any(|origin| {
        url.strip_prefix(origin.trim_end_matches('/'))
            .is_some_and(|rest| rest.starts_with(crate::RPC_PATH))
    })
}

fn origins(webview: &Webview) -> Vec<String> {
    let mut origins = Vec::new();
    if let Some(host) = webview.try_state::<crate::host::Host>()
        && let Ok(connection) = host.connection.lock()
    {
        origins.push(connection.url.clone());
    }
    if let Some(runners) = webview.try_state::<crate::runners::Runners>() {
        origins.extend(runners.allowed_origins());
    }
    origins
}

/// Sends a request to a Runner and answers its status and headers; the body
/// is read with `runner_fetch_read_body`. The request's method, URL and
/// headers come in the `runner-request` header, its body is the payload.
#[tauri::command]
pub async fn runner_fetch(
    webview: Webview,
    requests: State<'_, Requests>,
    request: Request<'_>,
) -> Result<Answer, String> {
    crate::host::allow(
        crate::host::is_app_window(webview.label()),
        "only the app's own pages reach a Runner",
    )?;
    let meta = request
        .headers()
        .get("runner-request")
        .and_then(|value| value.to_str().ok())
        .and_then(urlencoding_decode)
        .and_then(|value| serde_json::from_str::<Meta>(&value).ok())
        .ok_or("the request did not say where it goes")?;
    if !allowed(&meta.url, &origins(&webview)) {
        return Err("this page may not reach that address".into());
    }
    let body = match request.body() {
        InvokeBody::Raw(bytes) => bytes.clone(),
        InvokeBody::Json(_) => Vec::new(),
    };
    let method = reqwest::Method::from_bytes(meta.method.as_bytes())
        .map_err(|_| "unknown request method")?;
    let mut builder = client().request(method, &meta.url).body(body);
    for (name, value) in &meta.headers {
        builder = builder.header(name, value);
    }
    // Sent on its own task, so a cancellation (runner_fetch_cancel) ends it at once.
    let (send, answer) = tokio::sync::oneshot::channel();
    let task = tauri::async_runtime::spawn(async move {
        let _ = send.send(builder.send().await);
    });
    requests
        .sending
        .lock()
        .map_err(|e| e.to_string())?
        .insert((webview.label().to_owned(), meta.id.clone()), task);
    let outcome = answer.await;
    // Hold this lock through registering the response so a dying window
    // cannot leave a body behind between the two registries.
    let mut sending = requests.sending.lock().map_err(|e| e.to_string())?;
    if sending
        .remove(&(webview.label().to_owned(), meta.id))
        .is_none()
    {
        return Err("the request was cancelled".into());
    }
    let response = match outcome {
        Ok(Ok(response)) => response,
        Ok(Err(error)) => return Err(sent_error(&error)),
        Err(_) => return Err("the request was cancelled".into()),
    };
    let status = response.status();
    let headers = response
        .headers()
        .iter()
        .filter_map(|(name, value)| Some((name.to_string(), value.to_str().ok()?.to_string())))
        .collect();
    let rid = requests.next.fetch_add(1, Ordering::Relaxed);
    requests
        .bodies
        .lock()
        .map_err(|e| e.to_string())?
        .insert((webview.label().to_owned(), rid), Body::Idle(response));
    Ok(Answer {
        status: status.as_u16(),
        status_text: status.canonical_reason().unwrap_or("").into(),
        headers,
        rid,
    })
}

/// Why a request did not get an answer, in the words fetch callers expect.
fn sent_error(error: &reqwest::Error) -> String {
    if error.is_connect() {
        "connection refused".into()
    } else if error.is_timeout() {
        "the connection timed out".into()
    } else {
        "the connection was reset".into()
    }
}

/// Stops a request still waiting for its answer.
#[tauri::command]
pub fn runner_fetch_cancel(webview: Webview, requests: State<'_, Requests>, id: String) {
    // Only the app's pages start requests, so only they may stop one.
    if !crate::host::is_app_window(webview.label()) {
        return;
    }
    if let Ok(mut sending) = requests.sending.lock()
        && let Some(task) = sending.remove(&(webview.label().to_owned(), id))
    {
        task.abort();
    }
}

/// The next piece of a response's body, ending in 0; an empty piece ending
/// in 1 when the body is over.
#[tauri::command]
pub async fn runner_fetch_read_body(
    webview: Webview,
    requests: State<'_, Requests>,
    rid: u64,
) -> Result<Response, String> {
    // A response body is the app's pages' to read, as its request was theirs to send.
    crate::host::allow(
        crate::host::is_app_window(webview.label()),
        "only the app's own pages read a Runner's answer",
    )?;
    let key = (webview.label().to_owned(), rid);
    let (cancel, cancelled) = tokio::sync::oneshot::channel();
    let mut response = {
        let mut bodies = requests.bodies.lock().map_err(|e| e.to_string())?;
        let Some(slot) = bodies.get_mut(&key) else {
            return Ok(Response::new(vec![1]));
        };
        if matches!(slot, Body::Reading { .. }) {
            return Err("read already in progress".into());
        }
        let Body::Idle(response) = std::mem::replace(slot, Body::Reading { _cancel: cancel })
        else {
            unreachable!()
        };
        response
    };
    let chunk = tokio::select! {
        _ = cancelled => return Ok(Response::new(vec![1])),
        chunk = response.chunk() => chunk,
    };
    let mut bodies = requests.bodies.lock().map_err(|e| e.to_string())?;
    if bodies.remove(&key).is_none() {
        return Ok(Response::new(vec![1]));
    }
    match chunk {
        Ok(Some(bytes)) => {
            bodies.insert(key, Body::Idle(response));
            let mut piece = bytes.to_vec();
            piece.push(0);
            Ok(Response::new(piece))
        }
        Ok(None) => Ok(Response::new(vec![1])),
        Err(error) => Err(sent_error(&error)),
    }
}

/// Lets a response's body go unread.
#[tauri::command]
pub fn runner_fetch_cancel_body(webview: Webview, requests: State<'_, Requests>, rid: u64) {
    // Only the app's pages read an answer, so only they may drop one.
    if !crate::host::is_app_window(webview.label()) {
        return;
    }
    if let Ok(mut bodies) = requests.bodies.lock() {
        bodies.remove(&(webview.label().to_owned(), rid));
    }
}

pub fn urlencoding_decode(value: &str) -> Option<String> {
    url::form_urlencoded::parse(format!("v={}", value.replace('+', "%2B")).as_bytes())
        .find(|(key, _)| key == "v")
        .map(|(_, value)| value.into_owned())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_an_allowed_runner_s_rpc_path_is_reachable() {
        let origins = vec!["http://127.0.0.1:43210".to_string()];
        assert!(allowed(
            "http://127.0.0.1:43210/lazybox.bench.v1.RunnerService/Info",
            &origins
        ));
        assert!(
            !allowed("http://127.0.0.1:43210/other", &origins),
            "another path of the Runner"
        );
        assert!(
            !allowed(
                "http://127.0.0.1:43211/lazybox.bench.v1.RunnerService/Info",
                &origins
            ),
            "another port"
        );
        assert!(
            !allowed(
                "http://127.0.0.1:432100/lazybox.bench.v1.RunnerService/Info",
                &origins
            ),
            "a port that only starts the same"
        );
        assert!(!allowed(
            "https://example.com/lazybox.bench.v1.RunnerService/Info",
            &origins
        ));
        assert!(!allowed(
            "http://user@127.0.0.1:43210/lazybox.bench.v1.RunnerService/Info",
            &origins
        ));
    }

    #[test]
    fn the_request_description_survives_url_encoding() {
        let encoded = "%7B%22a%22%3A%22b%2Bc%22%7D";
        assert_eq!(
            urlencoding_decode(encoded).as_deref(),
            Some("{\"a\":\"b+c\"}")
        );
    }
}

#[test]
fn discarding_a_window_wakes_only_its_pending_reads() {
    use tokio::sync::oneshot::{channel, error::TryRecvError};
    let requests = Requests::default();
    let (a, mut left) = channel();
    let (b, mut right) = channel();
    {
        let mut bodies = requests.bodies.lock().expect("registry");
        bodies.insert(("main".into(), 1), Body::Reading { _cancel: a });
        bodies.insert(("chat".into(), 2), Body::Reading { _cancel: b });
    }
    requests.discard("main");
    assert_eq!(left.try_recv(), Err(TryRecvError::Closed));
    assert_eq!(right.try_recv(), Err(TryRecvError::Empty));
}
