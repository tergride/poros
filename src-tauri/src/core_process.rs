//! The Go core as a separate process. The shell creates a private channel for the child, using a named pipe on
//! Windows and an inherited socket pair on Unix. Both sides speak JSON-RPC 2.0, one message per line, and the core
//! answers nothing before a hello with the launch token. The interface never touches the channel: it
//! calls `core_call`.
//!
//! TUN needs administrator rights, which only the core gets: `elevate` starts a core through UAC next to the
//! running one, which keeps working if the user says no. The new core waits for the old one to exit, so the data
//! folder, the port and the TUN are free when it takes them.
//!
//! A process becomes ready after the profile handshake and confirmation of its access level.
//! Repeated failed health checks trigger a bounded restart sequence.

use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use serde::Serialize;
use serde_json::Value;
use tokio::sync::{mpsc, watch};

use crate::core_launch::{self, Arguments, ElevationError, Process};
use crate::core_profile::{self, ProfileRequest, ProfileSession};
pub(crate) use crate::core_rpc::CODE_TIMEOUT;
pub use crate::core_rpc::CoreError;
use crate::core_rpc::{Link, Rpc};

mod changes;
mod diagnostics;
mod replacement;
pub(crate) use changes::CoreChanges;
use diagnostics::Tail;
use replacement::Request;

const CONNECT_TIMEOUT: Duration = Duration::from_secs(10);
/// A core that replaces another first waits up to 20 seconds for it to exit.
const HANDOVER_TIMEOUT: Duration = Duration::from_secs(45);
/// A core that ran this long before failing gets its restarts counted from zero again.
const STABLE_RUN: Duration = Duration::from_secs(30);
const MAX_RESTARTS: u32 = 5;
/// How long a core whose channel was closed gets to exit on its own: it closes its connection, TUN included, in
/// up to 15 seconds.
const EXIT_GRACE: Duration = Duration::from_secs(20);
const HEARTBEAT_EVERY: Duration = Duration::from_secs(5);
/// A core that misses this many checks in a row hangs: it is killed and started again.
const HEARTBEAT_MISSES: u32 = 3;
/// The exit code of a core that cannot read its data file (core/main.go): starting it again changes nothing.
const EXIT_DATA_DAMAGED: i64 = 4;
const EXIT_KEY_UNAVAILABLE: i64 = 5;
const DATA_FILE: &str = "poros.db";

/// Why the core is not working, beyond its state: its data file is damaged, or it stopped answering.
pub const REASON_DATA_DAMAGED: &str = "data_damaged";
pub const REASON_KEY_UNAVAILABLE: &str = "key_unavailable";
pub const REASON_NOT_ANSWERING: &str = "not_answering";

#[derive(Serialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase")]
pub enum CoreState {
    #[default]
    Starting,
    Ready,
    Down,
}

#[derive(Serialize, Clone, Debug, Default)]
pub struct CoreStatus {
    /// Identifies a core process within this shell, including its startup.
    pub generation: u64,
    /// Orders status events and responses to core_status within this shell.
    pub revision: u64,
    pub state: CoreState,
    /// The core runs with administrator rights.
    pub elevated: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reason: Option<&'static str>,
}

impl CoreStatus {
    pub fn needs_input(&self) -> bool {
        matches!(
            self.reason,
            Some(REASON_DATA_DAMAGED | REASON_KEY_UNAVAILABLE)
        ) || core_profile::needs_input(self.reason)
    }
}

/// The user declined the UAC prompt; the running core stays.
#[cfg(windows)]
pub const CODE_ELEVATION_CANCELLED: i64 = -33002;
/// The core could not be started, with or without rights.
pub const CODE_START_FAILED: i64 = -33003;
/// The updater could not be started; Poros runs on.
pub const CODE_UPDATE_FAILED: i64 = -33004;

/// Where the core's events and state changes go: the window in the app, a channel in tests.
pub trait Sink: Send + Sync + 'static {
    fn event(&self, generation: u64, method: &str, params: Value);
    fn status(&self, status: &CoreStatus);
}

pub struct CoreConfig {
    pub program: PathBuf,
    pub data_dir: PathBuf,
}

struct Shared {
    rpc: Rpc,
    status: Mutex<CoreStatus>,
    // Order events with handovers without holding the status lock while notifying the shell.
    delivery: Mutex<()>,
    sink: Box<dyn Sink>,
    stop: watch::Sender<bool>,
    requests: mpsc::Sender<Request>,
    supervisor: Mutex<Option<tauri::async_runtime::JoinHandle<()>>>,
}

impl Shared {
    fn set_status(&self, state: CoreState, elevated: bool, error: Option<String>) {
        self.report(state, elevated, error, None);
    }

    fn report(
        &self,
        state: CoreState,
        elevated: bool,
        error: Option<String>,
        reason: Option<&'static str>,
    ) {
        let _delivery = self.delivery.lock().unwrap();
        let status = {
            let mut current = self.status.lock().unwrap();
            let starting = state == CoreState::Starting && current.state != CoreState::Starting;
            let status = CoreStatus {
                generation: current.generation + u64::from(starting),
                revision: current.revision + 1,
                state,
                elevated,
                error,
                reason,
            };
            if current.state != status.state
                || current.error != status.error
                || current.reason != status.reason
            {
                crate::applog::write(&describe(&status));
            }
            *current = status.clone();
            status
        };
        self.sink.status(&status);
    }

    fn event(&self, generation: u64, method: &str, params: Value) {
        let _delivery = self.delivery.lock().unwrap();
        let active = {
            let status = self.status.lock().unwrap();
            status.state == CoreState::Ready && status.generation == generation
        };
        if active {
            self.sink.event(generation, method, params);
        }
    }
}

/// A line of the log for a change of the core's state.
fn describe(status: &CoreStatus) -> String {
    let state = match status.state {
        CoreState::Starting => "starting",
        CoreState::Ready => "ready",
        CoreState::Down => "stopped",
    };
    let mut line = format!("shell: the core is {state}");
    if status.elevated {
        line.push_str(", with administrator rights");
    }
    if let Some(reason) = status.reason {
        line.push_str(&format!(" ({reason})"));
    }
    if let Some(error) = &status.error {
        line.push_str(&format!(": {error}"));
    }
    line
}

#[derive(Clone)]
pub struct Core {
    shared: Arc<Shared>,
    pub(crate) changes: CoreChanges,
}

impl Core {
    /// Starts the core and keeps it running: a core that exits is started again, a few times in a row at most.
    pub fn start(config: CoreConfig, sink: impl Sink) -> Self {
        let (core, received) = Self::channel(sink);
        let task = tauri::async_runtime::spawn(supervise(config, core.shared.clone(), received));
        *core.shared.supervisor.lock().unwrap() = Some(task);
        core
    }

    fn channel(sink: impl Sink) -> (Self, mpsc::Receiver<Request>) {
        let (requests, received) = mpsc::channel(1);
        let shared = Arc::new(Shared {
            rpc: Rpc::new(),
            status: Mutex::new(CoreStatus::default()),
            delivery: Mutex::new(()),
            sink: Box::new(sink),
            stop: watch::channel(false).0,
            requests,
            supervisor: Mutex::new(None),
        });
        (
            Self {
                shared,
                changes: CoreChanges::default(),
            },
            received,
        )
    }

    pub fn status(&self) -> CoreStatus {
        self.shared.status.lock().unwrap().clone()
    }

    /// Stops the core for good and waits until its process is gone.
    pub async fn shutdown(&self) {
        self.shared.stop.send_replace(true);
        let task = self.shared.supervisor.lock().unwrap().take();
        if let Some(task) = task {
            let _ = task.await;
        }
    }

    pub async fn call(
        &self,
        generation: u64,
        method: &str,
        params: Value,
    ) -> Result<Value, CoreError> {
        if method == "connection.start" {
            self.changes.check_start()?;
        }
        self.shared.rpc.call(generation, method, params).await
    }
}

/// A started core with its channel, before it connects.
struct Prepared {
    listener: channel::Listener,
    token: String,
    process: Process,
    stderr: Tail,
    /// It replaces a running core and connects only once that one has exited.
    handover: bool,
    profile: Option<ProfileRequest>,
}

/// How a core's run ended: why, what kind of end it was, and the core that takes over, if one was asked for.
struct Outcome {
    reason: String,
    kind: Option<&'static str>,
    next: Option<Prepared>,
}

impl From<String> for Outcome {
    fn from(reason: String) -> Self {
        Self {
            reason,
            kind: None,
            next: None,
        }
    }
}

/// The end of a core whose process exited, with its last words; exit code 4 is a damaged data file.
fn exited(exit: core_launch::Exit, stderr: &Tail, data_dir: &Path) -> Outcome {
    let kind = match exit.code {
        Some(EXIT_DATA_DAMAGED) => Some(REASON_DATA_DAMAGED),
        Some(EXIT_KEY_UNAVAILABLE) => Some(REASON_KEY_UNAVAILABLE),
        Some(code) => core_profile::exit_reason(code),
        _ => None,
    };
    Outcome {
        reason: if core_profile::needs_input(kind) {
            String::new()
        } else {
            stderr.describe(exit.text, data_dir)
        },
        kind,
        next: None,
    }
}

async fn supervise(config: CoreConfig, shared: Arc<Shared>, mut requests: mpsc::Receiver<Request>) {
    let mut stop = shared.stop.subscribe();
    let mut restarts = 0;
    let mut next: Option<Prepared> = None;
    let mut session = ProfileSession::default();
    loop {
        if *stop.borrow() && next.is_none() {
            shared.set_status(CoreState::Down, false, None);
            return;
        }
        let prepared = match next.take() {
            Some(prepared) => prepared,
            None => match prepare(&config, false, None).await {
                Ok(prepared) => {
                    shared.set_status(CoreState::Starting, prepared.process.via_uac(), None);
                    prepared
                }
                Err(err) => {
                    shared.set_status(CoreState::Down, false, Some(err.message));
                    match wait_for_request(&config, &shared, &mut stop, &mut requests).await {
                        Some(prepared) => prepared,
                        None => return,
                    }
                }
            },
        };
        let via_uac = prepared.process.via_uac();
        let (outcome, ready_for) = run_once(
            &config,
            &shared,
            &mut stop,
            &mut requests,
            prepared,
            &mut session,
        )
        .await;
        if *stop.borrow() {
            shared.set_status(CoreState::Down, false, None);
            return;
        }
        if let Some(prepared) = outcome.next {
            next = Some(prepared);
            restarts = 0;
            continue;
        }
        if core_profile::needs_input(outcome.kind)
            || matches!(
                outcome.kind,
                Some(REASON_DATA_DAMAGED | REASON_KEY_UNAVAILABLE)
            )
        {
            if outcome.kind != Some(core_profile::WRITE) {
                session = ProfileSession::default();
            }
            shared.report(
                CoreState::Down,
                false,
                (!outcome.reason.is_empty()).then_some(outcome.reason),
                outcome.kind,
            );
            match wait_for_request(&config, &shared, &mut stop, &mut requests).await {
                Some(prepared) => {
                    restarts = 0;
                    next = Some(prepared);
                }
                None => return,
            }
            continue;
        }
        // An elevated core comes back without rights: asking for them again after every failure would put a UAC
        // prompt in front of the user each time. The interface offers to turn TUN back on.
        let reason = if via_uac {
            format!(
                "the core with administrator rights stopped, so TUN is off: {}",
                outcome.reason
            )
        } else {
            outcome.reason
        };
        shared.report(CoreState::Down, false, Some(reason), outcome.kind);
        let Some(delay) = restart_delay(&mut restarts, ready_for) else {
            match wait_for_request(&config, &shared, &mut stop, &mut requests).await {
                Some(prepared) => {
                    restarts = 0;
                    next = Some(prepared);
                }
                None => return,
            }
            continue;
        };
        tokio::select! {
            _ = tokio::time::sleep(delay) => {}
            _ = stopped(&mut stop) => return,
            Some(request) = Request::receive(&shared, &mut requests) => {
                next = request.run(&config, &shared, None).await;
            }
        }
    }
}

fn restart_delay(restarts: &mut u32, ready_for: Duration) -> Option<Duration> {
    // The handshake timeout alone can be as long as STABLE_RUN.
    if ready_for >= STABLE_RUN {
        *restarts = 0;
    }
    *restarts += 1;
    (*restarts <= MAX_RESTARTS).then(|| Duration::from_secs(1 << (*restarts).min(4)))
}

/// Waits, with no core running, for a request to start one, or for the shutdown.
async fn wait_for_request(
    config: &CoreConfig,
    shared: &Shared,
    stop: &mut watch::Receiver<bool>,
    requests: &mut mpsc::Receiver<Request>,
) -> Option<Prepared> {
    loop {
        tokio::select! {
            _ = stopped(stop) => {
                shared.set_status(CoreState::Down, false, None);
                return None;
            }
            request = Request::receive(shared, requests) => {
                if let Some(prepared) = request?.run(config, shared, None).await {
                    return Some(prepared);
                }
            }
        }
    }
}

/// Waits for `shutdown`. The guard `wait_for` returns is not `Send`, so it must not live past this function.
async fn stopped(stop: &mut watch::Receiver<bool>) {
    let _ = stop.wait_for(|stopped| *stopped).await;
}

/// Creates a channel and starts a core for it; `replaces` is the core that must exit first.
async fn prepare(
    config: &CoreConfig,
    elevated: bool,
    replaces: Option<u32>,
) -> Result<Prepared, CoreError> {
    let (name, token) = match (channel_name(), random_hex(16)) {
        (Ok(name), Ok(token)) => (name, token),
        (Err(err), _) | (_, Err(err)) => {
            return Err(CoreError::local(
                CODE_START_FAILED,
                format!("no random source: {err}"),
            ));
        }
    };
    let (listener, stdin) = channel::Listener::bind(&name, &token).map_err(|err| {
        CoreError::local(
            CODE_START_FAILED,
            format!("cannot create the core channel: {err}"),
        )
    })?;
    let mut process = if elevated {
        let program = config.program.clone();
        let data_dir = config.data_dir.clone();
        #[cfg(windows)]
        let token = token.clone();
        // The call waits for the user's answer in the UAC prompt.
        let started = tokio::task::spawn_blocking(move || {
            let args = Arguments {
                channel: &name,
                #[cfg(windows)]
                token: &token,
                data_dir: &data_dir,
                wait_pid: replaces,
            };
            core_launch::spawn_elevated(&program, &args)
        })
        .await
        .map_err(|err| CoreError::local(CODE_START_FAILED, err.to_string()))?;
        started.map_err(|err| match err {
            #[cfg(windows)]
            ElevationError::Cancelled => CoreError::local(
                CODE_ELEVATION_CANCELLED,
                "administrator rights were not given",
            ),
            ElevationError::Failed(message) => CoreError::local(CODE_START_FAILED, message),
        })?
    } else {
        let args = Arguments {
            channel: &name,
            #[cfg(windows)]
            token: &token,
            data_dir: &config.data_dir,
            wait_pid: replaces,
        };
        core_launch::spawn(&config.program, &args, stdin).map_err(|err| {
            CoreError::local(
                CODE_START_FAILED,
                format!("cannot start {}: {err}", config.program.display()),
            )
        })?
    };
    let stderr = Tail::collect(&mut process);
    Ok(Prepared {
        listener,
        token,
        process,
        stderr,
        handover: replaces.is_some(),
        profile: None,
    })
}

/// Returns why the core ended and how long it was ready, excluding startup and shutdown.
async fn run_once(
    config: &CoreConfig,
    shared: &Arc<Shared>,
    stop: &mut watch::Receiver<bool>,
    requests: &mut mpsc::Receiver<Request>,
    prepared: Prepared,
    session: &mut ProfileSession,
) -> (Outcome, Duration) {
    let Prepared {
        listener,
        token,
        mut process,
        stderr,
        handover,
        profile,
    } = prepared;
    let connect_timeout = if handover {
        HANDOVER_TIMEOUT
    } else {
        CONNECT_TIMEOUT
    };

    let accepted: Result<_, Outcome> = tokio::select! {
        accepted = tokio::time::timeout(connect_timeout, listener.accept()) => match accepted {
            Ok(Ok(stream)) => Ok(stream),
            Ok(Err(err)) => Err(format!("core channel: {err}").into()),
            Err(_) => {
                process.kill().await;
                Err(format!("the core did not connect in {connect_timeout:?}").into())
            }
        },
        exit = process.wait() => Err(exited(exit, &stderr, &config.data_dir)),
        _ = stopped(stop) => {
            process.kill().await;
            Err("stopped".to_string().into())
        }
    };
    let stream = match accepted {
        Ok(stream) => stream,
        Err(outcome) => return (outcome, Duration::ZERO),
    };
    #[cfg(windows)]
    if core_launch::client_pid(&stream) != process.pid() {
        process.kill().await;
        return (
            "an unexpected process connected to the core channel"
                .to_string()
                .into(),
            Duration::ZERO,
        );
    }

    let events = shared.clone();
    let generation = shared.status.lock().unwrap().generation;
    let (link, mut reader_task, mut writer_task) =
        Link::open(generation, stream, move |method, params| {
            events.event(generation, method, params)
        });

    // A core that cannot read its data exits before it answers the handshake.
    let params = session.hello(&token, profile);
    let handshake: Result<bool, Outcome> = tokio::select! {
        reply = shared.rpc.handshake(&link, params, session) => reply.map_err(Outcome::from),
        exit = process.wait() => Err(exited(exit, &stderr, &config.data_dir)),
        _ = stopped(stop) => Err("stopped".to_string().into()),
    };
    // Unanswered checks in a row; the core is killed at once on the way out when it does not answer.
    let mut misses = 0;
    let outcome = match handshake {
        Err(outcome) => (outcome, Duration::ZERO),
        Ok(elevated) => {
            shared.rpc.publish(&link);
            shared.set_status(CoreState::Ready, elevated, None);
            let ready = Instant::now();
            let mut heartbeat = tokio::time::interval(HEARTBEAT_EVERY);
            heartbeat.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
            heartbeat.reset();
            let outcome = loop {
                tokio::select! {
                    exit = process.wait() => break exited(exit, &stderr, &config.data_dir),
                    _ = &mut reader_task => break "the core closed its channel".to_string().into(),
                    _ = &mut writer_task => break "cannot write to the core channel".to_string().into(),
                    _ = stopped(stop) => break "stopped".to_string().into(),
                    Some(request) = Request::receive(shared, requests) => {
                        if let Some(next) = request.run(config, shared, Some((&link, process.pid()))).await {
                            break Outcome { reason: "replaced".to_string(), kind: None, next: Some(next) };
                        }
                    }
                    _ = heartbeat.tick() => {
                        let answered = tokio::select! {
                            answer = shared.rpc.confirmed_elevation(&link) => answer == Some(elevated),
                            _ = stopped(stop) => break "stopped".to_string().into(),
                        };
                        if answered {
                            if misses > 0 {
                                shared.set_status(CoreState::Ready, elevated, None);
                            }
                            misses = 0;
                            continue;
                        }
                        misses += 1;
                        if misses == 1 {
                            shared.report(CoreState::Ready, elevated, None, Some(REASON_NOT_ANSWERING));
                        }
                        if misses >= HEARTBEAT_MISSES {
                            break Outcome {
                                reason: format!("the core did not answer for {:?}", HEARTBEAT_EVERY * HEARTBEAT_MISSES),
                                kind: Some(REASON_NOT_ANSWERING),
                                next: None,
                            };
                        }
                    }
                }
            };
            (outcome, ready.elapsed())
        }
    };

    shared.rpc.disconnect(&link);
    // Closing both halves closes the channel, and a core that sees it closed stops its connection, saves its data
    // and exits. Killing it with a TUN up would leave the adapter and its routes behind for a while.
    writer_task.abort();
    reader_task.abort();
    // One slow heartbeat must not cut short a normal shutdown or handover.
    if misses >= HEARTBEAT_MISSES
        || tokio::time::timeout(EXIT_GRACE, process.wait())
            .await
            .is_err()
    {
        process.kill().await;
    }
    outcome
}

fn random_hex(bytes: usize) -> Result<String, getrandom::Error> {
    let mut buf = vec![0u8; bytes];
    getrandom::fill(&mut buf)?;
    Ok(buf.iter().map(|b| format!("{b:02x}")).collect())
}

fn channel_name() -> Result<String, getrandom::Error> {
    #[cfg(windows)]
    return Ok(format!(r"\\.\pipe\poros-core-{}", random_hex(8)?));
    #[cfg(unix)]
    return Ok("@stdin".into());
}

#[cfg(windows)]
mod channel {
    use tokio::net::windows::named_pipe::{NamedPipeServer, ServerOptions};

    use crate::core_launch::pipe_security;

    pub struct Listener(NamedPipeServer);

    impl Listener {
        /// A single instance that must be the first with this name, so nothing can sit in front of it, open to
        /// this account and administrators only.
        pub fn bind(name: &str, _token: &str) -> std::io::Result<(Self, std::process::Stdio)> {
            let mut security = pipe_security::attributes()?;
            // SAFETY: the attributes and their descriptor live until create returns.
            unsafe {
                ServerOptions::new()
                    .first_pipe_instance(true)
                    .max_instances(1)
                    .reject_remote_clients(true)
                    .create_with_security_attributes_raw(
                        name,
                        (&raw mut security.attributes).cast(),
                    )
            }
            .map(|pipe| (Self(pipe), std::process::Stdio::null()))
        }

        pub async fn accept(self) -> std::io::Result<NamedPipeServer> {
            self.0.connect().await?;
            Ok(self.0)
        }
    }
}

#[cfg(unix)]
mod channel {
    use std::io::Write;
    use std::os::fd::OwnedFd;
    use std::os::unix::net::UnixStream;
    use std::process::Stdio;

    pub struct Listener(tokio::net::UnixStream);

    impl Listener {
        pub fn bind(_name: &str, token: &str) -> std::io::Result<(Self, Stdio)> {
            let (mut shell, core) = UnixStream::pair()?;
            // Only the child inherits this endpoint. The 32-byte token precedes the JSON-RPC stream.
            shell.write_all(token.as_bytes())?;
            shell.set_nonblocking(true)?;
            let stream = tokio::net::UnixStream::from_std(shell)?;
            Ok((Self(stream), Stdio::from(OwnedFd::from(core))))
        }

        pub async fn accept(self) -> std::io::Result<tokio::net::UnixStream> {
            Ok(self.0)
        }
    }
}

#[cfg(test)]
mod tests;
