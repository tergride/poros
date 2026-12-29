//! Reply and notification frames from the desktop core.

use serde_json::Value;

use super::CoreError;

pub(super) enum Message {
    Reply(u64, Result<Value, CoreError>),
    Event(String, Value),
}

impl Message {
    pub(super) fn parse(line: &[u8]) -> Option<Self> {
        if line.last() != Some(&b'\n') {
            return None;
        }
        let Value::Object(mut fields) = serde_json::from_slice(line).ok()? else {
            return None;
        };
        if fields.get("jsonrpc")?.as_str()? != "2.0" {
            return None;
        }
        // A missing result is not the same as a successful null result.
        match (
            fields.remove("id"),
            fields.remove("method"),
            fields.remove("result"),
            fields.remove("error"),
        ) {
            (Some(id), None, Some(result), None) => Some(Self::Reply(id.as_u64()?, Ok(result))),
            (Some(id), None, None, Some(Value::Object(mut error))) => {
                let code = error.get("code")?.as_i64()?;
                let Value::String(message) = error.remove("message")? else {
                    return None;
                };
                let data = error.remove("data");
                Some(Self::Reply(
                    id.as_u64()?,
                    Err(CoreError {
                        code,
                        message,
                        data,
                    }),
                ))
            }
            (None, Some(Value::String(method)), None, None) if !method.is_empty() => Some(
                Self::Event(method, fields.remove("params").unwrap_or(Value::Null)),
            ),
            _ => None,
        }
    }
}
