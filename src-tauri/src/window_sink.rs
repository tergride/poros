//! Applies the core state to desktop integration and forwards events to the main window.

use std::sync::Mutex;
use std::sync::atomic::Ordering;

use serde_json::{Value, json};
use tauri::{AppHandle, Emitter, Manager};

use crate::core_process::{Core, CoreState, CoreStatus, Sink};
use crate::system::Integration;
use crate::{Shell, applog, browser_login, hotkeys, show_window, system, tray};

#[derive(Default)]
pub(super) struct WindowSync {
    integration: Mutex<Option<Integration>>,
    settings_revision: Revision,
    connection_revision: Revision,
}

// A reply to a startup query can arrive after a change event or a restart.
// Serialize its last check with invalidation so the newer change always wins.
#[derive(Default)]
struct Revision(Mutex<u64>);

impl Revision {
    fn advance(&self) -> u64 {
        let mut current = self.0.lock().unwrap();
        *current += 1;
        *current
    }

    fn apply(&self, revision: u64, action: impl FnOnce()) {
        let current = self.0.lock().unwrap();
        if *current == revision {
            action();
        }
    }
}

/// The settings the shell acts on: the close button, and autostart once the first setup is done.
fn apply_settings(app: &AppHandle, settings: &Value) {
    let Some(shell) = app.try_state::<Shell>() else {
        return;
    };
    let flag = |name: &str| settings.get(name).and_then(Value::as_bool).unwrap_or(false);
    shell
        .close_to_tray
        .store(flag("closeToTray"), Ordering::Relaxed);
    let keys = settings.get("hotkeys");
    shell.hotkeys.set(
        hotkeys::ACTIONS
            .iter()
            .map(|action| {
                let text = keys
                    .and_then(|k| k.get(*action))
                    .and_then(Value::as_str)
                    .unwrap_or("");
                (action.to_string(), text.to_string())
            })
            .collect(),
    );
    if !flag("onboardingDone") {
        return;
    }
    let integration = Integration {
        autostart: flag("autostart"),
        start_minimized: flag("startMinimized"),
    };
    let mut applied = shell.sync.integration.lock().unwrap();
    if applied.as_ref() == Some(&integration) {
        return;
    }
    let Ok(exe) = std::env::current_exe() else {
        return;
    };
    match system::apply(&exe, integration) {
        Ok(()) => *applied = Some(integration),
        Err(error) => {
            eprintln!("poros: autostart: {error}");
            applog::write(&format!("shell: autostart: {error}"));
        }
    }
}

/// Core events and state changes go to the interface as `core-event` and `core-status`; the shell takes what it
/// needs from them on the way.
pub(super) struct WindowSink(pub(super) AppHandle);

impl Sink for WindowSink {
    fn event(&self, generation: u64, method: &str, params: Value) {
        match method {
            "settings.changed" => {
                self.0.state::<Shell>().sync.settings_revision.advance();
                apply_settings(&self.0, &params);
            }
            "connection.changed" => {
                self.0.state::<Shell>().sync.connection_revision.advance();
                browser_login::sync(&self.0, generation, &params);
                tray::set_look(&self.0, tray::Look::of(&params));
            }
            _ => {}
        }
        let _ = self.0.emit_to(
            "main",
            "core-event",
            json!({ "generation": generation, "method": method, "params": params }),
        );
    }

    fn status(&self, status: &CoreStatus) {
        let shell = self.0.state::<Shell>();
        let settings_revision = shell.sync.settings_revision.advance();
        let connection_revision = shell.sync.connection_revision.advance();
        if status.state == CoreState::Ready && status.reason.is_none() {
            let app = self.0.clone();
            let generation = status.generation;
            // Setup registers Core after starting its supervisor.
            let _ = self.0.run_on_main_thread(move || {
                if app.state::<Shell>().exiting.load(Ordering::Relaxed) {
                    return;
                }
                let core = app.state::<Core>().inner().clone();
                tauri::async_runtime::spawn(async move {
                    let shell = app.state::<Shell>();
                    if let Ok(settings) = core.call(generation, "settings.get", Value::Null).await {
                        shell.sync.settings_revision.apply(settings_revision, || {
                            apply_settings(&app, &settings);
                        });
                    }
                    if let Ok(connection) =
                        core.call(generation, "connection.state", Value::Null).await
                    {
                        shell
                            .sync
                            .connection_revision
                            .apply(connection_revision, || {
                                tray::set_look(&app, tray::Look::of(&connection));
                            });
                    }
                });
            });
        } else if status.state != CoreState::Ready {
            browser_login::clear(&self.0);
            tray::set_look(&self.0, tray::Look::Off);
            if status.needs_input() {
                let app = self.0.clone();
                let _ = self.0.run_on_main_thread(move || {
                    if !app.state::<Shell>().exiting.load(Ordering::Relaxed)
                        && app.state::<Core>().status().needs_input()
                    {
                        show_window(&app);
                    }
                });
            }
        }
        let _ = self.0.emit_to("main", "core-status", status);
    }
}

#[cfg(test)]
mod tests {
    use super::Revision;

    #[test]
    fn late_state_replies_cannot_undo_newer_events() {
        let settings = Revision::default();
        let connection = Revision::default();
        let initial_settings = settings.advance();
        let initial_connection = connection.advance();
        let mut applied = Vec::new();
        connection.advance();
        settings.apply(initial_settings, || applied.push("settings"));
        connection.apply(initial_connection, || applied.push("stale connection"));
        let restarted = settings.advance();
        settings.apply(initial_settings, || applied.push("old core"));
        settings.apply(restarted, || applied.push("new core"));
        assert_eq!(applied, ["settings", "new core"]);
    }
}
