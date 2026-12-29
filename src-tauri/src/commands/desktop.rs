//! Native desktop operations requested by the main window.

use tauri::{AppHandle, Manager};

use crate::system::{CleanupItem, UrlScheme};
use crate::{Shell, applog, clipboard, data_dir, savefile, screen, show_window, system, weblink};

#[tauri::command]
pub(super) fn app_show(app: AppHandle) {
    show_window(&app);
}

#[tauri::command]
pub(super) fn app_hide(app: AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.hide();
    }
}

#[tauri::command]
pub(super) fn app_exit(app: AppHandle) {
    app.exit(0);
}

#[tauri::command]
pub(super) fn app_data_conflict(shell: tauri::State<'_, Shell>) -> Option<data_dir::Conflict> {
    shell.data_conflict.clone()
}

// Clipboard retries, file access and launching Explorer can all stall the window's message loop.
async fn blocking_io(
    action: impl FnOnce() -> Result<(), String> + Send + 'static,
) -> Result<(), String> {
    tauri::async_runtime::spawn_blocking(action)
        .await
        .map_err(|e| e.to_string())?
}

/// A line from the interface for the log: an error it showed the user.
#[tauri::command]
pub(super) async fn app_log(text: String) {
    let _ =
        tauri::async_runtime::spawn_blocking(move || applog::write(&format!("interface: {text}")))
            .await;
}

/// Opens the folder of the logs in Explorer.
#[tauri::command]
pub(super) async fn app_open_logs() -> Result<(), String> {
    blocking_io(applog::open_dir).await
}

/// Opens the data folder in Explorer.
#[tauri::command]
pub(super) async fn app_open_data() -> Result<(), String> {
    blocking_io(applog::open_data_dir).await
}

/// Opens a web page of a subscription's provider in the browser of the system: an http or https address only.
#[tauri::command]
pub(super) async fn app_open_url(url: String) -> Result<(), String> {
    blocking_io(move || weblink::open(&url)).await
}

/// Keeps the window out of snapshots of the screen while the core scans it for QR codes, and lets it back in.
#[tauri::command]
pub(super) fn app_capture_exclude(app: AppHandle, on: bool) -> Result<(), String> {
    let window = app
        .get_webview_window("main")
        .ok_or_else(|| "there is no window".to_string())?;
    screen::exclude_from_capture(&window, on).map_err(|e| e.to_string())
}

#[cfg(any(target_os = "linux", target_os = "macos"))]
async fn desktop_ui<T: Send + 'static>(
    app: AppHandle,
    action: impl FnOnce(&AppHandle) -> std::io::Result<T> + Send + 'static,
) -> Result<T, String> {
    let (tx, rx) = tokio::sync::oneshot::channel();
    let handle = app.clone();
    app.run_on_main_thread(move || {
        let _ = tx.send(action(&handle));
    })
    .map_err(|error| error.to_string())?;
    rx.await
        .map_err(|error| error.to_string())?
        .map_err(|error| error.to_string())
}

/// Only the native dialog selects a destination. Cancellation never writes a file.
#[tauri::command]
pub(super) async fn app_save_file(
    app: AppHandle,
    name: String,
    kind: String,
    text: String,
) -> Result<Option<String>, String> {
    #[cfg(windows)]
    let owner = app
        .get_webview_window("main")
        .and_then(|w| w.hwnd().ok())
        .map_or(0, |h| h.0 as isize);
    #[cfg(not(any(windows, target_os = "linux", target_os = "macos")))]
    let owner = {
        let _ = &app;
        0
    };
    #[cfg(any(target_os = "linux", target_os = "macos"))]
    let task = {
        let Some(path) = desktop_ui(app, move |app| savefile::choose(app, &name, &kind)).await?
        else {
            return Ok(None);
        };
        tauri::async_runtime::spawn_blocking(move || {
            savefile::write_private(&path, &text)?;
            Ok::<_, std::io::Error>(Some(path))
        })
    };
    #[cfg(not(any(target_os = "linux", target_os = "macos")))]
    let task = tauri::async_runtime::spawn_blocking(move || {
        savefile::save(owner, &name, &kind, "*.json", &text)
    });
    task.await
        .map_err(|e| e.to_string())?
        .map(|path| path.map(|p| p.display().to_string()))
        .map_err(|e| e.to_string())
}

/// The actions whose shortcut Windows refused: another program holds it.
#[tauri::command]
pub(super) fn hotkeys_failed(shell: tauri::State<'_, Shell>) -> Vec<String> {
    shell.hotkeys.failed()
}

/// Puts text on the clipboard; the tray copies codes of OTP with it while the window is hidden.
#[tauri::command]
pub(super) async fn app_copy(app: AppHandle, text: String) -> Result<(), String> {
    #[cfg(any(target_os = "linux", target_os = "macos"))]
    {
        desktop_ui(app, move |_| clipboard::write(&text)).await
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos")))]
    {
        let _ = app;
        blocking_io(move || clipboard::write(&text).map_err(|e| e.to_string())).await
    }
}

#[tauri::command]
pub(super) fn url_scheme_get() -> Result<UrlScheme, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    system::url_scheme(&exe).map_err(|e| e.to_string())
}

/// Takes `poros://` links for this copy or gives them up; the answer is what Windows holds afterwards.
#[tauri::command]
pub(super) fn url_scheme_set(on: bool) -> Result<UrlScheme, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    system::set_url_scheme(&exe, on).map_err(|e| e.to_string())
}

/// The traces of the shell outside the folder: the start with Windows and `poros://` links of this copy.
#[tauri::command]
pub(super) fn cleanup_scan() -> Result<Vec<CleanupItem>, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    system::cleanup_scan(&exe).map_err(|e| e.to_string())
}

/// Removes the traces of the shell after the core turned the start with Windows off; the answer is what stays.
#[tauri::command]
pub(super) fn cleanup_run() -> Result<Vec<CleanupItem>, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let left = system::cleanup_run(&exe);
    applog::write(&format!(
        "shell: cleanup: {} kinds of traces stay",
        left.len()
    ));
    for item in &left {
        applog::write(&format!(
            "shell: cleanup: {}: {}",
            item.kind,
            item.error.as_deref().unwrap_or_default()
        ));
    }
    Ok(left)
}

/// The links that came since the last call; `app-links` tells the interface that there are new ones.
#[tauri::command]
pub(super) fn take_links(shell: tauri::State<'_, Shell>) -> Vec<String> {
    std::mem::take(&mut *shell.links.lock().unwrap())
}
