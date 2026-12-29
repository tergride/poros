use std::io::Write;

use serde_json::{Value, json};
use tauri::{AppHandle, Manager};

use crate::core_process::{CODE_UPDATE_FAILED, Core, CoreChanges, CoreError};

#[tauri::command]
pub(super) async fn app_update(
    app: AppHandle,
    core: tauri::State<'_, Core>,
    generation: u64,
    version: String,
) -> Result<(), CoreError> {
    reserve_and_start(
        &core.changes,
        &version,
        |method, params| core.call(generation, method, params),
        |install| start_updater(&app, install),
    )
    .await?;
    app.exit(0);
    Ok(())
}

/// Reserve a disconnected session until the shell exits or the updater fails.
pub(super) async fn reserve_and_start<Fut>(
    changes: &CoreChanges,
    version: &str,
    mut call: impl FnMut(&'static str, Value) -> Fut,
    start: impl FnOnce(Value) -> Result<(), CoreError>,
) -> Result<(), CoreError>
where
    Fut: std::future::Future<Output = Result<Value, CoreError>>,
{
    let reservation = changes.install()?;
    let result = call("updates.install", json!({ "version": version }))
        .await
        .and_then(start);
    if result.is_ok() {
        reservation.keep_until_exit();
    } else {
        // A lost reply can still leave the core reserved. Keep replacements out until cancellation.
        let _ = call("updates.cancelInstall", Value::Null).await;
    }
    result
}

fn start_updater(app: &AppHandle, install: Value) -> Result<(), CoreError> {
    let archive = install
        .get("archive")
        .and_then(Value::as_str)
        .ok_or_else(|| CoreError::local(CODE_UPDATE_FAILED, "the core gave no archive"))?;
    let hidden = app
        .get_webview_window("main")
        .and_then(|window| window.is_visible().ok())
        .is_some_and(|visible| !visible);
    let failed = |err: std::io::Error| CoreError::local(CODE_UPDATE_FAILED, err.to_string());
    let exe = std::env::current_exe().map_err(failed)?;
    let dir = exe.parent().unwrap_or(std::path::Path::new("."));
    let updater = dir.join("updater.old");
    std::fs::copy(dir.join("updater.exe"), &updater).map_err(failed)?;
    let mut child = std::process::Command::new(&updater)
        .args(updater_arguments(std::process::id(), archive, dir, hidden))
        .current_dir(dir)
        .stdin(std::process::Stdio::piped())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .spawn()
        .map_err(failed)?;
    // EOF without approval cancels installation if the shell crashes.
    let mut approval = child.stdin.take().expect("piped updater input");
    approval.write_all(b"install\n").map_err(failed)
}

fn updater_arguments(pid: u32, archive: &str, dir: &std::path::Path, hidden: bool) -> Vec<String> {
    let mut args = vec![
        "-pid".to_string(),
        pid.to_string(),
        "-archive".to_string(),
        archive.to_string(),
        "-dir".to_string(),
        dir.display().to_string(),
        "--".to_string(),
    ];
    if hidden {
        args.push("--minimized".to_string());
    }
    args
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::core_process::CODE_TIMEOUT;

    #[tokio::test]
    async fn a_lost_reply_or_failed_launch_releases_the_reservation() {
        let changes = CoreChanges::default();
        for expected in [CODE_TIMEOUT, CODE_UPDATE_FAILED] {
            let mut calls = Vec::new();
            let error = reserve_and_start(
                &changes,
                "0.1.1",
                |method, params| {
                    assert!(changes.install().is_err());
                    calls.push((method, params));
                    std::future::ready(match method {
                        "updates.install" if expected == CODE_TIMEOUT => {
                            Err(CoreError::local(CODE_TIMEOUT, "no reply"))
                        }
                        "updates.install" => Ok(json!({ "archive": "update.zip" })),
                        "updates.cancelInstall" => Ok(Value::Null),
                        _ => panic!("unexpected method: {method}"),
                    })
                },
                |_| Err(CoreError::local(CODE_UPDATE_FAILED, "cannot start updater")),
            )
            .await
            .unwrap_err();
            assert_eq!(error.code, expected);
            assert_eq!(
                calls,
                [
                    ("updates.install", json!({ "version": "0.1.1" })),
                    ("updates.cancelInstall", Value::Null),
                ]
            );
            assert!(changes.install().is_ok());
        }
    }

    #[test]
    fn an_update_only_restores_window_visibility() {
        for hidden in [false, true] {
            let args = updater_arguments(42, "update.zip", std::path::Path::new("Poros"), hidden);
            let poros = args
                .iter()
                .skip_while(|arg| *arg != "--")
                .skip(1)
                .collect::<Vec<_>>();
            assert_eq!(poros.len(), usize::from(hidden));
            if hidden {
                assert_eq!(poros[0], "--minimized");
            }
        }
    }
}
