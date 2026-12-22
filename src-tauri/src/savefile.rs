//! The «Save as» window of the system for a file the interface made, such as a backup. The shell writes the file, so
//! it belongs to the user even while the core runs with the rights of an administrator.

use std::io;
use std::path::PathBuf;

/// Asks where to save `text` as a file named `name` of the kind `kind`, matched by `pattern` such as "*.json", over the
/// window `owner`, and writes it there; None when the user cancels.
#[cfg(windows)]
pub fn save(
    owner: isize,
    name: &str,
    kind: &str,
    pattern: &str,
    text: &str,
) -> io::Result<Option<PathBuf>> {
    use std::os::windows::ffi::OsStringExt;

    use windows_sys::Win32::UI::Controls::Dialogs::{
        CommDlgExtendedError, GetSaveFileNameW, OFN_EXPLORER, OFN_NOCHANGEDIR, OFN_OVERWRITEPROMPT,
        OFN_PATHMUSTEXIST, OPENFILENAMEW,
    };

    let wide = |s: &str| s.encode_utf16().collect::<Vec<u16>>();
    // The kind and its pattern, each ended by a zero, and the list by another.
    let mut filter = wide(&format!("{kind} ({pattern})"));
    filter.push(0);
    filter.extend(wide(pattern));
    filter.extend([0, 0]);
    let extension: Vec<u16> = wide(pattern.trim_start_matches("*."))
        .into_iter()
        .chain(Some(0))
        .collect();
    let mut file = vec![0u16; 32_768];
    let initial = wide(name);
    let length = initial.len().min(file.len() - 1);
    file[..length].copy_from_slice(&initial[..length]);

    let mut dialog = OPENFILENAMEW {
        lStructSize: std::mem::size_of::<OPENFILENAMEW>() as u32,
        hwndOwner: owner as _,
        lpstrFilter: filter.as_ptr(),
        lpstrFile: file.as_mut_ptr(),
        nMaxFile: file.len() as u32,
        lpstrDefExt: extension.as_ptr(),
        Flags: OFN_EXPLORER | OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR,
        ..Default::default()
    };
    if unsafe { GetSaveFileNameW(&mut dialog) } == 0 {
        // Zero is a cancel too: only an error code says otherwise.
        let code = unsafe { CommDlgExtendedError() };
        return if code == 0 {
            Ok(None)
        } else {
            Err(io::Error::other(format!(
                "the «Save as» window failed: {code:#x}"
            )))
        };
    }
    let end = file.iter().position(|&c| c == 0).unwrap_or(file.len());
    let path = PathBuf::from(std::ffi::OsString::from_wide(&file[..end]));
    std::fs::write(&path, text)?;
    Ok(Some(path))
}

#[cfg(any(target_os = "linux", target_os = "macos"))]
pub fn choose(app: &tauri::AppHandle, name: &str, kind: &str) -> io::Result<Option<PathBuf>> {
    if matches!(name, "" | "." | "..")
        || name.contains(['/', '\\'])
        || name.contains(char::is_control)
        || kind.contains(char::is_control)
    {
        return Err(io::ErrorKind::InvalidInput.into());
    }
    choose_path(app, name, kind)
}

#[cfg(target_os = "linux")]
fn choose_path(app: &tauri::AppHandle, name: &str, kind: &str) -> io::Result<Option<PathBuf>> {
    use gtk::prelude::*;
    use tauri::Manager;

    let owner = app
        .get_webview_window("main")
        .and_then(|w| w.gtk_window().ok())
        .ok_or_else(|| io::Error::other("missing parent window"))?;
    let dialog = gtk::FileChooserNative::new(
        Some(kind),
        Some(&owner),
        gtk::FileChooserAction::Save,
        None,
        None,
    );
    dialog.set_modal(true);
    dialog.set_current_name(name);
    dialog.set_do_overwrite_confirmation(true);
    let filter = gtk::FileFilter::new();
    filter.set_name(Some(kind));
    filter.add_pattern("*.json");
    dialog.add_filter(filter);
    match dialog.run() {
        gtk::ResponseType::Accept => dialog
            .filename()
            .map(Some)
            .ok_or_else(|| io::Error::other("expected a local file")),
        gtk::ResponseType::Cancel | gtk::ResponseType::DeleteEvent => Ok(None),
        _ => Err(io::Error::other("save dialog failed")),
    }
}

#[cfg(target_os = "macos")]
fn choose_path(_: &tauri::AppHandle, name: &str, kind: &str) -> io::Result<Option<PathBuf>> {
    use objc2::MainThreadMarker;
    use objc2_app_kit::{NSModalResponseCancel, NSModalResponseOK, NSSavePanel};
    use objc2_foundation::NSString;

    let main = MainThreadMarker::new().ok_or_else(|| io::Error::other("expected main thread"))?;
    let panel = NSSavePanel::savePanel(main);
    panel.setTitle(Some(&NSString::from_str(kind)));
    panel.setNameFieldStringValue(&NSString::from_str(name));
    panel.setCanCreateDirectories(true);
    let response = panel.runModal();
    if response == NSModalResponseCancel {
        return Ok(None);
    }
    if response != NSModalResponseOK {
        return Err(io::Error::other("save dialog failed"));
    }
    panel
        .URL()
        .and_then(|url| url.to_file_path())
        .map(Some)
        .ok_or_else(|| io::Error::other("expected a local file"))
}

#[cfg(any(target_os = "linux", target_os = "macos"))]
pub fn write_private(path: &std::path::Path, text: &str) -> io::Result<()> {
    use std::fs::{self, OpenOptions};
    use std::io::Write;
    use std::os::unix::fs::OpenOptionsExt;

    let directory = path
        .parent()
        .filter(|p| p.is_absolute())
        .ok_or(io::ErrorKind::InvalidInput)?;
    let replace = match path.symlink_metadata() {
        Ok(meta) if meta.is_file() => true,
        Ok(_) => return Err(io::ErrorKind::InvalidInput.into()),
        Err(err) if err.kind() == io::ErrorKind::NotFound => false,
        Err(err) => return Err(err),
    };
    // A backup may contain credentials. Never write into a preexisting inode
    // with unknown permissions or truncate an existing backup on a failed write.
    let nonce = getrandom::u64().map_err(|_| io::Error::other("could not create export"))?;
    let temporary = directory.join(format!(".poros-{nonce:x}.tmp"));
    let mut file = OpenOptions::new()
        .create_new(true)
        .write(true)
        .mode(0o600)
        .open(&temporary)?;
    let result = (|| {
        file.write_all(text.as_bytes())?;
        file.sync_all()?;
        if replace {
            fs::rename(&temporary, path)
        } else {
            fs::hard_link(&temporary, path)
        }
    })();
    let _ = fs::remove_file(temporary);
    result
}

#[cfg(all(test, any(target_os = "linux", target_os = "macos")))]
mod tests {
    use super::*;
    use std::fs;
    use std::os::unix::fs::{PermissionsExt, symlink};

    #[test]
    fn exports_are_private_and_reject_links() {
        let dir =
            std::env::temp_dir().join(format!("poros-export-{:x}", getrandom::u64().unwrap()));
        fs::create_dir(&dir).unwrap();
        let path = dir.join("backup.json");
        let alias = dir.join("old.json");
        write_private(&path, "first").unwrap();
        fs::hard_link(&path, &alias).unwrap();
        write_private(&path, "second").unwrap();
        assert_eq!(fs::read_to_string(&alias).unwrap(), "first");
        assert_eq!(fs::metadata(&path).unwrap().permissions().mode() & 0o077, 0);
        fs::remove_file(&alias).unwrap();
        symlink(&path, &alias).unwrap();
        assert!(write_private(&alias, "third").is_err());
        assert_eq!(fs::read_to_string(&path).unwrap(), "second");
        assert_eq!(fs::read_dir(&dir).unwrap().count(), 2);
        fs::remove_dir_all(dir).unwrap();
    }
}

#[cfg(not(any(windows, target_os = "linux", target_os = "macos")))]
pub fn save(
    _owner: isize,
    _name: &str,
    _kind: &str,
    _pattern: &str,
    _text: &str,
) -> io::Result<Option<PathBuf>> {
    Err(io::Error::from(io::ErrorKind::Unsupported))
}
