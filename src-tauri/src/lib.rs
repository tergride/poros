mod applog;
mod browser_login;
mod clipboard;
mod commands;
mod core_launch;
mod core_process;
mod core_profile;
mod core_rpc;
mod data_dir;
mod fatal;
mod hotkeys;
mod instance;
mod savefile;
mod screen;
mod startup;
mod system;
mod tray;
mod update;
mod weblink;
mod window_sink;

use std::path::PathBuf;
use std::sync::Mutex;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tauri::webview::{PermissionKind, PermissionResponse};
use tauri::{AppHandle, Emitter, Manager, RunEvent, WebviewUrl, WebviewWindowBuilder, WindowEvent};

use crate::core_process::{Core, CoreConfig};
use crate::instance::Claim;
use crate::window_sink::{WindowSink, WindowSync};

/// The version of a release build, from `POROS_VERSION` at build time; a local build has none.
pub const VERSION: &str = match option_env!("POROS_VERSION") {
    Some(version) => version,
    None => "",
};

/// What the shell keeps besides the core.
struct Shell {
    /// The window's close button hides it to the tray; follows the core's settings. Until they come it closes
    /// Poros: a core that never starts gives the tray no menu to quit from.
    close_to_tray: AtomicBool,
    /// `poros://` links from the command line and from later starts, until the interface takes them.
    links: Mutex<Vec<String>>,
    sync: WindowSync,
    data_conflict: Option<data_dir::Conflict>,
    /// Poros is on its way out: nothing starts any more.
    exiting: AtomicBool,
    /// The server that takes the arguments of later starts; it closes first on the way out, so that a start in
    /// the meantime runs as a Poros of its own instead of handing its links to one that is going away.
    instance: Mutex<Option<tauri::async_runtime::JoinHandle<()>>>,
    /// The shortcuts of Windows from the settings.
    hotkeys: hotkeys::Hotkeys,
}

/// How often the shell looks whether the page in the window still runs, and how long it waits for the answer.
const PAGE_CHECK: Duration = Duration::from_secs(2);
const PAGE_TIMEOUT: Duration = Duration::from_secs(3);

/// Reloads the page of the window when its renderer is gone: WebView2 then shows a page of its own, with no title
/// bar in a window without decorations, so the user could neither use nor close it. A page that twice in a row does
/// not answer, or answers without Poros in it, is loaded again. Only a visible window is looked at.
///
/// It runs on a thread of its own: asking the window whether it is visible waits for the main thread, and a task of
/// the async runtime that waited so would hold up the others, the core's among them, while Poros exits.
fn watch_page(app: AppHandle) {
    std::thread::spawn(move || {
        let mut silent = 0;
        loop {
            std::thread::sleep(PAGE_CHECK);
            if app.state::<Shell>().exiting.load(Ordering::Relaxed) {
                return;
            }
            let Some(window) = app.get_webview_window("main") else {
                return;
            };
            if !window.is_visible().unwrap_or(false) {
                silent = 0;
                continue;
            }
            let (tx, rx) = std::sync::mpsc::channel();
            let tx = Mutex::new(Some(tx));
            let asked = window.eval_with_callback(
                "typeof window.__TAURI_INTERNALS__ === 'object'",
                move |answer| {
                    if let Some(tx) = tx.lock().unwrap().take() {
                        let _ = tx.send(answer == "true");
                    }
                },
            );
            let answer = asked.ok().and_then(|()| rx.recv_timeout(PAGE_TIMEOUT).ok());
            if answer == Some(true) {
                silent = 0;
                continue;
            }
            silent += 1;
            if silent >= 2 && !app.state::<Shell>().exiting.load(Ordering::Relaxed) {
                eprintln!("poros: the window shows no working Poros page; loading it again");
                applog::write("shell: the window shows no working Poros page; loading it again");
                let _ = window.reload();
                silent = 0;
            }
        }
    });
}

fn show_window(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.show();
        let _ = window.unminimize();
        let _ = window.set_focus();
    }
}

fn add_links(app: &AppHandle, args: &[String]) {
    let links: Vec<String> = args
        .iter()
        .filter(|arg| arg.contains("://"))
        .cloned()
        .collect();
    if links.is_empty() {
        return;
    }
    if let Some(shell) = app.try_state::<Shell>() {
        shell.links.lock().unwrap().extend(links);
    }
    let _ = app.emit_to("main", "app-links", ());
}

/// The first size of the window, in logical pixels: 1180×760, made smaller to fit the screen above the taskbar, as
/// at 150% on a 1080p screen, where the bottom of the window would be under the taskbar, but not below its minimum.
fn window_size(work_area: Option<(f64, f64)>) -> (f64, f64) {
    let (width, height) = work_area.unwrap_or((f64::MAX, f64::MAX));
    (
        width.clamp(MIN_WIDTH, 1180.0),
        height.clamp(MIN_HEIGHT, 760.0),
    )
}

const MIN_WIDTH: f64 = 900.0;
const MIN_HEIGHT: f64 = 600.0;

/// The core sits next to the program; POROS_CORE_PATH points elsewhere, for `tauri dev`.
fn core_program() -> PathBuf {
    if let Some(path) = std::env::var_os("POROS_CORE_PATH") {
        return path.into();
    }
    let name = if cfg!(windows) {
        "PorosCore.exe"
    } else {
        "PorosCore"
    };
    std::env::current_exe()
        .ok()
        .and_then(|exe| exe.parent().map(|dir| dir.join(name)))
        .unwrap_or_else(|| name.into())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    #[cfg(windows)]
    if tauri::webview_version().is_err() {
        fatal::webview_missing();
        return;
    }

    let args: Vec<String> = std::env::args().skip(1).collect();
    // A second start for the same data hands its links to the running Poros, which shows its window; one from
    // another folder of the user, or in a folder another user runs, says so and ends.
    #[cfg(windows)]
    let incoming = match data_dir::portable() {
        Some(dir) => match tauri::async_runtime::block_on(async { instance::claim(&dir, &args) }) {
            Ok(Claim::Primary(incoming)) => Some(incoming),
            Ok(Claim::Handed) => return,
            Ok(Claim::OtherCopy(path)) => {
                fatal::other_copy(&path);
                return;
            }
            Ok(Claim::OtherUser) => {
                fatal::folder_of_other_user();
                return;
            }
            Err(error) => {
                eprintln!("poros: one copy per user and folder: {error}");
                None
            }
        },
        None => None,
    };
    let minimized = args.iter().any(|arg| arg == "--minimized");

    let app = tauri::Builder::default()
        .invoke_handler(commands::invoke)
        .on_window_event(|window, event| {
            if window.label() != "main" {
                return;
            }
            if let WindowEvent::Destroyed = event {
                browser_login::clear(window.app_handle());
            }
            if let WindowEvent::CloseRequested { api, .. } = event {
                let to_tray = window
                    .app_handle()
                    .try_state::<Shell>()
                    .is_some_and(|shell| shell.close_to_tray.load(Ordering::Relaxed));
                if to_tray {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .setup(move |app| {
            let (data_dir, data_conflict) = match data_dir::resolve(app.handle()) {
                Ok(dir) => dir,
                Err(dir) => fatal::data_dir_unwritable(&dir),
            };
            #[cfg(not(windows))]
            let incoming = match instance::claim(&data_dir, &args)? {
                Claim::Primary(incoming) => Some(incoming),
                Claim::Handed => {
                    app.handle().exit(0);
                    return Ok(());
                }
            };
            applog::init(&data_dir);
            applog::write(&format!(
                "shell: Poros {} started{}",
                if VERSION.is_empty() {
                    "without a version"
                } else {
                    VERSION
                },
                if minimized { ", minimized" } else { "" },
            ));
            #[cfg(windows)]
            if let Err(error) = core_launch::open_to_administrators() {
                applog::write(&format!(
                    "shell: a core with another administrator's rights cannot watch the window: {error}"
                ));
            }
            // «Show the window» is the shell's own; the other actions are the interface's, as the items of the tray.
            let on_action = app.handle().clone();
            let on_failed = app.handle().clone();
            let hotkeys = hotkeys::Hotkeys::start(
                move |action| {
                    if action == "show" {
                        let app = on_action.clone();
                        let _ = on_action.run_on_main_thread(move || show_window(&app));
                    } else {
                        let _ = on_action.emit_to("main", "hotkey", action);
                    }
                },
                move |failed| {
                    let _ = on_failed.emit_to("main", "hotkeys-failed", failed);
                },
            );
            app.manage(browser_login::Logins::new(&data_dir));
            app.manage(Shell {
                close_to_tray: AtomicBool::new(false),
                links: Mutex::new(Vec::new()),
                sync: WindowSync::default(),
                data_conflict,
                exiting: AtomicBool::new(false),
                instance: Mutex::new(None),
                hotkeys,
            });
            add_links(app.handle(), &args);
            tray::create(app.handle(), show_window)?;
            let core = Core::start(
                CoreConfig {
                    program: core_program(),
                    data_dir: data_dir.clone(),
                },
                WindowSink(app.handle().clone()),
            );
            app.manage(core);

            let work_area = app.primary_monitor().ok().flatten().map(|monitor| {
                monitor
                    .work_area()
                    .size
                    .to_logical::<f64>(monitor.scale_factor())
            });
            let (width, height) = window_size(work_area.map(|area| (area.width, area.height)));
            let builder = WebviewWindowBuilder::new(app, "main", WebviewUrl::default())
                .title("Poros")
                .inner_size(width, height)
                .min_inner_size(MIN_WIDTH, MIN_HEIGHT)
                .center()
                .decorations(false)
                .visible(!minimized)
                // A picture dropped on the presets page goes to the page itself, as in a browser.
                .disable_drag_drop_handler()
                // The paste buttons read the clipboard; WebView2 would first ask, as a browser does on a site.
                .on_permission_request(|_, kind| match kind {
                    PermissionKind::ClipboardRead => PermissionResponse::Allow,
                    _ => PermissionResponse::Default,
                });
            // The portable build keeps the WebView2 profile in its own folder instead of %LOCALAPPDATA%.
            #[cfg(windows)]
            let builder = builder.data_directory(data_dir.join("webview"));
            let window = builder.build()?;
            if !minimized {
                startup::observe(window);
            } else if app.state::<Core>().status().needs_input() {
                // A profile prompt can precede the creation of a hidden login window.
                show_window(app.handle());
            }
            watch_page(app.handle().clone());

            if let Some(incoming) = incoming {
                let handle = app.handle().clone();
                let server = incoming.serve(move |args| {
                    add_links(&handle, &args);
                    show_window(&handle);
                });
                *app.state::<Shell>().instance.lock().unwrap() = server;
            }
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("Poros failed to start");

    app.run(|handle, event| {
        #[cfg(target_os = "macos")]
        if let RunEvent::Reopen { .. } = event {
            show_window(handle);
        }
        if let RunEvent::Exit = event {
            browser_login::clear(handle);
            // Poros is gone for the user at once: the core may take a while to close its connection.
            if let Some(shell) = handle.try_state::<Shell>() {
                shell.exiting.store(true, Ordering::Relaxed);
                if let Some(server) = shell.instance.lock().unwrap().take() {
                    server.abort();
                }
            }
            if let Some(window) = handle.get_webview_window("main") {
                let _ = window.hide();
            }
            let _ = handle.remove_tray_by_id(tray::ID);
            // Let the core close its data before the process goes.
            if let Some(core) = handle.try_state::<Core>() {
                tauri::async_runtime::block_on(core.shutdown());
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_window_fits_above_the_taskbar() {
        assert_eq!(window_size(None), (1180.0, 760.0));
        // 1920×1008 physical pixels above the taskbar at 150%.
        assert_eq!(window_size(Some((1280.0, 672.0))), (1180.0, 672.0));
        assert_eq!(window_size(Some((800.0, 500.0))), (MIN_WIDTH, MIN_HEIGHT));
    }
}
