//! The transport to a newly started core, before the profile handshake.

pub(super) use platform::Listener;

pub(super) fn name() -> Result<String, getrandom::Error> {
    #[cfg(windows)]
    return Ok(format!(r"\\.\pipe\poros-core-{}", super::random_hex(8)?));
    #[cfg(unix)]
    return Ok("@stdin".into());
}

#[cfg(windows)]
mod platform {
    use std::io;

    use tokio::net::windows::named_pipe::{NamedPipeServer, ServerOptions};

    use crate::core_launch::pipe_security;

    pub struct Listener(NamedPipeServer, bool);

    impl Listener {
        /// A single instance that must be the first with this name, so nothing can sit in front of it, open to
        /// this account and administrators only.
        pub fn bind(name: &str, _token: &str) -> io::Result<(Self, std::process::Stdio)> {
            let mut security = pipe_security::attributes()?;
            // SAFETY: the attributes and their descriptor live until create returns.
            unsafe {
                ServerOptions::new()
                    .first_pipe_instance(true)
                    .max_instances(1)
                    .reject_remote_clients(true)
                    .create_with_security_attributes_raw(
                        name,
                        (&raw mut security.attributes).cast(),
                    )
            }
            .map(|pipe| (Self(pipe, false), std::process::Stdio::null()))
        }

        pub async fn connect(&mut self, expected: Option<u32>) -> io::Result<()> {
            if !self.1 {
                self.0.connect().await?;
                self.1 = true;
            }
            if !matches_child(client_pid(&self.0), expected) {
                return Err(io::Error::new(
                    io::ErrorKind::PermissionDenied,
                    "an unexpected process connected to the core channel",
                ));
            }
            Ok(())
        }

        pub async fn accept(mut self, expected: Option<u32>) -> io::Result<NamedPipeServer> {
            self.connect(expected).await?;
            Ok(self.0)
        }
    }

    fn client_pid(pipe: &impl std::os::windows::io::AsRawHandle) -> Option<u32> {
        use windows_sys::Win32::System::Pipes::GetNamedPipeClientProcessId;
        let mut pid = 0u32;
        // SAFETY: the handle is the server end of a connected pipe, owned by the caller for the whole call.
        let ok = unsafe { GetNamedPipeClientProcessId(pipe.as_raw_handle(), &mut pid) };
        (ok != 0).then_some(pid)
    }

    fn matches_child(client: Option<u32>, expected: Option<u32>) -> bool {
        matches!(expected, Some(id) if id != 0 && client == Some(id))
    }

    #[cfg(test)]
    mod tests {
        use super::*;
        use tokio::net::windows::named_pipe::ClientOptions;

        #[test]
        fn the_core_channel_requires_two_confirmed_process_ids() {
            assert!(matches_child(Some(7), Some(7)));
            for (client, expected) in [
                (None, None),
                (Some(0), Some(0)),
                (Some(7), None),
                (None, Some(7)),
                (Some(8), Some(7)),
            ] {
                assert!(!matches_child(client, expected), "{client:?}, {expected:?}");
            }
        }

        #[tokio::test]
        async fn preconnected_workers_still_require_the_expected_process() {
            let client = std::process::id();
            let name = super::super::name().unwrap();
            let (mut listener, _) = Listener::bind(&name, "").unwrap();
            let _peer = ClientOptions::new().open(&name).unwrap();
            listener.connect(Some(client)).await.unwrap();
            let result = listener.accept(Some(client.wrapping_add(1))).await;
            assert_eq!(result.unwrap_err().kind(), io::ErrorKind::PermissionDenied);
        }

        #[tokio::test]
        async fn only_the_expected_client_can_open_the_core_channel() {
            let client = std::process::id();
            for expected in [None, Some(client.wrapping_add(1)), Some(client)] {
                let name = super::super::name().unwrap();
                let (listener, _) = Listener::bind(&name, "").unwrap();
                let _peer = ClientOptions::new().open(&name).unwrap();
                let result = listener.accept(expected).await;
                if expected == Some(client) {
                    result.unwrap();
                } else {
                    assert_eq!(result.unwrap_err().kind(), io::ErrorKind::PermissionDenied);
                }
            }
        }
    }
}

#[cfg(unix)]
mod platform {
    use std::io::Write;
    use std::os::fd::OwnedFd;
    use std::os::unix::net::UnixStream;
    use std::process::Stdio;

    pub struct Listener(tokio::net::UnixStream);

    impl Listener {
        pub fn bind(_name: &str, token: &str) -> std::io::Result<(Self, Stdio)> {
            let (mut shell, core) = UnixStream::pair()?;
            // Only the child inherits this endpoint. The 32-byte token precedes the JSON-RPC stream.
            shell.write_all(token.as_bytes())?;
            shell.set_nonblocking(true)?;
            let stream = tokio::net::UnixStream::from_std(shell)?;
            Ok((Self(stream), Stdio::from(OwnedFd::from(core))))
        }

        pub async fn accept(
            self,
            _expected: Option<u32>,
        ) -> std::io::Result<tokio::net::UnixStream> {
            Ok(self.0)
        }
    }
}
