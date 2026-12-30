//! Launches the child core and prepares its private channel.

use std::path::Path;

use tokio::process::{Child, Command};

/// The launch parameters of the core: its channel, the token the shell greets it with, the data folder, the app's version,
/// the shell's process and account, the core it replaces and a test's release feed.
pub struct Arguments<'a> {
    pub channel: &'a str,
    #[cfg(windows)]
    pub token: &'a str,
    pub data_dir: &'a Path,
    pub wait_pid: Option<u32>,
}

impl Arguments<'_> {
    fn list(&self) -> Vec<String> {
        let mut args = vec![
            "--pipe".to_string(),
            self.channel.to_string(),
            "--data-dir".to_string(),
            self.data_dir.display().to_string(),
            "--host-pid".to_string(),
            std::process::id().to_string(),
        ];
        #[cfg(windows)]
        args.extend(["--token".to_string(), self.token.to_string()]);
        #[cfg(windows)]
        if let Ok(sid) = pipe_security::user_sid() {
            args.push("--host-user".to_string());
            args.push(sid);
        }
        if !crate::VERSION.is_empty() {
            args.push("--version".to_string());
            args.push(crate::VERSION.to_string());
        }
        if let Some(pid) = self.wait_pid {
            args.push("--wait-pid".to_string());
            args.push(pid.to_string());
        }
        // What the kill switch of that window held goes on in this one.
        // A test points the update check at its own release feed.
        if let Some(feed) = std::env::var_os("POROS_UPDATE_FEED") {
            args.push("--update-feed".to_string());
            args.push(feed.to_string_lossy().into_owned());
        }
        args
    }
}

/// How a core's process ended: in words, and its exit code when it had one.
pub struct Exit {
    pub text: String,
    pub code: Option<i64>,
}

/// The core is always a child of the current shell.
pub struct Process {
    pub child: Box<Child>,
}

impl Process {
    pub fn pid(&self) -> Option<u32> {
        self.child.id()
    }

    pub async fn wait(&mut self) -> Exit {
        match self.child.wait().await {
            Ok(status) => Exit {
                text: format!("the core exited with {status}"),
                code: status.code().map(i64::from),
            },
            Err(err) => Exit {
                text: format!("the core is gone: {err}"),
                code: None,
            },
        }
    }

    pub async fn kill(&mut self) {
        let _ = self.child.kill().await;
    }
}

/// Starts the core as a child, without a window.
pub fn spawn(
    program: &Path,
    args: &Arguments,
    stdin: std::process::Stdio,
) -> std::io::Result<Process> {
    let mut command = Command::new(program);
    command
        .args(args.list())
        .stdin(stdin)
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::piped())
        .kill_on_drop(true);
    #[cfg(windows)]
    {
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        command.creation_flags(CREATE_NO_WINDOW);
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        if let Some(dir) = program.parent() {
            command.current_dir(dir);
        }
    }
    command.spawn().map(|child| Process {
        child: Box::new(child),
    })
}

/// Both the core and instance channels belong to the current account.
#[cfg(windows)]
pub mod pipe_security {
    use windows_sys::Win32::Foundation::{CloseHandle, HANDLE, LocalFree};
    use windows_sys::Win32::Security::Authorization::{
        ConvertSidToStringSidW, ConvertStringSecurityDescriptorToSecurityDescriptorW,
        SDDL_REVISION_1,
    };
    use windows_sys::Win32::Security::{
        GetTokenInformation, PSECURITY_DESCRIPTOR, SECURITY_ATTRIBUTES, TOKEN_QUERY, TOKEN_USER,
        TokenUser,
    };
    use windows_sys::Win32::System::Threading::{GetCurrentProcess, OpenProcessToken};

    /// Security attributes that live as long as this value.
    pub struct Attributes {
        pub attributes: SECURITY_ATTRIBUTES,
        descriptor: PSECURITY_DESCRIPTOR,
    }

    impl Drop for Attributes {
        fn drop(&mut self) {
            // SAFETY: the descriptor came from ConvertStringSecurityDescriptorToSecurityDescriptorW.
            unsafe { LocalFree(self.descriptor) };
        }
    }

    /// The SID of this account as text: S-1-5-21-…
    pub fn user_sid() -> std::io::Result<String> {
        // SAFETY: plain Win32 calls on buffers sized by the first GetTokenInformation call; every handle and
        // allocation is released before returning.
        unsafe {
            let mut token: HANDLE = std::ptr::null_mut();
            if OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &mut token) == 0 {
                return Err(std::io::Error::last_os_error());
            }
            let mut size = 0u32;
            GetTokenInformation(token, TokenUser, std::ptr::null_mut(), 0, &mut size);
            let mut buffer = vec![0u64; (size as usize).div_ceil(8)];
            let ok = GetTokenInformation(
                token,
                TokenUser,
                buffer.as_mut_ptr().cast(),
                size,
                &mut size,
            );
            CloseHandle(token);
            if ok == 0 {
                return Err(std::io::Error::last_os_error());
            }
            let user = &*(buffer.as_ptr() as *const TOKEN_USER);
            let mut text: *mut u16 = std::ptr::null_mut();
            if ConvertSidToStringSidW(user.User.Sid, &mut text) == 0 {
                return Err(std::io::Error::last_os_error());
            }
            let length = (0..).take_while(|&i| *text.add(i) != 0).count();
            let sid = String::from_utf16_lossy(std::slice::from_raw_parts(text, length));
            LocalFree(text.cast());
            Ok(sid)
        }
    }

    pub fn attributes() -> std::io::Result<Attributes> {
        from_sddl(&format!("D:P(A;;GA;;;{})", user_sid()?))
    }

    /// Attributes with the access list `sddl` describes.
    pub fn from_sddl(sddl: &str) -> std::io::Result<Attributes> {
        let sddl: Vec<u16> = sddl.encode_utf16().chain(std::iter::once(0)).collect();
        let mut descriptor: PSECURITY_DESCRIPTOR = std::ptr::null_mut();
        // SAFETY: sddl is a NUL-terminated string; the descriptor is freed by Attributes.
        let ok = unsafe {
            ConvertStringSecurityDescriptorToSecurityDescriptorW(
                sddl.as_ptr(),
                SDDL_REVISION_1,
                &mut descriptor,
                std::ptr::null_mut(),
            )
        };
        if ok == 0 {
            return Err(std::io::Error::last_os_error());
        }
        Ok(Attributes {
            attributes: SECURITY_ATTRIBUTES {
                nLength: std::mem::size_of::<SECURITY_ATTRIBUTES>() as u32,
                lpSecurityDescriptor: descriptor,
                bInheritHandle: 0,
            },
            descriptor,
        })
    }
}

#[cfg(all(test, windows))]
mod tests {
    use super::pipe_security;
    use windows_sys::Win32::Foundation::LocalFree;
    use windows_sys::Win32::Security::Authorization::{
        ConvertSecurityDescriptorToStringSecurityDescriptorW, SDDL_REVISION_1,
    };
    use windows_sys::Win32::Security::DACL_SECURITY_INFORMATION;

    #[test]
    fn pipe_access_is_limited_to_the_current_account() {
        let security = pipe_security::attributes().unwrap();
        let mut text: *mut u16 = std::ptr::null_mut();
        // SAFETY: security owns the descriptor until the conversion ends. LocalFree releases the text.
        let sddl = unsafe {
            let ok = ConvertSecurityDescriptorToStringSecurityDescriptorW(
                security.attributes.lpSecurityDescriptor,
                SDDL_REVISION_1,
                DACL_SECURITY_INFORMATION,
                &mut text,
                std::ptr::null_mut(),
            );
            assert_ne!(ok, 0);
            let length = (0..).take_while(|&i| *text.add(i) != 0).count();
            let sddl = String::from_utf16_lossy(std::slice::from_raw_parts(text, length));
            LocalFree(text.cast());
            sddl
        };
        assert_eq!(sddl.matches('(').count(), 1);
        assert!(sddl.starts_with("D:P(A;"));
        let sid = pipe_security::user_sid().unwrap();
        if sid.starts_with("S-1-5-21-") {
            assert!(sddl.ends_with(&format!(";;;{sid})")));
        }
        assert!(!sddl.contains(";;;BA)"));
    }
}
