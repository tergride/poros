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

mod incoming;
use incoming::Message;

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

type Pending = Arc<Mutex<Waiters>>;
type Outgoing = mpsc::UnboundedSender<(u64, String)>;

#[derive(Default)]
struct Waiters {
    calls: HashMap<u64, oneshot::Sender<Result<Value, CoreError>>>,
    closed: Option<&'static str>,
}

impl Waiters {
    fn close(&mut self, reason: &'static str) {
        self.closed = Some(reason);
        for (_, waiter) in self.calls.drain() {
            let _ = waiter.send(Err(CoreError::local(CODE_NOT_RUNNING, reason)));
        }
    }
}

struct PendingCall {
    pending: Pending,
    id: u64,
    reply: oneshot::Receiver<Result<Value, CoreError>>,
}

impl PendingCall {
    fn new(pending: &Pending, id: u64) -> Result<Self, CoreError> {
        let mut waiters = pending.lock().unwrap();
        if let Some(reason) = waiters.closed {
            return Err(CoreError::local(CODE_NOT_RUNNING, reason));
        }
        let (sender, reply) = oneshot::channel();
        waiters.calls.insert(id, sender);
        Ok(Self {
            pending: pending.clone(),
            id,
            reply,
        })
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
        self.pending.lock().unwrap().calls.remove(&self.id);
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
        let hello = PendingCall::new(&link.pending, 0).map_err(|err| err.message)?;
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
        link.pending.lock().unwrap().close("the core stopped");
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
            (link.tx.clone(), PendingCall::new(&link.pending, id)?)
        };
        call.send(&tx, method, params)?;
        call.wait(method, call_timeout(method)).await
    }

    /// A bounded request from the supervisor, including before the link is published.
    pub(crate) async fn ask(&self, link: &Link, method: &str) -> Option<Value> {
        let id = self.next_id.fetch_add(1, Ordering::Relaxed);
        let call = PendingCall::new(&link.pending, id).ok()?;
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
        if !pending.lock().unwrap().calls.contains_key(&id) {
            continue;
        }
        line.push('\n');
        if writer.write_all(line.as_bytes()).await.is_err() {
            return;
        }
    }
}

async fn read_lines(reader: impl AsyncRead + Unpin, pending: Pending, event: impl Fn(&str, Value)) {
    let mut reader = BufReader::new(reader);
    loop {
        let mut line = Vec::new();
        match reader.read_until(b'\n', &mut line).await {
            // The supervisor needs the process exit code if the core could not open the profile.
            Ok(0) | Err(_) => return,
            Ok(_) => {}
        }
        let Some(message) = Message::parse(&line) else {
            pending.lock().unwrap().close("invalid core message");
            return;
        };
        match message {
            Message::Reply(id, reply) => {
                let waiter = pending.lock().unwrap().calls.remove(&id);
                if let Some(waiter) = waiter {
                    let _ = waiter.send(reply);
                }
            }
            Message::Event(method, params) => event(&method, params),
        }
    }
}

#[cfg(test)]
mod tests;
