use std::fs;
use std::path::{Path, PathBuf};

use tauri::AppHandle;

#[derive(Clone, serde::Serialize)]
pub struct Conflict {
    current: PathBuf,
    previous: PathBuf,
}

/// Windows builds are portable: the data lives in `config` next to the program.
#[cfg(windows)]
pub fn portable() -> Option<PathBuf> {
    let exe = std::env::current_exe().ok()?;
    Some(exe.parent()?.join("config"))
}

#[cfg(not(windows))]
pub fn portable() -> Option<PathBuf> {
    None
}

#[cfg(windows)]
pub fn resolve(_app: &AppHandle) -> Result<(PathBuf, Option<Conflict>), PathBuf> {
    let dir = portable().unwrap_or_else(|| PathBuf::from("config"));
    ensure_writable(&dir).map_err(|_| dir.clone())?;
    Ok((dir, None))
}

#[cfg(not(windows))]
pub fn resolve(app: &AppHandle) -> Result<(PathBuf, Option<Conflict>), PathBuf> {
    use tauri::Manager;
    let dir = app.path().app_data_dir().map_err(|_| PathBuf::from("."))?;
    #[cfg(any(target_os = "linux", target_os = "macos"))]
    let conflict = migrate(&dir).map_err(|_| dir.clone())?;
    #[cfg(not(any(target_os = "linux", target_os = "macos")))]
    let conflict = None;
    ensure_writable(&dir).map_err(|_| dir.clone())?;
    Ok((dir, conflict))
}

#[cfg(any(target_os = "linux", target_os = "macos"))]
fn migrate(current: &Path) -> std::io::Result<Option<Conflict>> {
    use std::io;
    use std::os::unix::fs::DirBuilderExt;

    const IMPORTED: &str = ".imported-project-poros";

    fn populated(dir: &Path) -> io::Result<bool> {
        match fs::symlink_metadata(dir) {
            Ok(meta) if meta.is_dir() => Ok(fs::read_dir(dir)?.next().transpose()?.is_some()),
            Ok(_) => Err(io::Error::other("expected a profile directory")),
            Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(false),
            Err(error) => Err(error),
        }
    }

    fn copy_contents(source: &Path, destination: &Path) -> io::Result<()> {
        for entry in fs::read_dir(source)? {
            let entry = entry?;
            let target = destination.join(entry.file_name());
            let kind = entry.file_type()?;
            if kind.is_dir() {
                fs::DirBuilder::new().mode(0o700).create(&target)?;
                copy_contents(&entry.path(), &target)?;
            } else if kind.is_file() {
                fs::copy(entry.path(), target)?;
            } else {
                return Err(io::Error::other("cannot import links or special files"));
            }
        }
        Ok(())
    }

    let previous = current.with_file_name("dev.tergride.project-poros");
    if current.join(IMPORTED).try_exists()? || !populated(&previous)? {
        return Ok(None);
    }
    if populated(current)? {
        return Ok(Some(Conflict {
            current: current.to_owned(),
            previous,
        }));
    }

    // Publish only a complete copy. The previous application keeps its original profile.
    let suffix =
        getrandom::u64().map_err(|_| io::Error::other("cannot name the import directory"))?;
    let staging = current.with_file_name(format!(".poros-import-{suffix:016x}"));
    fs::DirBuilder::new().mode(0o700).create(&staging)?;
    let result = (|| {
        copy_contents(&previous, &staging)?;
        fs::File::create_new(staging.join(IMPORTED))?;
        fs::rename(&staging, current)
    })();
    if result.is_err() {
        let _ = fs::remove_dir_all(&staging);
    }
    result.map(|()| None)
}

fn ensure_writable(dir: &Path) -> std::io::Result<()> {
    fs::create_dir_all(dir)?;
    // Two launches can reach this check before either has acquired the instance lock.
    let probe = dir.join(format!(".write-test-{}", std::process::id()));
    fs::File::create_new(&probe)?;
    fs::remove_file(&probe)
}

#[cfg(all(test, any(target_os = "linux", target_os = "macos")))]
mod tests {
    use super::*;

    #[test]
    fn imports_once_without_changing_the_previous_profile() {
        for empty_destination in [false, true] {
            let root =
                std::env::temp_dir().join(format!("poros-copy-{}", getrandom::u64().unwrap()));
            let previous = root.join("dev.tergride.project-poros");
            let current = root.join("dev.tergride.poros");
            fs::create_dir_all(previous.join("keys")).unwrap();
            fs::write(previous.join("keys/test"), b"key").unwrap();
            if empty_destination {
                fs::create_dir(&current).unwrap();
            }
            assert!(migrate(&current).unwrap().is_none());
            assert_eq!(fs::read(current.join("keys/test")).unwrap(), b"key");
            fs::write(current.join("keys/test"), b"updated").unwrap();
            assert!(migrate(&current).unwrap().is_none());
            assert_eq!(fs::read(current.join("keys/test")).unwrap(), b"updated");
            assert_eq!(fs::read(previous.join("keys/test")).unwrap(), b"key");
            fs::remove_dir_all(root).unwrap();
        }
    }

    #[test]
    fn keeps_both_profiles_on_conflict() {
        let root = std::env::temp_dir().join(format!("poros-keep-{}", getrandom::u64().unwrap()));
        let previous = root.join("dev.tergride.project-poros");
        let current = root.join("dev.tergride.poros");
        assert!(migrate(&current).unwrap().is_none());
        fs::create_dir_all(&current).unwrap();
        fs::create_dir(&previous).unwrap();
        fs::write(current.join("settings"), b"new").unwrap();
        fs::write(previous.join("settings"), b"old").unwrap();
        let conflict = migrate(&current).unwrap().unwrap();
        assert_eq!(conflict.previous, previous);
        assert_eq!(conflict.current, current);
        assert_eq!(fs::read(current.join("settings")).unwrap(), b"new");
        assert_eq!(fs::read(previous.join("settings")).unwrap(), b"old");
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn refuses_links_without_installing_a_partial_copy() {
        let root = std::env::temp_dir().join(format!("poros-link-{}", getrandom::u64().unwrap()));
        let previous = root.join("dev.tergride.project-poros");
        let current = root.join("dev.tergride.poros");
        fs::create_dir_all(&previous).unwrap();
        std::os::unix::fs::symlink(&root, previous.join("link")).unwrap();
        assert!(migrate(&current).is_err());
        assert!(!current.exists());
        assert_eq!(fs::read_dir(&root).unwrap().count(), 1);
        fs::remove_dir_all(root).unwrap();
    }
}
