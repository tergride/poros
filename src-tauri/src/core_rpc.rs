//! JSON-RPC over the core's private stream. Each process has its own queue and waiters.
//! The supervisor decides when the link is ready for calls and when it must be detached.

use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use crate::core_profile::ProfileSession;
use serde::Serialize;
use serde_json::{Value, json};
use tauri::async_runtime::JoinHandle;
use tokio::io::{AsyncBufReadExt, AsyncRead, AsyncWrite, AsyncWriteExt, BufReader};
use tokio::sync::{mpsc, oneshot};

pub(crate) const CALL_TIMEOUT: Duration = Duration::from_secs(30);
const HEARTBEAT_TIMEOUT: Duration = Duration::from_secs(5);

/// The error object of a JSON-RPC response, or one made here when the core cannot answer.
#[derive(Serialize, Clone, Debug)]
pub struct CoreError {
    pub code: i64,
    pub message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<Value>,
}

/// Local errors below the JSON-RPC range. A timeout does not imply the request was never sent.
pub(crate) const CODE_NOT_RUNNING: i64 = -33000;
pub(crate) const CODE_TIMEOUT: i64 = -33001;

impl CoreError {
    pub fn local(code: i64, message: impl Into<String>) -> Self {
        Self {
            code,
            message: message.into(),
            data: None,
        }
    }
}

fn call_timeout(method: &str) -> Duration {
    // Allow time for the bounded operation in the core, including OS authorization.
    match method {
        "network.helper" => Duration::from_secs(135),
        "warp.register" => Duration::from_secs(75),
        "servers.resolve" => Duration::from_secs(210),
        _ => CALL_TIMEOUT,
    }
}

type Pending = Arc<Mutex<HashMap<u64, oneshot::Sender<Result<Value, CoreError>>>>>;
type Outgoing = mpsc::UnboundedSender<(u64, String)>;

struct PendingCall {
    pending: Pending,
    id: u64,
    reply: oneshot::Receiver<Result<Value, CoreError>>,
}

impl PendingCall {
    fn new(pending: &Pending, id: u64) -> Self {
        let (sender, reply) = oneshot::channel();
        pending.lock().unwrap().insert(id, sender);
        Self {
            pending: pending.clone(),
            id,
            reply,
        }
    }

    fn send(&self, tx: &Outgoing, method: &str, params: Value) -> Result<(), CoreError> {
        let message =
            json!({ "jsonrpc": "2.0", "id": self.id, "method": method, "params": params });
        tx.send((self.id, message.to_string()))
            .map_err(|_| CoreError::local(CODE_NOT_RUNNING, "the core is not running"))
    }

    async fn wait(mut self, method: &str, timeout: Duration) -> Result<Value, CoreError> {
        match tokio::time::timeout(timeout, &mut self.reply).await {
            Ok(Ok(reply)) => reply,
            Ok(Err(_)) => Err(CoreError::local(
                CODE_NOT_RUNNING,
                "the core stopped before answering",
            )),
            Err(_) => Err(CoreError::local(
                CODE_TIMEOUT,
                format!("{method}: no answer in {timeout:?}"),
            )),
        }
    }
}

// Dropping the calling future can cancel it before either a reply or the timeout.
impl Drop for PendingCall {
    fn drop(&mut self) {
        self.pending.lock().unwrap().remove(&self.id);
    }
}

#[derive(Clone)]
pub(crate) struct Link {
    generation: u64,
    tx: Outgoing,
    pending: Pending,
    #[cfg(test)]
    reader: Option<tokio::task::AbortHandle>,
}

impl Link {
    fn new(generation: u64) -> (Self, mpsc::UnboundedReceiver<(u64, String)>) {
        let (tx, rx) = mpsc::unbounded_channel();
        let pending = Pending::default();
        (
            Self {
                generation,
                tx,
                pending,
                #[cfg(test)]
                reader: None,
            },
            rx,
        )
    }

    pub(crate) fn open(
        generation: u64,
        stream: impl AsyncRead + AsyncWrite + Unpin + Send + 'static,
        event: impl Fn(&str, Value) + Send + 'static,
    ) -> (Self, JoinHandle<()>, JoinHandle<()>) {
        let (link, rx) = Self::new(generation);
        let (reader, writer) = tokio::io::split(stream);
        let write = tauri::async_runtime::spawn(write_lines(writer, rx, link.pending.clone()));
        let read = tauri::async_runtime::spawn(read_lines(reader, link.pending.clone(), event));
        #[cfg(test)]
        let link = Self {
            reader: Some(read.inner().abort_handle()),
            ..link
        };
        (link, read, write)
    }
}

pub(crate) struct Rpc {
    link: Mutex<Option<Link>>,
    next_id: AtomicU64,
}

impl Rpc {
    pub(crate) fn new() -> Self {
        Self {
            link: Mutex::new(None),
            next_id: AtomicU64::new(1),
        }
    }

    pub(crate) async fn handshake(
        &self,
        link: &Link,
        params: Value,
        session: &mut ProfileSession,
    ) -> Result<bool, String> {
        let hello = PendingCall::new(&link.pending, 0);
        hello
            .send(&link.tx, "hello", params)
            .map_err(|err| err.message)?;
        let reply = hello
            .wait("hello", CALL_TIMEOUT)
            .await
            .map_err(|err| format!("core handshake failed: {}", err.message))?;
        // A successful profile change must survive losing the next reply.
        session.accept(reply)?;
        self.confirmed_elevation(link)
            .await
            .ok_or_else(|| "the core did not confirm its access level".to_string())
    }

    // Only the running process knows whether it inherited elevated rights.
    pub(crate) async fn confirmed_elevation(&self, link: &Link) -> Option<bool> {
        self.ask(link, "app.info").await?.get("elevated")?.as_bool()
    }

    #[cfg(test)]
    pub(crate) fn interrupt_reader(&self) {
        let link = self.link.lock().unwrap();
        link.as_ref()
            .and_then(|link| link.reader.as_ref())
            .expect("no active reader")
            .abort();
    }

    pub(crate) fn publish(&self, link: &Link) {
        *self.link.lock().unwrap() = Some(link.clone());
    }

    pub(crate) fn detach(&self) {
        self.link.lock().unwrap().take();
    }

    pub(crate) fn disconnect(&self, link: &Link) {
        self.detach();
        for (_, waiter) in link.pending.lock().unwrap().drain() {
            let _ = waiter.send(Err(CoreError::local(CODE_NOT_RUNNING, "the core stopped")));
        }
    }

    pub(crate) async fn call(
        &self,
        generation: u64,
        method: &str,
        params: Value,
    ) -> Result<Value, CoreError> {
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let (tx, call) = {
            let link = self.link.lock().unwrap();
            let link = link
                .as_ref()
                .filter(|link| link.generation == generation)
                .ok_or_else(|| CoreError::local(CODE_NOT_RUNNING, "the core is not running"))?;
            // Register before shutdown can detach the link and drain its waiters.
            (link.tx.clone(), PendingCall::new(&link.pending, id))
        };
        call.send(&tx, method, params)?;
        call.wait(method, call_timeout(method)).await
    }

    /// A bounded request from the supervisor, including before the link is published.
    pub(crate) async fn ask(&self, link: &Link, method: &str) -> Option<Value> {
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let call = PendingCall::new(&link.pending, id);
        call.send(&link.tx, method, Value::Null).ok()?;
        call.wait(method, HEARTBEAT_TIMEOUT).await.ok()
    }
}

async fn write_lines(
    mut writer: impl AsyncWrite + Unpin,
    mut rx: mpsc::UnboundedReceiver<(u64, String)>,
    pending: Pending,
) {
    while let Some((id, mut line)) = rx.recv().await {
        // A stalled pipe can outlive a queued request. Never interrupt a line already in progress.
        if !pending.lock().unwrap().contains_key(&id) {
            continue;
        }
        line.push('\n');
        if writer.write_all(line.as_bytes()).await.is_err() {
            return;
        }
    }
}

async fn read_lines(reader: impl AsyncRead + Unpin, pending: Pending, event: impl Fn(&str, Value)) {
    let mut lines = BufReader::new(reader).lines();
    while let Ok(Some(line)) = lines.next_line().await {
        let Ok(mut message) = serde_json::from_str::<Value>(&line) else {
            continue;
        };
        if let Some(id) = message.get("id").and_then(Value::as_u64) {
            let Some(waiter) = pending.lock().unwrap().remove(&id) else {
                continue;
            };
            let reply = match message.get("error") {
                Some(error) => Err(CoreError {
                    code: error.get("code").and_then(Value::as_i64).unwrap_or(0),
                    message: error
                        .get("message")
                        .and_then(Value::as_str)
                        .unwrap_or_default()
                        .to_string(),
                    data: error.get("data").cloned(),
                }),
                None => Ok(message
                    .get_mut("result")
                    .map(Value::take)
                    .unwrap_or(Value::Null)),
            };
            let _ = waiter.send(reply);
        } else if let Some(method) = message.get("method").and_then(Value::as_str) {
            event(
                method,
                message.get("params").cloned().unwrap_or(Value::Null),
            );
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn slow_mutations_have_time_to_report_their_result() {
        assert!(call_timeout("network.helper") > Duration::from_secs(120));
        assert!(call_timeout("servers.resolve") > Duration::from_secs(180));
        assert!(call_timeout("warp.register") > Duration::from_secs(60));
        assert_eq!(call_timeout("app.info"), CALL_TIMEOUT);
    }

    #[tokio::test]
    async fn handshake_requires_confirmed_rights_before_publishing() {
        for info in [
            json!({"result": null}),
            json!({"result": {}}),
            json!({"result": {"elevated": "false"}}),
            json!({"error": {"code": -1, "message": "no info"}}),
            json!({"result": {"elevated": false}}),
            json!({"result": {"elevated": true}}),
        ] {
            let rpc = Rpc::new();
            let (link, mut writes) = Link::new(0);
            let mut session = ProfileSession::default();
            let key = "a".repeat(44);
            let expected = info["result"]["elevated"].as_bool();
            let peer = async {
                for (method, mut reply) in [
                    ("hello", json!({"result":{"session": key}})),
                    ("app.info", info),
                ] {
                    let (id, line) = writes.recv().await.unwrap();
                    assert_eq!(
                        serde_json::from_str::<Value>(&line).unwrap()["method"],
                        method
                    );
                    reply["id"] = json!(id);
                    reply["jsonrpc"] = json!("2.0");
                    let response = format!("{reply}\n");
                    read_lines(
                        response.as_bytes(),
                        link.pending.clone(),
                        |_, _| unreachable!(),
                    )
                    .await;
                }
            };
            let (outcome, ()) = tokio::time::timeout(Duration::from_secs(2), async {
                tokio::join!(rpc.handshake(&link, json!({}), &mut session), peer)
            })
            .await
            .expect("incomplete exchange");
            assert_eq!(outcome.ok(), expected);
            assert!(link.pending.lock().unwrap().is_empty());
            assert_eq!(session.hello("new", None)["profile"]["session"], key);
        }
    }

    #[tokio::test]
    async fn handshake_fails_immediately_if_the_writer_is_gone() {
        let rpc = Rpc::new();
        let (link, receiver) = Link::new(0);
        drop(receiver);
        let mut session = ProfileSession::default();
        let outcome = tokio::time::timeout(
            Duration::from_secs(1),
            rpc.handshake(&link, json!({}), &mut session),
        )
        .await
        .expect("waited for a reply on a closed channel");
        assert!(outcome.is_err());
        assert!(link.pending.lock().unwrap().is_empty());
    }

    #[tokio::test]
    async fn stale_commands_never_enter_a_replacement_queue() {
        let rpc = Rpc::new();
        let (old, _receiver) = Link::new(1);
        let (current, mut rx) = Link::new(2);
        rpc.publish(&old);
        rpc.disconnect(&old);
        rpc.publish(&current);
        for method in ["settings.set", "vpn.browserResult", "updates.cancelInstall"] {
            let error =
                tokio::time::timeout(Duration::from_secs(1), rpc.call(1, method, Value::Null))
                    .await
                    .expect("a stale command was sent")
                    .unwrap_err();
            assert_eq!(error.code, CODE_NOT_RUNNING);
        }
        assert!(current.pending.lock().unwrap().is_empty());
        assert!(matches!(
            rx.try_recv(),
            Err(mpsc::error::TryRecvError::Empty)
        ));
    }

    #[tokio::test]
    async fn a_cancelled_call_leaves_no_waiter_or_queued_write() {
        let rpc = Rpc::new();
        let (link, rx) = Link::new(0);
        rpc.publish(&link);
        tokio::select! {
            biased;
            _ = rpc.call(0, "settings.set", Value::Null) => panic!("unexpected reply"),
            () = std::future::ready(()) => {}
        }
        let pending = link.pending.clone();
        assert!(pending.lock().unwrap().is_empty());
        let mut next = PendingCall::new(&pending, 2);
        link.tx.send((2, "next".into())).unwrap();
        rpc.detach();
        drop(link);
        let mut sent = Vec::new();
        write_lines(&mut sent, rx, pending.clone()).await;
        assert_eq!(sent, b"next\n");

        let replies = b"{\"id\":1,\"result\":false}\n{\"id\":2,\"result\":true}\n";
        read_lines(replies.as_slice(), pending, |_, _| unreachable!()).await;
        assert_eq!(next.reply.try_recv().unwrap().unwrap(), Value::Bool(true));
    }

    #[tokio::test]
    async fn disconnect_fails_all_waiters() {
        let rpc = Rpc::new();
        let (link, mut rx) = Link::new(5);
        rpc.publish(&link);
        let disconnect = async {
            rx.recv().await.unwrap();
            rx.recv().await.unwrap();
            rpc.disconnect(&link);
        };
        let (one, two, ()) = tokio::time::timeout(Duration::from_secs(2), async {
            tokio::join!(
                rpc.call(5, "app.info", Value::Null),
                rpc.call(5, "settings.get", Value::Null),
                disconnect
            )
        })
        .await
        .expect("disconnect left a call waiting");
        for reply in [one, two] {
            assert_eq!(reply.unwrap_err().code, CODE_NOT_RUNNING);
        }
        assert!(link.pending.lock().unwrap().is_empty());
    }

    #[tokio::test]
    async fn a_late_reply_after_timeout_cannot_answer_the_next_call() {
        let (link, _rx) = Link::new(0);
        let first = PendingCall::new(&link.pending, 1);
        first.send(&link.tx, "app.info", Value::Null).unwrap();
        let error = first.wait("app.info", Duration::ZERO).await.unwrap_err();
        assert_eq!(error.code, CODE_TIMEOUT);
        assert!(link.pending.lock().unwrap().is_empty());

        let mut next = PendingCall::new(&link.pending, 2);
        let replies = b"{\"id\":1,\"error\":{\"code\":1}}\n{\"id\":2,\"result\":42}\n";
        read_lines(replies.as_slice(), link.pending, |_, _| unreachable!()).await;
        assert_eq!(next.reply.try_recv().unwrap().unwrap(), json!(42));
    }
}
