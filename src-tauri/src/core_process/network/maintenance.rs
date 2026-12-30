//! Preflight and launch the fixed network installer from the portable package.
use std::process::Stdio;
use std::time::Duration;

use serde_json::{Value, json};
use tokio::process::Command;

use super::{CREATE_NO_WINDOW, Setup, failure};
use crate::core_launch::{self, ElevationError};
use crate::core_process::{CODE_ELEVATION_CANCELLED, Core, CoreError, CoreState};
use crate::core_rpc::CODE_NOT_RUNNING;

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
enum Action {
    Install,
    Remove,
}

impl Action {
    fn parse(params: &Value) -> Result<Option<Self>, CoreError> {
        let action = match params.get("action").and_then(Value::as_str) {
            Some("install") => Self::Install,
            Some("remove") => Self::Remove,
            _ => return Ok(None),
        };
        if !matches!(params.as_object(), Some(object) if object.len() == 1) {
            return Err(CoreError::local(-32602, "unexpected network parameters"));
        }
        Ok(Some(action))
    }

    fn needed(self, info: &Value) -> Result<bool, CoreError> {
        if info["elevated"] != false {
            return Err(failure("start Poros without administrator rights"));
        }
        let status = info["networkHelper"].as_str();
        match (self, status) {
            (Self::Install, Some("ready")) | (Self::Remove, Some("missing")) => return Ok(false),
            (Self::Install, Some("missing" | "outdated" | "repair"))
            | (Self::Remove, Some("ready" | "outdated" | "repair")) => {}
            _ => return Err(failure("cannot change the installed network package")),
        }
        match info["windowsTunCore"].as_str() {
            Some("portable") => Ok(true),
            Some("installed") => Err(busy()),
            _ => Err(failure("unknown network worker")),
        }
    }

    fn confirmed(self, info: &Value) -> bool {
        info["networkHelper"]
            == match self {
                Self::Install => "ready",
                Self::Remove => "missing",
            }
    }
}

fn busy() -> CoreError {
    CoreError {
        data: Some(json!({"reason":"tun_taken"})),
        ..failure("the network component is in use")
    }
}

fn checked(code: Option<i64>) -> Result<(), CoreError> {
    match code {
        Some(0) => Ok(()),
        Some(2) => Err(busy()),
        Some(3) => Err(failure("a newer network component is installed")),
        _ => Err(failure(
            "network package verification or maintenance failed",
        )),
    }
}

impl Setup {
    async fn preflight(&self, action: Action) -> Result<(), CoreError> {
        let mut verifier = Command::new(&self.path);
        verifier
            .arg(match action {
                Action::Install => "check-install",
                Action::Remove => "check-remove",
            })
            .current_dir(self.path.parent().unwrap())
            .creation_flags(CREATE_NO_WINDOW)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .kill_on_drop(true);
        let status = tokio::time::timeout(Duration::from_secs(15), verifier.status())
            .await
            .ok()
            .and_then(Result::ok);
        checked(status.and_then(|s| s.code()).map(i64::from))
    }

    async fn apply(self, action: Action) -> Result<(), CoreError> {
        let mut process = tokio::task::spawn_blocking(move || {
            core_launch::spawn_network_setup(&self.path, action == Action::Install)
        })
        .await
        .map_err(|_| failure("could not launch network setup"))?
        .map_err(|error| match error {
            ElevationError::Cancelled => CoreError::local(
                CODE_ELEVATION_CANCELLED,
                "network maintenance was cancelled",
            ),
            ElevationError::Failed(_) => failure("Windows could not start network setup"),
        })?;
        checked(process.wait().await.code)
    }
}

pub(in crate::core_process) async fn call(
    core: &Core,
    generation: u64,
    params: Value,
) -> Result<Value, CoreError> {
    let rpc = &core.shared.rpc;
    let Some(action) = Action::parse(&params)? else {
        return rpc.call(generation, "network.helper", params).await;
    };
    let reservation = core.changes.install()?;
    let info = match action {
        Action::Install => {
            rpc.call(generation, "network.helper", json!({"action":"check"}))
                .await?
        }
        Action::Remove => rpc.call(generation, "app.info", Value::Null).await?,
    };
    if !action.needed(&info)? {
        return Ok(info);
    }
    let setup = Setup::verified(crate::core_program()).await?;
    setup.preflight(action).await?;
    let status = core.status();
    if status.generation != generation
        || status.state != CoreState::Ready
        || *core.shared.stop.borrow()
    {
        return Err(CoreError::local(
            CODE_NOT_RUNNING,
            "the core changed before network setup",
        ));
    }
    // A caller timeout must not interrupt a file swap or release the reservation early.
    let task = tokio::spawn(async move {
        let _reservation = reservation;
        setup.apply(action).await
    });
    tokio::time::timeout(Duration::from_secs(135), task)
        .await
        .map_err(|_| failure("network maintenance is still pending"))?
        .map_err(|_| failure("network maintenance interrupted"))??;
    let info = rpc.call(generation, "app.info", Value::Null).await?;
    if !action.confirmed(&info) {
        return Err(failure("network maintenance could not be confirmed"));
    }
    Ok(info)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_fixed_maintenance_action_can_request_elevation() {
        for (request, expected) in [("install", Action::Install), ("remove", Action::Remove)] {
            assert_eq!(
                Action::parse(&json!({"action":request})).unwrap(),
                Some(expected)
            );
            assert!(Action::parse(&json!({"action":request,"path":"other.exe"})).is_err());
        }
        for other in [
            "check",
            "worker",
            "check-remove",
            "install extra",
            "allowPFReset",
        ] {
            assert_eq!(Action::parse(&json!({"action":other})).unwrap(), None);
        }
    }

    #[test]
    fn only_a_supported_portable_change_prompts() {
        for (status, install, remove) in [
            ("ready", Some(false), Some(true)),
            ("missing", Some(true), Some(false)),
            ("outdated", Some(true), Some(true)),
            ("repair", Some(true), Some(true)),
            ("newer", None, None),
            ("unavailable", None, None),
            ("", None, None),
        ] {
            let mut info =
                json!({"networkHelper":status,"windowsTunCore":"portable","elevated":false});
            assert_eq!(Action::Install.needed(&info).ok(), install);
            assert_eq!(Action::Remove.needed(&info).ok(), remove);
            info["windowsTunCore"] = json!("installed");
            for action in [Action::Install, Action::Remove] {
                assert_ne!(action.needed(&info).ok(), Some(true));
            }
        }
        assert!(
            Action::Install
                .needed(
                    &json!({"windowsTunCore":"portable","networkHelper":"missing","elevated":true})
                )
                .is_err()
        );
        assert_eq!(
            checked(Some(2)).unwrap_err().data.unwrap()["reason"],
            "tun_taken"
        );
        for code in [None, Some(1), Some(3), Some(4)] {
            assert_eq!(
                checked(code).unwrap_err().data.unwrap()["reason"],
                "tun_unavailable"
            );
        }
    }
}
