use super::{CLEANUP_AUTOSTART, CleanupItem, Integration};
use std::fs::{self, OpenOptions};
use std::io::{self, Write};
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};

fn entry_path() -> io::Result<PathBuf> {
    let home = || {
        std::env::var_os("HOME")
            .map(PathBuf::from)
            .filter(|path| path.is_absolute())
            .ok_or_else(|| io::Error::other("missing home directory"))
    };
    #[cfg(target_os = "linux")]
    {
        let config = match std::env::var_os("XDG_CONFIG_HOME").map(PathBuf::from) {
            Some(path) if path.is_absolute() => path,
            _ => home()?.join(".config"),
        };
        Ok(config.join("autostart/dev.tergride.poros.desktop"))
    }
    #[cfg(target_os = "macos")]
    {
        Ok(home()?.join("Library/LaunchAgents/dev.tergride.poros.plist"))
    }
}

fn program(exe: &Path) -> io::Result<&str> {
    exe.to_str()
        .filter(|value| exe.is_absolute() && !value.contains(char::is_control))
        .ok_or_else(|| io::Error::other("unsupported application path"))
}

#[cfg(target_os = "linux")]
fn entry(exe: &Path, minimized: bool) -> io::Result<String> {
    // Desktop Entry string unescaping happens before Exec argument quoting.
    let mut quoted = String::new();
    for c in program(exe)?.chars() {
        match c {
            '\\' => quoted.push_str(r"\\\\"),
            '"' | '$' | '`' => {
                quoted.push_str(r"\\");
                quoted.push(c);
            }
            '%' => quoted.push_str("%%"),
            _ => quoted.push(c),
        }
    }
    let extra = if minimized { " --minimized" } else { "" };
    Ok(format!(
        "[Desktop Entry]\nType=Application\nName=Poros\nExec=\"{quoted}\" --autostart{extra}\nTerminal=false\n"
    ))
}

#[cfg(target_os = "macos")]
fn entry(exe: &Path, minimized: bool) -> io::Result<String> {
    let path = program(exe)?
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;");
    let extra = if minimized {
        "<string>--minimized</string>"
    } else {
        ""
    };
    Ok(format!(
        r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>dev.tergride.poros</string>
<key>ProgramArguments</key><array><string>{path}</string><string>--autostart</string>{extra}</array>
<key>RunAtLoad</key><true/>
<key>LimitLoadToSessionType</key><string>Aqua</string>
</dict></plist>
"#
    ))
}

enum Existing {
    Missing,
    Owned(String),
    Foreign,
}

fn existing(path: &Path, exe: &Path) -> io::Result<Existing> {
    let meta = match path.symlink_metadata() {
        Ok(meta) => meta,
        Err(e) if e.kind() == io::ErrorKind::NotFound => return Ok(Existing::Missing),
        Err(e) => return Err(e),
    };
    if !meta.is_file() || meta.len() > 64 * 1024 {
        return Ok(Existing::Foreign);
    }
    let contents = fs::read(path)?;
    for minimized in [false, true] {
        let expected = entry(exe, minimized)?;
        if contents == expected.as_bytes() {
            return Ok(Existing::Owned(expected));
        }
    }
    Ok(Existing::Foreign)
}

fn update(path: &Path, exe: &Path, integration: Integration) -> io::Result<()> {
    let old = existing(path, exe)?;
    if !integration.autostart {
        if matches!(old, Existing::Owned(_)) {
            fs::remove_file(path)?;
        }
        return Ok(());
    }
    let contents = entry(exe, integration.start_minimized)?;
    match &old {
        Existing::Foreign => return Err(io::Error::other("another login entry exists")),
        Existing::Owned(text) if *text == contents => return Ok(()),
        _ => {}
    }
    let dir = path
        .parent()
        .ok_or_else(|| io::Error::other("missing login directory"))?;
    fs::create_dir_all(dir)?;
    let nonce = getrandom::u64().map_err(|_| io::Error::other("could not create login entry"))?;
    let temp = dir.join(format!(".poros-{nonce:x}.tmp"));
    let mut file = OpenOptions::new()
        .create_new(true)
        .write(true)
        .mode(0o600)
        .open(&temp)?;
    let result = (|| {
        file.write_all(contents.as_bytes())?;
        file.sync_all()?;
        if matches!(old, Existing::Missing) {
            fs::hard_link(&temp, path)
        } else {
            fs::rename(&temp, path)
        }
    })();
    let _ = fs::remove_file(temp);
    result
}

pub fn apply(exe: &Path, integration: Integration) -> io::Result<()> {
    #[cfg(target_os = "macos")]
    if integration.autostart
        && (exe.starts_with("/Volumes")
            || exe
                .components()
                .any(|part| part.as_os_str() == "AppTranslocation"))
    {
        return Err(io::Error::other(
            "move Poros to Applications before enabling login startup",
        ));
    }
    update(&entry_path()?, exe, integration)
}

pub fn cleanup_scan(exe: &Path) -> io::Result<Vec<CleanupItem>> {
    Ok(
        if matches!(existing(&entry_path()?, exe)?, Existing::Owned(_)) {
            vec![CleanupItem::found(CLEANUP_AUTOSTART)]
        } else {
            Vec::new()
        },
    )
}

pub fn cleanup_run(exe: &Path) -> Vec<CleanupItem> {
    match apply(exe, Integration::default()) {
        Ok(()) => Vec::new(),
        Err(error) => vec![CleanupItem::failed(CLEANUP_AUTOSTART, &error)],
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn owns_only_the_login_entry_of_this_executable() {
        let path =
            std::env::temp_dir().join(format!("poros-login-{:x}", getrandom::u64().unwrap()));
        let exe = Path::new("/Apps/Poros & Tools/Poros");
        let other = Path::new("/Other/Poros");
        let mut settings = Integration {
            autostart: true,
            start_minimized: false,
        };
        update(&path, exe, settings).unwrap();
        let data = fs::read_to_string(&path).unwrap();
        assert!(data.contains("--autostart") && !data.contains("--minimized"));
        #[cfg(target_os = "macos")]
        assert!(data.contains("Poros &amp; Tools"));
        #[cfg(target_os = "linux")]
        assert!(data.contains("Exec=\"/Apps/Poros & Tools/Poros\" --autostart"));
        settings.start_minimized = true;
        update(&path, exe, settings).unwrap();
        assert!(fs::read_to_string(&path).unwrap().contains("--minimized"));
        update(&path, other, Integration::default()).unwrap();
        assert!(update(&path, other, settings).is_err());
        update(&path, exe, Integration::default()).unwrap();
        assert!(!path.exists());
        assert!(entry(Path::new("/apps/bad\npath"), false).is_err());
    }
}
