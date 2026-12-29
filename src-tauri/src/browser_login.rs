//! F5 SAML uses a private, short-lived webview. Only the native shell and the
//! waiting core exchange the gateway URL and the two values needed by OpenConnect.

use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime};

use serde_json::{Value, json};
use tauri::webview::{NewWindowResponse, PageLoadEvent, PermissionResponse, cookie::Cookie};
use tauri::{AppHandle, Manager, Url, WebviewUrl, WebviewWindowBuilder, WindowEvent};

use crate::core_process::{CODE_TIMEOUT, Core, CoreError};

struct Approval {
    generation: u64,
    id: String,
    gateway: String,
    opened: bool,
}

pub struct Logins {
    current: Mutex<Option<Approval>>,
    // A second approval must see the first claim's result before it can request a window.
    claim: tokio::sync::Mutex<()>,
    // Two InPrivate windows in the same WebView2 profile could share a session.
    window: Mutex<()>,
    #[cfg(windows)]
    directory: std::path::PathBuf,
}

impl Logins {
    pub fn new(_data_dir: &Path) -> Self {
        Self {
            current: Mutex::new(None),
            claim: tokio::sync::Mutex::new(()),
            window: Mutex::new(()),
            #[cfg(windows)]
            directory: _data_dir.join("webview-f5"),
        }
    }

    fn pending(&self, generation: u64, id: &str) -> bool {
        self.current
            .lock()
            .unwrap()
            .as_ref()
            .is_some_and(|p| p.generation == generation && p.id == id)
    }

    fn gateway_for_approval(&self, generation: u64, id: &str) -> Option<String> {
        self.current
            .lock()
            .unwrap()
            .as_ref()
            .filter(|p| p.generation == generation && p.id == id && !p.opened)
            .map(|p| p.gateway.clone())
    }

    fn failed_claim(&self, generation: u64, id: &str, error: &CoreError) -> Option<Value> {
        (error.code == CODE_TIMEOUT && self.pending(generation, id))
            .then(|| json!({"id": id, "status": "failed"}))
    }
}

pub fn clear(app: &AppHandle) {
    if let Some(logins) = app.try_state::<Logins>() {
        *logins.current.lock().unwrap() = None;
    }
}

pub fn sync(app: &AppHandle, generation: u64, state: &Value) {
    let Some(logins) = app.try_state::<Logins>() else {
        return;
    };
    let login = &state["login"];
    let approval = match (
        state["state"].as_str(),
        login["id"].as_str(),
        login["gateway"].as_str(),
    ) {
        (Some("starting"), Some(id), Some(gateway)) => Some(Approval {
            generation,
            id: id.into(),
            gateway: gateway.into(),
            opened: login["opened"].as_bool().unwrap_or(false),
        }),
        _ => None,
    };
    let show = approval
        .as_ref()
        .filter(|p| !p.opened)
        .map(|p| p.id.clone());
    *logins.current.lock().unwrap() = approval;
    if let Some(id) = show {
        let handle = app.clone();
        let _ = app.run_on_main_thread(move || {
            if handle
                .state::<Logins>()
                .gateway_for_approval(generation, &id)
                .is_some()
            {
                crate::show_window(&handle);
            }
        });
    }
}

#[tauri::command]
pub async fn app_browser_login(
    app: AppHandle,
    generation: u64,
    id: String,
    allow: bool,
) -> Result<(), CoreError> {
    let logins = app.state::<Logins>();
    let claim = logins.claim.lock().await;
    let Some(gateway) = logins.gateway_for_approval(generation, &id) else {
        return Ok(());
    };
    let core = app.state::<Core>().inner().clone();
    if !allow {
        core.call(
            generation,
            "vpn.browserResult",
            json!({"id": id, "status": "cancelled"}),
        )
        .await?;
        return Ok(());
    }
    let request = match core
        .call(generation, "vpn.browserLogin", json!({"id": id}))
        .await
    {
        Ok(request) => request,
        Err(error) => {
            // The core can mark the login opened before its reply times out.
            if let Some(reply) = logins.failed_claim(generation, &id, &error) {
                let _ = core.call(generation, "vpn.browserResult", reply).await;
            }
            return Err(error);
        }
    };
    drop(claim);
    // WebView2 must not be created or queried synchronously on the event loop.
    tauri::async_runtime::spawn(async move {
        let token = id.clone();
        let result = tauri::async_runtime::spawn_blocking(move || {
            run(&app, generation, &token, &gateway, &request)
        })
        .await
        .unwrap_or(Outcome::Failed);
        let reply = match result {
            Outcome::Session(s) => {
                json!({"id": id, "status": "ok", "mrhSession": s.mrh, "f5St": s.st})
            }
            Outcome::Cancelled => json!({"id": id, "status": "cancelled"}),
            Outcome::Failed => json!({"id": id, "status": "failed"}),
            Outcome::Expired => return,
        };
        // A stop or a newer start may already have discarded this request.
        if core
            .call(generation, "vpn.browserResult", reply)
            .await
            .is_err()
        {
            // A rejected response must not leave the core waiting for the closed window.
            let _ = core
                .call(
                    generation,
                    "vpn.browserResult",
                    json!({"id": id, "status": "failed"}),
                )
                .await;
        }
    });
    Ok(())
}

fn navigation(url: &Url) -> bool {
    url.scheme() == "https"
        && url.username().is_empty()
        && url.password().is_none()
        && url.host_str().is_some_and(|host| {
            let host = host.trim_end_matches('.');
            host != "localhost" && !host.ends_with(".localhost")
        })
}

fn destination(request: &Value, gateway: &str) -> Option<(Url, Instant)> {
    let url = Url::parse(request["url"].as_str()?).ok()?;
    let authority = format!("{}:{}", url.host_str()?, url.port_or_known_default()?);
    if !navigation(&url)
        || url.query().is_some()
        || url.fragment().is_some()
        || !authority.eq_ignore_ascii_case(gateway)
    {
        return None;
    }
    let until =
        SystemTime::UNIX_EPOCH.checked_add(Duration::from_millis(request["expires"].as_u64()?))?;
    let remaining = until.duration_since(SystemTime::now()).ok()?;
    Some((
        url,
        Instant::now() + remaining.min(Duration::from_secs(300)),
    ))
}

struct Session {
    mrh: String,
    st: String,
}

fn session(url: &Url, cookies: &[Cookie<'_>]) -> Option<Session> {
    let get = |name| {
        let mut matches = cookies.iter().filter(|cookie| cookie.name() == name);
        let cookie = matches.next()?;
        if matches.next().is_some()
            || cookie.secure() != Some(true)
            || !cookie
                .domain()?
                .eq_ignore_ascii_case(url.host_str()?.trim_matches(['[', ']']))
            || cookie.path() != Some("/")
            || cookie.value().is_empty()
        {
            return None;
        }
        Some(cookie.value().to_owned())
    };
    Some(Session {
        mrh: get("MRHSession")?,
        st: get("F5_ST")?,
    })
}

enum Outcome {
    Session(Session),
    Cancelled,
    Failed,
    Expired,
}

fn run(app: &AppHandle, generation: u64, id: &str, gateway: &str, request: &Value) -> Outcome {
    let logins = app.state::<Logins>();
    let _exclusive = logins.window.lock().unwrap();
    if !logins.pending(generation, id) {
        return Outcome::Expired;
    }
    let Some((url, deadline)) = destination(request, gateway) else {
        return Outcome::Failed;
    };
    // Older runtimes can silently fall back to a normal controller without InPrivate.
    #[cfg(windows)]
    if tauri::webview_version()
        .ok()
        .and_then(|v| v.split('.').next()?.parse::<u32>().ok())
        .is_none_or(|major| major < 102)
    {
        return Outcome::Failed;
    }
    let loaded = Arc::new(AtomicBool::new(false));
    let page = loaded.clone();
    let origin = url.origin();
    let builder = WebviewWindowBuilder::new(app, "f5-login", WebviewUrl::External(url.clone()))
        .title(format!("Poros · F5 · {gateway}"))
        .inner_size(640., 720.)
        .center()
        .incognito(true)
        .devtools(false)
        .on_navigation(navigation)
        .on_new_window(|_, _| NewWindowResponse::Deny)
        .on_download(|_, _| false)
        .on_permission_request(|_, _| PermissionResponse::Deny)
        .on_page_load(move |window, event| {
            let site = event.url().origin();
            page.store(
                event.event() == PageLoadEvent::Finished && site == origin,
                Ordering::Release,
            );
            let _ = window.set_title(&format!("Poros · F5 · {}", site.ascii_serialization()));
        });
    #[cfg(windows)]
    let builder = builder.data_directory(logins.directory.clone());
    let Ok(window) = builder.build() else {
        return Outcome::Failed;
    };
    let (closed, wait) = std::sync::mpsc::channel();
    window.on_window_event(move |event| {
        if matches!(event, WindowEvent::Destroyed) {
            let _ = closed.send(());
        }
    });
    let result = loop {
        if !logins.pending(generation, id) || Instant::now() >= deadline {
            break Outcome::Expired;
        }
        if !matches!(
            wait.recv_timeout(Duration::from_millis(350)),
            Err(std::sync::mpsc::RecvTimeoutError::Timeout)
        ) {
            return Outcome::Cancelled;
        }
        if !loaded.load(Ordering::Acquire)
            || !window.url().is_ok_and(|at| at.origin() == url.origin())
        {
            continue;
        }
        let Ok(cookies) = window.cookies_for_url(url.clone()) else {
            break Outcome::Failed;
        };
        if let Some(session) = session(&url, &cookies)
            && loaded.load(Ordering::Acquire)
            && logins.pending(generation, id)
        {
            break Outcome::Session(session);
        }
    };
    if window.destroy().is_ok() {
        let _ = wait.recv_timeout(Duration::from_secs(2));
    }
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_timeout_for_the_current_login_can_fail_its_claim() {
        let logins = Logins::new(Path::new("."));
        *logins.current.lock().unwrap() = Some(Approval {
            generation: 3,
            id: "active".into(),
            gateway: "vpn.example.org:443".into(),
            opened: true,
        });
        assert!(logins.gateway_for_approval(3, "active").is_none());
        let timeout = CoreError::local(CODE_TIMEOUT, "timeout");
        assert_eq!(
            logins.failed_claim(3, "active", &timeout),
            Some(json!({"id": "active", "status": "failed"}))
        );
        assert!(logins.failed_claim(3, "older", &timeout).is_none());
        assert!(logins.failed_claim(2, "active", &timeout).is_none());
        assert!(!logins.pending(2, "active"));
        let rejected = CoreError::local(1, "already opened");
        assert!(logins.failed_claim(3, "active", &rejected).is_none());
        *logins.current.lock().unwrap() = None;
        assert!(logins.failed_claim(3, "active", &timeout).is_none());
    }

    #[test]
    fn only_the_approved_gateway_starts_a_private_session() {
        let expires = SystemTime::now()
            .duration_since(SystemTime::UNIX_EPOCH)
            .unwrap()
            .as_millis()
            + 60000;
        let request = json!({"url":"https://vpn.example.org:443/staff","expires":expires});
        assert!(destination(&request, "vpn.example.org:443").is_some());
        assert!(destination(&request, "vpn.example.org:8443").is_none());
        assert!(destination(&request, "other.example.org:443").is_none());
        let mut stale = request;
        stale["expires"] = json!(1);
        assert!(destination(&stale, "vpn.example.org:443").is_none());
        assert!(navigation(
            &Url::parse("https://id.example.org/sso?SAMLRequest=test").unwrap()
        ));
        for raw in [
            "http://vpn.example.org",
            "https://vpn.example.org@other.example.org/",
            "https://tauri.localhost/",
            "https://ipc.localhost./",
            "tauri://localhost/",
            "file:///test",
            "data:text/plain,test",
        ] {
            assert!(!navigation(&Url::parse(raw).unwrap()));
        }
    }

    #[test]
    fn only_the_two_secure_gateway_cookies_complete_a_login() {
        let url = Url::parse("https://vpn.example.org/login").unwrap();
        let cookie = |name| {
            Cookie::build((name, "test"))
                .domain("vpn.example.org")
                .secure(true)
                .path("/")
                .build()
        };
        let a = cookie("MRHSession");
        let b = cookie("F5_ST");
        assert!(session(&url, &[a.clone(), b.clone(), cookie("other")]).is_some());
        assert!(session(&url, std::slice::from_ref(&a)).is_none());
        assert!(session(&url, &[a.clone(), b.clone(), b.clone()]).is_none());
        for domain in ["id.example.org", ".example.org"] {
            let mut other = b.clone();
            other.set_domain(domain);
            assert!(session(&url, &[a.clone(), other]).is_none());
        }
        let mut other = b.clone();
        other.set_path("/other");
        assert!(session(&url, &[a.clone(), other]).is_none());
        let mut insecure = b;
        insecure.set_secure(false);
        assert!(session(&url, &[a, insecure]).is_none());
    }
}
