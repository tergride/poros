//! Only the pinned network installer can request UAC. Keep its file handles
//! and the installation reservation alive until Windows reports the exit code.

use std::os::windows::ffi::OsStrExt;
use windows_sys::Win32::Foundation::{
    CloseHandle, ERROR_ACCESS_DISABLED_BY_POLICY, ERROR_CANCELLED, GetLastError, WAIT_OBJECT_0,
};
use windows_sys::Win32::System::Threading::{GetExitCodeProcess, INFINITE, WaitForSingleObject};
use windows_sys::Win32::UI::Shell::{
    SEE_MASK_FLAG_NO_UI, SEE_MASK_NOASYNC, SEE_MASK_NOCLOSEPROCESS, SHELLEXECUTEINFOW,
    ShellExecuteExW,
};
use windows_sys::Win32::UI::WindowsAndMessaging::SW_HIDE;

use super::{Action, Setup, checked, failure};
use crate::core_process::{CODE_ELEVATION_CANCELLED, CoreError};

impl Setup {
    pub(super) fn run(self, action: Action) -> Result<(), CoreError> {
        let verb = wide("runas");
        let file: Vec<u16> = self
            .path
            .as_os_str()
            .encode_wide()
            .chain(std::iter::once(0))
            .collect();
        let parameters = wide(match action {
            Action::Install => "install",
            Action::Remove => "remove",
        });
        let directory: Vec<u16> = self
            .path
            .parent()
            .unwrap()
            .as_os_str()
            .encode_wide()
            .chain(std::iter::once(0))
            .collect();
        let mut info = SHELLEXECUTEINFOW {
            cbSize: std::mem::size_of::<SHELLEXECUTEINFOW>() as u32,
            fMask: SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI,
            // ShellExecuteEx disables an owner window even for an automatic decision.
            hwnd: std::ptr::null_mut(),
            lpVerb: verb.as_ptr(),
            lpFile: file.as_ptr(),
            lpParameters: parameters.as_ptr(),
            lpDirectory: directory.as_ptr(),
            nShow: SW_HIDE,
            ..Default::default()
        };
        // SAFETY: the UTF-16 buffers stay alive through the call.
        if unsafe { ShellExecuteExW(&mut info) } == 0 {
            // SAFETY: read the calling thread's last error immediately.
            return Err(match unsafe { GetLastError() } {
                ERROR_CANCELLED | ERROR_ACCESS_DISABLED_BY_POLICY => CoreError::local(
                    CODE_ELEVATION_CANCELLED,
                    "network maintenance was cancelled",
                ),
                _ => failure("Windows could not start network setup"),
            });
        }
        if info.hProcess.is_null() {
            return Err(failure("Windows returned no setup process handle"));
        }
        let mut code = 0;
        // SAFETY: SEE_MASK_NOCLOSEPROCESS transfers the handle to this thread.
        // An interrupted caller must not let a second setup race the first.
        let finished = unsafe {
            let done = WaitForSingleObject(info.hProcess, INFINITE) == WAIT_OBJECT_0
                && GetExitCodeProcess(info.hProcess, &mut code) != 0;
            CloseHandle(info.hProcess);
            done
        };
        checked(finished.then_some(i64::from(code)))
    }
}

fn wide(text: &str) -> Vec<u16> {
    text.encode_utf16().chain(std::iter::once(0)).collect()
}
