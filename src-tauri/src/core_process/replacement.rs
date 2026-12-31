//! Replacement decisions belong to the supervisor status the caller observed.
//! The supervisor is the only writer of that status and the only owner of the data path.
use std::path::Path;

use serde_json::json;
use tokio::sync::{mpsc, oneshot};

use super::{
    CODE_START_FAILED, CODE_TIMEOUT, Core, CoreConfig, CoreError, CoreState, DATA_FILE, Prepared,
    REASON_DATA_DAMAGED, Shared, prepare,
};
use crate::core_profile::ProfileRequest;
use crate::core_rpc::{CODE_NOT_RUNNING, Link};

enum Action {
    Restart,
    #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
    Tunnel,
    ResetData,
    Profile(ProfileRequest),
}

pub(super) struct Request {
    // The supervisor owns this claim even if the caller goes away during a launch.
    reservation: super::changes::Reservation,
    generation: u64,
    revision: u64,
    action: Action,
    reply: oneshot::Sender<Result<(), CoreError>>,
}

fn stopped() -> CoreError {
    CoreError::local(CODE_NOT_RUNNING, "the core is stopped")
}

impl Core {
    #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
    pub async fn tunnel(&self, revision: u64) -> Result<(), CoreError> {
        self.replace(revision, Action::Tunnel).await
    }

    pub async fn restart(&self, revision: u64) -> Result<(), CoreError> {
        self.replace(revision, Action::Restart).await
    }

    pub async fn reset_data(&self, revision: u64) -> Result<(), CoreError> {
        self.replace(revision, Action::ResetData).await
    }

    pub async fn open_profile(
        &self,
        revision: u64,
        request: ProfileRequest,
    ) -> Result<(), CoreError> {
        self.replace(revision, Action::Profile(request)).await
    }

    async fn replace(&self, revision: u64, action: Action) -> Result<(), CoreError> {
        if *self.shared.stop.borrow() {
            return Err(stopped());
        }
        let status = self.status();
        if status.revision != revision || status.state == CoreState::Starting {
            return Err(changed());
        }
        let ready = status.state == CoreState::Ready;
        match &action {
            Action::ResetData if status.reason != Some(REASON_DATA_DAMAGED) => {
                return Err(CoreError::local(
                    CODE_START_FAILED,
                    "the data file is not damaged",
                ));
            }
            Action::Profile(request) if !request.allowed(ready, status.reason) => {
                return Err(CoreError::local(
                    CODE_START_FAILED,
                    "unexpected profile request",
                ));
            }
            #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
            Action::Tunnel if !ready || status.elevated => {
                return Err(CoreError::local(
                    CODE_NOT_RUNNING,
                    "open a portable profile first",
                ));
            }
            _ => {}
        }
        let (reply, answer) = oneshot::channel();
        let request = Request {
            reservation: self.changes.replace()?,
            generation: status.generation,
            revision,
            action,
            reply,
        };
        self.shared
            .requests
            .try_send(request)
            .map_err(|_| stopped())?;
        answer.await.unwrap_or_else(|_| Err(stopped()))
    }
}

fn changed() -> CoreError {
    CoreError::local(
        CODE_NOT_RUNNING,
        "the core changed before the request was handled",
    )
}

impl Request {
    fn reject(self, error: CoreError) {
        drop(self.reservation);
        let _ = self.reply.send(Err(error));
    }

    pub(super) async fn receive(
        shared: &Shared,
        requests: &mut mpsc::Receiver<Self>,
    ) -> Option<Self> {
        while let Some(request) = requests.recv().await {
            if request.reply.is_closed() {
                continue;
            }
            if *shared.stop.borrow() {
                request.reject(stopped());
                return None;
            }
            if request.revision == shared.status.lock().unwrap().revision {
                return Some(request);
            }
            request.reject(changed());
        }
        None
    }

    pub(super) async fn run(
        self,
        config: &CoreConfig,
        shared: &Shared,
        running: Option<(&Link, Option<u32>)>,
    ) -> Option<Prepared> {
        let change = match &self.action {
            Action::Profile(profile) => profile.change(),
            _ => None,
        };
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        let replacing_tunnel = matches!(self.action, Action::Tunnel)
            && running.is_some()
            && shared
                .installed_worker
                .load(std::sync::atomic::Ordering::Relaxed);
        #[cfg(not(all(windows, target_arch = "x86_64", feature = "windows-tun-service")))]
        let replacing_tunnel = false;
        let reservation = if replacing_tunnel {
            Some(json!({"tunnel":"prepare"}))
        } else {
            change.map(|stop| json!({"protection":"prepare", "stop":stop}))
        };
        let reserved = reservation.is_some();
        if let Some(reserve) = reservation
            && let Err(error) = shared
                .rpc
                .call(self.generation, "app.handOver", reserve)
                .await
        {
            if error.code == CODE_TIMEOUT {
                cancel_change(shared, self.generation, replacing_tunnel).await;
            }
            self.reject(error);
            return None;
        }

        let pid = running.and_then(|(_, pid)| pid);
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        let recover_worker = running.is_none()
            && shared
                .installed_worker
                .load(std::sync::atomic::Ordering::Relaxed)
            && matches!(self.action, Action::Restart | Action::Profile(_));
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        let installed = matches!(self.action, Action::Tunnel) || recover_worker;
        let launch = match self.action {
            #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
            Action::Tunnel if pid.is_none_or(|pid| pid == 0) => Err(CoreError::local(
                CODE_START_FAILED,
                "a running core is required",
            )),
            #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
            _ if installed => super::network::prepare(config, pid).await,
            _ => prepare(config, pid).await,
        };
        let mut next = match launch {
            Ok(next) => next,
            Err(error) => {
                if reserved {
                    cancel_change(shared, self.generation, replacing_tunnel).await;
                }
                self.reject(error);
                return None;
            }
        };
        if self.reply.is_closed() || *shared.stop.borrow() {
            next.process.kill().await;
            if reserved {
                cancel_change(shared, self.generation, replacing_tunnel).await;
            }
            self.reject(stopped());
            return None;
        }
        match self.action {
            Action::ResetData => {
                // Go waits for hello before opening the file. A launch failure leaves it in place.
                if let Err(error) = preserve_damaged_data(&config.data_dir) {
                    next.process.kill().await;
                    self.reject(error);
                    return None;
                }
            }
            Action::Profile(profile) => next.profile = Some(profile),
            _ => {
                if let Some((link, _)) = running {
                    #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
                    if shared
                        .installed_worker
                        .load(std::sync::atomic::Ordering::Relaxed)
                    {
                        let handover = if replacing_tunnel {
                            json!({"tunnel":"commit"})
                        } else {
                            json!({})
                        };
                        if let Err(error) = shared
                            .rpc
                            .call(self.generation, "app.handOver", handover)
                            .await
                        {
                            next.process.kill().await;
                            if replacing_tunnel || error.code == CODE_TIMEOUT {
                                cancel_change(shared, self.generation, replacing_tunnel).await;
                            }
                            self.reject(error);
                            return None;
                        }
                    } else {
                        let _ = shared.rpc.ask(link, "app.handOver").await;
                    }
                    #[cfg(not(all(
                        windows,
                        target_arch = "x86_64",
                        feature = "windows-tun-service"
                    )))]
                    let _ = shared.rpc.ask(link, "app.handOver").await;
                }
            }
        }
        #[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
        shared
            .installed_worker
            .store(installed, std::sync::atomic::Ordering::Relaxed);
        next.tunnel_restart = replacing_tunnel;
        if running.is_some() {
            shared.rpc.detach();
        }
        shared.set_status(CoreState::Starting, false, None);
        drop(self.reservation);
        let _ = self.reply.send(Ok(()));
        Some(next)
    }
}

async fn cancel_change(shared: &Shared, generation: u64, tunnel: bool) {
    let cancel = if tunnel {
        json!({"tunnel":"cancel"})
    } else {
        json!({"protection":"cancel"})
    };
    let _ = shared.rpc.call(generation, "app.handOver", cancel).await;
}

fn preserve_damaged_data(data_dir: &Path) -> Result<(), CoreError> {
    let file = data_dir.join(DATA_FILE);
    let stamp = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|since| since.as_secs())
        .unwrap_or_default();
    let aside = data_dir.join(format!("{DATA_FILE}.damaged-{stamp}"));
    move_damaged_data(&file, &aside).map_err(|err| {
        CoreError::local(
            CODE_START_FAILED,
            format!("cannot move {}: {err}", file.display()),
        )
    })
}

fn move_damaged_data(file: &Path, aside: &Path) -> std::io::Result<()> {
    // Two resets can share a timestamp. Reserve the name before rename can overwrite an older copy.
    std::fs::File::create_new(aside)?;
    if let Err(err) = std::fs::rename(file, aside) {
        let _ = std::fs::remove_file(aside);
        return Err(err);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::super::random_hex;
    use super::*;

    #[test]
    fn resetting_damaged_data_never_overwrites_a_previous_copy() {
        let dir = std::env::temp_dir().join(format!("poros-reset-{}", random_hex(4).unwrap()));
        std::fs::create_dir(&dir).unwrap();
        let file = dir.join(DATA_FILE);
        let aside = dir.join("poros.db.damaged-1");
        std::fs::write(&file, b"first").unwrap();
        move_damaged_data(&file, &aside).unwrap();
        std::fs::write(&file, b"second").unwrap();
        assert!(move_damaged_data(&file, &aside).is_err());
        assert_eq!(std::fs::read(&aside).unwrap(), b"first");
        assert_eq!(std::fs::read(&file).unwrap(), b"second");
        std::fs::remove_dir_all(dir).unwrap();
    }
}
