//! A window can keep processing messages while Windows has disabled input to it.

use std::time::{Duration, Instant};

use tauri::WebviewWindow;

use crate::applog;

// The getter waits for the main thread. Sample on a separate thread so a busy window
// neither holds up the core nor queues more probes while the first one waits.
pub fn observe(window: WebviewWindow) {
    std::thread::spawn(move || {
        let start = Instant::now();
        let mut worst = Duration::ZERO;
        let mut at = Duration::ZERO;
        let mut disabled = None;
        while start.elapsed() < Duration::from_secs(15) {
            std::thread::sleep(Duration::from_millis(100));
            let sent = Instant::now();
            let Ok(enabled) = window.is_enabled() else {
                return;
            };
            let delay = sent.elapsed();
            if delay > worst {
                worst = delay;
                at = sent.duration_since(start);
            }
            if !enabled && disabled.is_none() {
                disabled = Some(start.elapsed());
            } else if enabled && let Some(since) = disabled.take() {
                applog::write(&format!(
                    "startup: window input disabled at +{} ms for about {} ms",
                    since.as_millis(),
                    (start.elapsed() - since).as_millis()
                ));
            }
        }
        if disabled.is_some() {
            applog::write("startup: window input still disabled at end of observation");
        }
        applog::write(&format!(
            "startup: longest window queue delay {} ms at +{} ms",
            worst.as_millis(),
            at.as_millis(),
        ));
    });
}
