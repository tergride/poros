//! Opens a web page of the outside, as the site and the support of a subscription's provider, in the browser of the
//! system. The address comes from the provider, so only a plain http or https one is opened: anything else handed to
//! the shell could start a program or open a file.

/// The longest address that is opened.
const MAX_LEN: usize = 2048;

/// The address as it is opened, or None for one that is no plain web address: http or https, a host of letters,
/// digits, dots, hyphens, a port or an IPv6 address in brackets, and no name or password before the host.
pub fn checked(url: &str) -> Option<&str> {
    let url = url.trim();
    if url.len() > MAX_LEN || url.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return None;
    }
    let scheme = url.find("://")?;
    if !matches!(
        url[..scheme].to_ascii_lowercase().as_str(),
        "http" | "https"
    ) {
        return None;
    }
    let rest = &url[scheme + 3..];
    let host = rest.split(['/', '?', '#']).next().unwrap_or_default();
    let allowed = |c: char| c.is_alphanumeric() || matches!(c, '.' | '-' | ':' | '[' | ']');
    if host.is_empty() || !host.chars().all(allowed) {
        return None;
    }
    Some(url)
}

/// Opens the address in the browser of the system.
pub fn open(url: &str) -> Result<(), String> {
    let url = checked(url).ok_or_else(|| "this is not a web address".to_string())?;
    native::open(url)
}

#[cfg(windows)]
mod native {
    use std::iter::once;
    use std::ptr::null_mut;

    use windows_sys::Win32::UI::Shell::ShellExecuteW;
    use windows_sys::Win32::UI::WindowsAndMessaging::SW_SHOWNORMAL;

    fn wide(text: &str) -> Vec<u16> {
        text.encode_utf16().chain(once(0)).collect()
    }

    pub fn open(url: &str) -> Result<(), String> {
        let (verb, url) = (wide("open"), wide(url));
        // SAFETY: both strings end with a zero and live until the call returns.
        let done = unsafe {
            ShellExecuteW(
                null_mut(),
                verb.as_ptr(),
                url.as_ptr(),
                null_mut(),
                null_mut(),
                SW_SHOWNORMAL,
            )
        };
        // ShellExecuteW gives a value above 32 when it worked.
        if done as usize > 32 {
            Ok(())
        } else {
            Err(format!(
                "Windows did not open the address ({})",
                done as usize
            ))
        }
    }
}

#[cfg(not(windows))]
pub fn open_external(target: &std::ffi::OsStr) -> Result<(), String> {
    use std::process::Command;
    let mut command = if cfg!(target_os = "macos") {
        Command::new("/usr/bin/open")
    } else if std::path::Path::new("/usr/bin/gio").exists() {
        let mut gio = Command::new("/usr/bin/gio");
        gio.arg("open");
        gio
    } else {
        Command::new("xdg-open")
    };
    let status = command
        .arg(target)
        .status()
        .map_err(|err| err.to_string())?;
    if status.success() {
        Ok(())
    } else {
        Err(format!("the system opener exited with {status}"))
    }
}

#[cfg(not(windows))]
mod native {
    pub fn open(url: &str) -> Result<(), String> {
        super::open_external(url.as_ref())
    }
}

#[cfg(test)]
mod tests {
    use super::checked;

    #[test]
    fn takes_web_addresses() {
        for url in [
            "https://provider.example.com/account",
            "http://provider.example.com",
            "HTTPS://t.me/provider_support",
            "https://[2001:db8::1]:8443/cabinet?id=1#top",
            "https://провайдер.рф/личный-кабинет",
            "  https://provider.example.com/  ",
        ] {
            assert!(checked(url).is_some(), "{url}");
        }
        assert_eq!(
            checked(" https://a.example.com "),
            Some("https://a.example.com")
        );
    }

    #[test]
    fn refuses_what_is_no_web_address() {
        let long = format!("https://example.com/{}", "a".repeat(2048));
        for url in [
            "",
            "provider.example.com",
            "file:///C:/Windows/System32/calc.exe",
            "C:\\Windows\\System32\\calc.exe",
            "tg://resolve?domain=provider",
            "javascript:alert(1)",
            "ms-settings:network",
            "https://",
            "https:///path",
            "https://user:password@provider.example.com",
            "https://provider.example.com/a b",
            "https://provider.example.com/\u{0}",
            "https://provider.example.com\n/next",
            "https://provider_example.com",
            long.as_str(),
        ] {
            assert_eq!(checked(url), None, "{url}");
        }
    }
}
