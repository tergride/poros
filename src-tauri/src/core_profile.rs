//! Only the supervisor holds the key for reopening a protected profile.
//! Window commands carry a user's choice or password, never a session key.
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

pub(crate) const CHOICE: &str = "profile_choice";
pub(crate) const LOCKED: &str = "profile_locked";
pub(crate) const PASSWORD: &str = "profile_password";
const CHANGED: &str = "profile_changed";
const UNAVAILABLE: &str = "profile_unavailable";
pub(crate) const WRITE: &str = "profile_write";

pub(crate) fn exit_reason(code: i64) -> Option<&'static str> {
    match code {
        6 => Some(CHOICE),
        7 => Some(LOCKED),
        8 => Some(PASSWORD),
        9 => Some(CHANGED),
        10 => Some(UNAVAILABLE),
        11 => Some(WRITE),
        _ => None,
    }
}

pub(crate) fn needs_input(reason: Option<&str>) -> bool {
    matches!(
        reason,
        Some(CHOICE | LOCKED | PASSWORD | CHANGED | UNAVAILABLE | WRITE)
    )
}

#[derive(Deserialize, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub(crate) enum Mode {
    Plain,
    Password,
}

#[derive(Deserialize, Serialize)]
#[serde(tag = "action", rename_all = "camelCase", deny_unknown_fields)]
pub(crate) enum ProfileRequest {
    Unlock {
        password: String,
    },
    Change {
        mode: Mode,
        #[serde(default)]
        password: String,
        #[serde(skip_serializing)]
        stop: bool,
    },
    Migrate {
        mode: Mode,
        #[serde(default)]
        password: String,
    },
}

impl ProfileRequest {
    pub(crate) fn change(&self) -> Option<bool> {
        match self {
            Self::Change { stop, .. } => Some(*stop),
            _ => None,
        }
    }

    pub(crate) fn allowed(&self, ready: bool, reason: Option<&str>) -> bool {
        if !cfg!(windows) {
            return false;
        }
        match self {
            Self::Unlock { password } => {
                matches!(reason, Some(LOCKED | PASSWORD)) && !password.is_empty()
            }
            Self::Change { mode, password, .. } => {
                ready && reason.is_none() && (*mode == Mode::Plain) == password.is_empty()
            }
            Self::Migrate { mode, password } => {
                reason == Some(CHOICE) && (*mode == Mode::Plain) == password.is_empty()
            }
        }
    }
}

fn wipe(text: &mut String) {
    let mut bytes = std::mem::take(text).into_bytes();
    bytes.fill(0);
    std::hint::black_box(&bytes);
}

impl Drop for ProfileRequest {
    fn drop(&mut self) {
        let (Self::Unlock { password }
        | Self::Migrate { password, .. }
        | Self::Change { password, .. }) = self;
        wipe(password);
    }
}

// The key is already encoded by Go. Keep it opaque and out of CoreStatus,
// logs, command-line arguments and the general-purpose window RPC.
#[derive(Default)]
pub(crate) struct ProfileSession(String);

impl ProfileSession {
    pub(crate) fn hello(&self, token: &str, request: Option<ProfileRequest>) -> Value {
        let mut hello = json!({ "token": token });
        if let Some(request) = request {
            hello["profile"] = json!(request);
            if request.change().is_some() && !self.0.is_empty() {
                hello["profile"]["session"] = json!(self.0);
            }
        } else if !self.0.is_empty() {
            hello["profile"] = json!({ "session": self.0 });
        }
        hello
    }

    pub(crate) fn accept(&mut self, mut reply: Value) -> Result<(), String> {
        let key = match reply.get_mut("session").map(Value::take) {
            None if reply.is_object() => String::new(),
            Some(Value::String(key)) if key.len() == 44 && key.is_ascii() => key,
            _ => return Err("invalid profile handshake".into()),
        };
        *self = Self(key);
        Ok(())
    }
}

impl Drop for ProfileSession {
    fn drop(&mut self) {
        wipe(&mut self.0);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_private_restart_reuses_the_session() {
        let mut session = ProfileSession::default();
        assert_eq!(session.hello("token", None), json!({"token":"token"}));
        let key = "a".repeat(44);
        session.accept(json!({"session": key})).unwrap();
        assert_eq!(
            session.hello("token", None)["profile"],
            json!({"session":key})
        );
        let unlock = ProfileRequest::Unlock {
            password: "example".into(),
        };
        let request = session.hello("token", Some(unlock));
        assert_eq!(
            request["profile"],
            json!({"action":"unlock","password":"example"})
        );
        session.accept(json!({})).unwrap();
        assert!(session.hello("token", None).get("profile").is_none());
    }

    #[test]
    fn the_window_cannot_supply_a_session_or_change_the_mode_on_unlock() {
        for request in [
            json!({"action":"unlock","password":"example","session":"not-allowed"}),
            json!({"action":"unlock","password":"example","mode":"plain"}),
            json!({"action":"migrate","mode":"auto"}),
        ] {
            assert!(serde_json::from_value::<ProfileRequest>(request).is_err());
        }
    }
}
