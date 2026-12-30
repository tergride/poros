use std::fs::{self, File, TryLockError};
use std::io;
use std::os::unix::fs::{DirBuilderExt, FileTypeExt, MetadataExt};
use std::path::{Path, PathBuf};
use std::time::Duration;

use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{UnixListener, UnixStream};
use tokio::time::{sleep, timeout};

use super::Claim;

const LIMIT: u64 = 64 * 1024;
const TIMEOUT: Duration = Duration::from_secs(5);

pub struct Incoming {
    listener: UnixListener,
    path: PathBuf,
    uid: u32,
    _lock: File,
}

impl Drop for Incoming {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.path);
        let _ = fs::remove_dir(self.path.parent().unwrap());
    }
}

// Keep the socket name short even for a long home directory. Only the holder of
// the profile lock can replace a stale socket after an unclean shutdown.
fn socket_dir(profile: &fs::Metadata) -> PathBuf {
    Path::new("/tmp").join(format!(
        "poros-{}-{:x}-{:x}",
        profile.uid(),
        profile.dev(),
        profile.ino()
    ))
}

fn check_dir(dir: &Path, uid: u32) -> io::Result<()> {
    let meta = fs::symlink_metadata(dir)?;
    if !meta.is_dir() || meta.uid() != uid || meta.mode() & 0o077 != 0 {
        return Err(io::Error::other("unsafe instance directory"));
    }
    Ok(())
}

pub fn claim(data_dir: &Path, args: &[String]) -> io::Result<Claim> {
    tauri::async_runtime::block_on(async {
        timeout(TIMEOUT, claim_or_forward(data_dir, args)).await?
    })
}

async fn claim_or_forward(data_dir: &Path, args: &[String]) -> io::Result<Claim> {
    let profile = File::open(data_dir)?;
    let meta = profile.metadata()?;
    let uid = meta.uid();
    let dir = socket_dir(&meta);
    let path = dir.join("app");
    loop {
        match profile.try_lock() {
            Ok(()) => break,
            Err(TryLockError::WouldBlock) => {}
            Err(TryLockError::Error(err)) => return Err(err),
        }
        if forward(&dir, &path, uid, args).await? {
            return Ok(Claim::Handed);
        }
        // The owner may be starting or exiting. Retry the lock as well as the socket.
        sleep(Duration::from_millis(40)).await;
    }

    if let Err(err) = fs::DirBuilder::new().mode(0o700).create(&dir)
        && err.kind() != io::ErrorKind::AlreadyExists
    {
        return Err(err);
    }
    check_dir(&dir, uid)?;
    match fs::symlink_metadata(&path) {
        Ok(old) if old.file_type().is_socket() && old.uid() == uid => {
            fs::remove_file(&path)?;
        }
        Ok(_) => return Err(io::Error::other("unexpected instance file")),
        Err(err) if err.kind() == io::ErrorKind::NotFound => {}
        Err(err) => return Err(err),
    }
    let listener = UnixListener::bind(&path)?;
    Ok(Claim::Primary(Incoming {
        listener,
        path,
        uid,
        _lock: profile,
    }))
}

// Only retry before a connection is established. Arguments must never be delivered twice.
async fn forward(dir: &Path, path: &Path, uid: u32, args: &[String]) -> io::Result<bool> {
    let data = serde_json::to_vec(args)?;
    if data.len() as u64 > LIMIT {
        return Err(io::Error::other("too many launch arguments"));
    }
    let connect = match check_dir(dir, uid) {
        Ok(()) => UnixStream::connect(path).await,
        Err(err) => Err(err),
    };
    let mut stream = match connect {
        Ok(stream) => stream,
        Err(err)
            if matches!(
                err.kind(),
                io::ErrorKind::NotFound | io::ErrorKind::ConnectionRefused
            ) =>
        {
            return Ok(false);
        }
        Err(err) => return Err(err),
    };
    if stream.peer_cred()?.uid() != uid {
        return Err(io::Error::other("unexpected instance owner"));
    }
    stream.write_all(&data).await?;
    stream.shutdown().await?;
    // Darwin's LOCAL_PEEREPID fails once the peer disconnects. Signal EOF
    // but keep the socket alive until the primary closes its end.
    #[cfg(target_os = "macos")]
    if stream.read(&mut [0]).await? != 0 {
        return Err(io::Error::other("unexpected instance reply"));
    }
    Ok(true)
}

impl Incoming {
    pub fn serve(
        self,
        handler: impl Fn(Vec<String>) + Send + Sync + 'static,
    ) -> Option<tauri::async_runtime::JoinHandle<()>> {
        Some(tauri::async_runtime::spawn(async move {
            while let Ok((stream, _)) = self.listener.accept().await {
                if !stream.peer_cred().is_ok_and(|peer| peer.uid() == self.uid) {
                    continue;
                }
                let mut data = Vec::new();
                if let Ok(Ok(n)) =
                    timeout(TIMEOUT, stream.take(LIMIT + 1).read_to_end(&mut data)).await
                    && n as u64 <= LIMIT
                    && let Ok(args) = serde_json::from_slice(&data)
                {
                    handler(args);
                }
            }
        }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn profile() -> PathBuf {
        let dir =
            std::env::temp_dir().join(format!("poros-instance-{:016x}", getrandom::u64().unwrap()));
        fs::create_dir(&dir).unwrap();
        dir
    }

    #[test]
    fn forwards_links_and_reclaims_stale_socket() {
        let dir = profile();
        // Poll once while the closing owner still holds the lock but has no socket.
        let closing = File::open(&dir).unwrap();
        closing.try_lock().unwrap();
        let claimed = tauri::async_runtime::block_on(async {
            let (claim, ()) = timeout(TIMEOUT, async {
                tokio::join!(biased; claim_or_forward(&dir, &[]), async { drop(closing) })
            })
            .await
            .unwrap();
            claim.unwrap()
        });
        let Claim::Primary(first) = claimed else {
            panic!()
        };
        let path = first.path.clone();
        #[cfg(target_os = "macos")]
        tauri::async_runtime::block_on(async {
            // Delay the credential check until after the sender has finished writing.
            let receive = async {
                let (mut stream, _) = first.listener.accept().await.unwrap();
                let mut data = Vec::new();
                stream.read_to_end(&mut data).await.unwrap();
                assert_eq!(data, b"[]");
                assert_eq!(stream.peer_cred().unwrap().uid(), first.uid);
            };
            let send = forward(path.parent().unwrap(), &path, first.uid, &[]);
            let (sent, ()) = timeout(TIMEOUT, async { tokio::join!(send, receive) })
                .await
                .unwrap();
            assert!(sent.unwrap());
        });
        let (tx, rx) = std::sync::mpsc::channel();
        let task = first
            .serve(move |args| {
                let _ = tx.send(args);
            })
            .unwrap();
        let args = ["poros://test".to_string()];
        assert!(matches!(claim(&dir, &args).unwrap(), Claim::Handed));
        assert_eq!(rx.recv_timeout(TIMEOUT).unwrap(), args);
        assert!(claim(&dir, &["x".repeat(LIMIT as usize)]).is_err());
        task.abort();
        let _ = tauri::async_runtime::block_on(task);
        assert!(!path.exists());
        fs::DirBuilder::new()
            .mode(0o700)
            .create(path.parent().unwrap())
            .unwrap();
        drop(std::os::unix::net::UnixListener::bind(&path).unwrap());
        assert!(matches!(claim(&dir, &[]).unwrap(), Claim::Primary(_)));
        fs::remove_dir(dir).unwrap();
    }

    #[test]
    fn refuses_redirected_socket_directory() {
        let dir = profile();
        let socket = socket_dir(&fs::metadata(&dir).unwrap());
        std::os::unix::fs::symlink(&dir, &socket).unwrap();
        assert!(claim(&dir, &[]).is_err());
        fs::remove_file(socket).unwrap();
        fs::remove_dir(dir).unwrap();
    }
}
