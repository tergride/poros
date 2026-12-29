//! Command registration and the webview boundary for the desktop shell.

mod core;
mod desktop;

use crate::{browser_login, update};

pub(super) fn invoke(invoke: tauri::ipc::Invoke<tauri::Wry>) -> bool {
    // External login pages have no access to the shell or the core.
    if invoke.message.webview_ref().label() != "main" {
        invoke.resolver.reject("unavailable");
        return true;
    }
    let commands: fn(tauri::ipc::Invoke<tauri::Wry>) -> bool = tauri::generate_handler![
        browser_login::app_browser_login,
        desktop::app_show,
        desktop::app_hide,
        desktop::app_exit,
        desktop::app_data_conflict,
        update::app_update,
        desktop::app_log,
        desktop::app_open_logs,
        desktop::app_open_data,
        desktop::app_open_url,
        desktop::app_copy,
        desktop::app_capture_exclude,
        desktop::hotkeys_failed,
        desktop::app_save_file,
        desktop::take_links,
        desktop::url_scheme_get,
        desktop::url_scheme_set,
        desktop::cleanup_scan,
        desktop::cleanup_run,
        core::core_call,
        core::core_status,
        core::core_elevate,
        core::core_restart,
        core::core_profile_access,
        core::core_reset_data
    ];
    commands(invoke)
}
