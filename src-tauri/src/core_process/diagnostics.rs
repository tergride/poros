//! Bounded crash diagnostics from the child's stderr or the core log.

use std::collections::VecDeque;
use std::io::{Read, Seek, SeekFrom};
use std::path::Path;
use std::sync::{Arc, Mutex};

use tokio::io::{AsyncRead, AsyncReadExt};

use crate::core_launch::Process;

const TAIL_LINES: usize = 20;
const TAIL_BYTES: usize = 64 * 1024;

#[derive(Clone, Default)]
pub(super) struct Tail(Arc<Mutex<VecDeque<u8>>>);

impl Tail {
    pub(super) fn collect(process: &mut Process) -> Self {
        let tail = Self::default();
        if let Process::Child(child) = process
            && let Some(stderr) = child.stderr.take()
        {
            let output = tail.clone();
            tauri::async_runtime::spawn(async move {
                output.read(stderr).await;
            });
        }
        tail
    }

    async fn read(&self, mut source: impl AsyncRead + Unpin) {
        // The core can stop in the middle of a line, or write one without any line breaks.
        let mut chunk = [0; 4096];
        while let Ok(count) = source.read(&mut chunk).await {
            if count == 0 {
                break;
            }
            let mut bytes = self.0.lock().unwrap();
            let overflow = (bytes.len() + count).saturating_sub(TAIL_BYTES);
            bytes.drain(..overflow);
            bytes.extend(&chunk[..count]);
        }
    }

    pub(super) fn describe(&self, reason: String, data_dir: &Path) -> String {
        let mut lines = final_lines(self.0.lock().unwrap().make_contiguous());
        if lines.is_empty() {
            lines = log_tail(data_dir);
        }
        if lines.is_empty() {
            reason
        } else {
            format!("{reason}: {}", lines.join("\n"))
        }
    }
}

fn log_tail(data_dir: &Path) -> Vec<String> {
    let Ok(mut file) = std::fs::File::open(data_dir.join("logs").join("core.log")) else {
        return Vec::new();
    };
    let Ok(size) = file.metadata().map(|meta| meta.len()) else {
        return Vec::new();
    };
    let start = size.saturating_sub(TAIL_BYTES as u64);
    if file.seek(SeekFrom::Start(start)).is_err() {
        return Vec::new();
    }
    let mut bytes = Vec::new();
    if file.take(size - start).read_to_end(&mut bytes).is_err() {
        return Vec::new();
    }
    final_lines(&bytes)
}

fn final_lines(bytes: &[u8]) -> Vec<String> {
    let text = String::from_utf8_lossy(bytes);
    // Replacing a partial or invalid character can expand the text.
    let start = text.ceil_char_boundary(text.len().saturating_sub(TAIL_BYTES));
    let mut lines: Vec<String> = text[start..]
        .rsplit_terminator('\n')
        .take(TAIL_LINES)
        .map(|line| line.trim_end_matches('\r').to_owned())
        .collect();
    lines.reverse();
    lines
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::core_process::random_hex;

    #[tokio::test]
    async fn crash_stderr_is_bounded_even_for_one_long_line() {
        for byte in [b'x', 0xff] {
            let mut input = vec![byte; TAIL_BYTES * 2];
            input.extend("последняя строка".as_bytes());
            let tail = Tail::default();
            tail.read(input.as_slice()).await;
            assert_eq!(tail.0.lock().unwrap().len(), TAIL_BYTES);
            let reason = tail.describe("stopped".into(), Path::new("unused"));
            assert!(reason.ends_with("последняя строка"));
            assert!(reason.len() <= "stopped: ".len() + TAIL_BYTES);
        }
    }

    #[tokio::test]
    async fn stderr_keeps_the_last_lines_in_order_across_read_boundaries() {
        let input = "x".repeat(4095) + "ж\r\n" + &"line\r\n".repeat(18) + "last";
        let tail = Tail::default();
        tail.read(input.as_bytes()).await;
        assert_eq!(
            tail.describe("stopped".into(), Path::new("unused")),
            format!("stopped: {}", input.replace("\r\n", "\n"))
        );
        tail.read(&b"\r\nnext\r\n"[..]).await;
        assert_eq!(
            tail.describe("stopped".into(), Path::new("unused")),
            format!("stopped: {}last\nnext", "line\n".repeat(18))
        );
    }

    #[test]
    fn crash_log_tail_is_bounded_even_for_one_long_line() {
        let data_dir =
            std::env::temp_dir().join(format!("poros-log-test-{}", random_hex(4).unwrap()));
        std::fs::create_dir_all(data_dir.join("logs")).unwrap();
        let mut bytes = vec![b'x'; TAIL_BYTES * 2];
        bytes.extend(b"\nlast line\n");
        std::fs::write(data_dir.join("logs/core.log"), bytes).unwrap();
        let reason = Tail::default().describe("stopped".into(), &data_dir);
        std::fs::remove_dir_all(&data_dir).unwrap();
        assert!(reason.ends_with("last line"));
        assert!(reason.len() - "stopped: ".len() <= TAIL_BYTES);
    }
}
