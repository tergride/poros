//! The elevated setup utility is the only bundled program the shell trusts to
//! identify an installed worker. Its exact bytes are pinned at build time.
use std::fs::{File, OpenOptions};
use std::io::{self, Read};
use std::os::windows::fs::{MetadataExt, OpenOptionsExt};
use std::path::{Component, Path, PathBuf, Prefix};
use std::process::Stdio;
use std::time::Duration;

use serde_json::json;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, BufReader};
use tokio::process::Command;

use super::{CODE_START_FAILED, CoreConfig, CoreError, Prepared};

pub(super) mod maintenance;

const SETUP: &str = "PorosNetworkSetup.exe";
const CORE: &str = "PorosCore.exe";
const EXPECTED: &[u8] = include_bytes!(env!("POROS_NETWORK_SETUP"));
const EXIT_WORKER_BUSY: i64 = 12;
const FILE_SHARE_READ: u32 = 1;
const FILE_ATTRIBUTE_REPARSE_POINT: u32 = 0x400;
const FILE_FLAG_OPEN_REPARSE_POINT: u32 = 0x0020_0000;
const FILE_FLAG_BACKUP_SEMANTICS: u32 = 0x0200_0000;
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

fn failure(message: &'static str) -> CoreError {
    CoreError {
        code: CODE_START_FAILED,
        message: message.into(),
        data: Some(json!({"reason":"tun_unavailable"})),
    }
}

fn local_path(path: &Path) -> bool {
    let mut parts = path.components();
    matches!(parts.next(), Some(Component::Prefix(p)) if matches!(p.kind(), Prefix::Disk(_)))
        && parts.next() == Some(Component::RootDir)
        && parts.all(|part| matches!(part, Component::Normal(_)))
}

fn pin(path: &Path, directory: bool) -> io::Result<File> {
    let file = OpenOptions::new()
        .read(true)
        .share_mode(FILE_SHARE_READ)
        .custom_flags(FILE_FLAG_OPEN_REPARSE_POINT | FILE_FLAG_BACKUP_SEMANTICS)
        .open(path)?;
    let meta = file.metadata()?;
    if meta.file_attributes() & FILE_ATTRIBUTE_REPARSE_POINT != 0
        || meta.is_dir() != directory
        || (!directory && !meta.is_file())
    {
        return Err(io::ErrorKind::PermissionDenied.into());
    }
    Ok(file)
}

struct Setup {
    path: PathBuf,
    _handles: Vec<File>,
}

impl Setup {
    fn open(source: &Path) -> io::Result<Self> {
        if !local_path(source) || source.file_name() != Some(CORE.as_ref()) {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        let path = source.with_file_name(SETUP);
        let mut parents: Vec<_> = path
            .ancestors()
            .skip(1)
            .filter(|p| p.parent().is_some())
            .collect();
        parents.reverse();
        let mut handles = Vec::with_capacity(parents.len() + 1);
        for dir in parents {
            handles.push(pin(dir, true)?);
        }
        let mut file = pin(&path, false)?;
        if file.metadata()?.len() != EXPECTED.len() as u64 {
            return Err(io::ErrorKind::InvalidData.into());
        }
        let mut bytes = vec![0; EXPECTED.len()];
        file.read_exact(&mut bytes)?;
        if bytes != EXPECTED {
            return Err(io::ErrorKind::InvalidData.into());
        }
        handles.push(file);
        Ok(Self {
            path,
            _handles: handles,
        })
    }

    async fn verified(source: PathBuf) -> Result<Self, CoreError> {
        tokio::task::spawn_blocking(move || Self::open(&source))
            .await
            .ok()
            .and_then(Result::ok)
            .ok_or_else(|| failure("cannot verify the network setup program"))
    }
}

fn worker_path(line: &str) -> Option<PathBuf> {
    let line = line.strip_suffix('\n')?;
    let path = PathBuf::from(line);
    if line.contains(['\r', '\n', '\0'])
        || !local_path(&path)
        || path.file_name()? != CORE
        || path.parent()?.file_name()? != "PorosNetwork"
    {
        return None;
    }
    Some(path)
}

pub(super) async fn prepare(
    config: &CoreConfig,
    replaces: Option<u32>,
) -> Result<Prepared, CoreError> {
    let Some(pid) = replaces.filter(|pid| *pid != 0) else {
        return Err(failure("a running portable core is required"));
    };
    let setup = Setup::verified(config.program.clone()).await?;
    let mut verifier = Command::new(&setup.path)
        .arg("worker")
        .current_dir(setup.path.parent().unwrap())
        .creation_flags(CREATE_NO_WINDOW)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .kill_on_drop(true)
        .spawn()
        .map_err(|_| failure("cannot start the network verifier"))?;
    let lifetime = verifier
        .stdin
        .take()
        .ok_or_else(|| failure("missing verifier input"))?;
    let reply = verifier
        .stdout
        .take()
        .ok_or_else(|| failure("missing verifier output"))?;
    let mut line = String::new();
    let mut reader = BufReader::new(reply.take(128 * 1024));
    let read = tokio::time::timeout(Duration::from_secs(10), reader.read_line(&mut line)).await;
    let Some(program) = read
        .ok()
        .and_then(Result::ok)
        .and_then(|_| worker_path(&line))
    else {
        return Err(failure("a compatible network component is required"));
    };
    let worker = CoreConfig {
        program,
        data_dir: config.data_dir.clone(),
    };
    let mut next = super::prepare(&worker, false, Some(pid)).await?;
    let expected = next.process.pid();
    let result = tokio::select! {
        ready = next.listener.connect(expected) => {
            ready.map_err(|_|failure("cannot confirm the network worker"))
        }
        exit = next.process.wait() => {
            if exit.code == Some(EXIT_WORKER_BUSY) {
                Err(CoreError { data: Some(json!({"reason":"tun_taken"})), ..failure("the tunnel is in use") })
            } else {
                Err(failure("the network worker is unavailable"))
            }
        }
        _ = verifier.wait() => Err(failure("network verification stopped")),
        _ = tokio::time::sleep(Duration::from_secs(30)) => Err(failure("network worker readiness timed out")),
    };
    if let Err(error) = result {
        next.process.kill().await;
        return Err(error);
    }
    drop(lifetime);
    if !matches!(tokio::time::timeout(Duration::from_secs(3),verifier.wait()).await,Ok(Ok(status)) if status.success())
    {
        next.process.kill().await;
        return Err(failure("network package verification failed"));
    }
    Ok(next)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_local_installed_worker_can_be_selected() {
        let expected = r"C:\Program Files\PorosNetwork\PorosCore.exe";
        assert_eq!(
            worker_path(&format!("{expected}\n")).as_deref(),
            Some(Path::new(expected))
        );
        for bad in [
            "PorosNetwork\\PorosCore.exe\n",
            "C:\\apps\\PorosCore.exe\n",
            "C:\\..\\PorosNetwork\\PorosCore.exe\n",
            "C:\\PorosNetwork\\Other.exe\n",
            "\\\\remote\\apps\\PorosNetwork\\PorosCore.exe\n",
            "C:\\PorosNetwork\\PorosCore.exe\nmore\n",
            "C:\\PorosNetwork\\PorosCore.exe\0\n",
            expected,
        ] {
            assert!(worker_path(bad).is_none());
        }
    }

    #[test]
    fn verified_setup_remains_pinned_and_rejects_modified_bytes() {
        let dir = std::env::temp_dir().join(format!(
            "poros-package-{}",
            super::super::random_hex(8).unwrap()
        ));
        std::fs::create_dir(&dir).unwrap();
        let executable = dir.join(SETUP);
        let source = dir.join(CORE);
        std::fs::write(&executable, EXPECTED).unwrap();
        let setup = Setup::open(&source).unwrap();
        assert!(std::fs::write(&executable, b"different").is_err());
        assert!(std::fs::rename(&dir, dir.with_extension("other")).is_err());
        drop(setup);
        let mut bytes = EXPECTED.to_vec();
        bytes[0] ^= 1;
        std::fs::write(&executable, &bytes).unwrap();
        assert!(Setup::open(&source).is_err());
        std::fs::remove_file(executable).unwrap();
        std::fs::remove_dir(dir).unwrap();
    }
}
