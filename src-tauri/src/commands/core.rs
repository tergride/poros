//! Core calls exposed to the main window. Privileged shell methods have dedicated entry points.

use serde_json::Value;

use crate::core_process::{Core, CoreError, CoreStatus};
use crate::{applog, core_profile};

#[tauri::command]
pub(super) async fn core_call(
    core: tauri::State<'_, Core>,
    generation: u64,
    method: String,
    params: Option<Value>,
) -> Result<Value, CoreError> {
    check_window_method(&method)?;
    core.call(generation, &method, params.unwrap_or(Value::Null))
        .await
}

fn check_window_method(method: &str) -> Result<(), CoreError> {
    if method.starts_with("vpn.browser")
        || matches!(
            method,
            "hello"
                | "updates.install"
                | "updates.cancelInstall"
                | "app.elevation"
                | "app.handOver"
        )
    {
        return Err(CoreError::local(-32601, "unknown method"));
    }
    Ok(())
}

#[tauri::command]
pub(super) fn core_status(core: tauri::State<'_, Core>) -> CoreStatus {
    core.status()
}

/// Restarts the core with administrator rights for TUN.
#[tauri::command]
pub(super) async fn core_elevate(
    core: tauri::State<'_, Core>,
    revision: u64,
) -> Result<(), CoreError> {
    applog::write("shell: asking for administrator rights");
    let result = core.elevate(revision).await;
    if let Err(error) = &result {
        applog::write(&format!(
            "shell: the core did not get the rights: {}",
            error.message
        ));
    }
    result
}

/// Restarts the core without rights; it also brings back a core that gave up.
#[tauri::command]
pub(super) async fn core_restart(
    core: tauri::State<'_, Core>,
    revision: u64,
    tunnel: Option<bool>,
) -> Result<(), CoreError> {
    if tunnel == Some(true) {
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        return core.tunnel(revision).await;
        #[cfg(not(all(windows, target_arch = "x86_64", feature = "windows-tun-service")))]
        return Err(CoreError::local(-32601, "network worker unavailable"));
    }
    core.restart(revision).await
}

#[tauri::command]
pub(super) async fn core_profile_access(
    core: tauri::State<'_, Core>,
    revision: u64,
    request: core_profile::ProfileRequest,
) -> Result<(), CoreError> {
    core.open_profile(revision, request).await
}

/// Puts the data file the core cannot read aside and starts a core on clean data; the user asked for it.
#[tauri::command]
pub(super) async fn core_reset_data(
    core: tauri::State<'_, Core>,
    revision: u64,
) -> Result<(), CoreError> {
    core.reset_data(revision).await
}

#[cfg(test)]
mod tests {
    use super::check_window_method;

    #[test]
    fn the_window_cannot_call_shell_only_methods() {
        for method in [
            "hello",
            "app.elevation",
            "app.handOver",
            "vpn.browserLogin",
            "vpn.browserResult",
            "vpn.browserFuture",
            "updates.install",
            "updates.cancelInstall",
        ] {
            let error = check_window_method(method).expect_err(method);
            assert_eq!(error.code, -32601, "{method}");
            assert!(error.data.is_none());
        }
        for method in ["app.info", "connection.state", "killSwitch.state"] {
            check_window_method(method).expect(method);
        }
    }
}
