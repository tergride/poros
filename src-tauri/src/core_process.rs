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

use std::collections::VecDeque;
use std::io::{Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use serde::Serialize;
use serde_json::Value;
use tokio::io::{AsyncBufReadExt, BufReader};
use tokio::sync::{mpsc, watch};

use crate::core_launch::{self, Arguments, ElevationError, Process};
use crate::core_profile::{self, ProfileRequest, ProfileSession};
pub(crate) use crate::core_rpc::CODE_TIMEOUT;
pub use crate::core_rpc::CoreError;
use crate::core_rpc::{Link, Rpc};

mod changes;
mod replacement;
pub(crate) use changes::CoreChanges;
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
/// The last lines the core wrote, to show why it stopped.
const TAIL_LINES: usize = 20;
const TAIL_BYTES: u64 = 64 * 1024;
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

type Tail = Arc<Mutex<VecDeque<String>>>;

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
fn exited(exit: core_launch::Exit, stderr: &Mutex<VecDeque<String>>, data_dir: &Path) -> Outcome {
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
            with_tail(exit.text, stderr, data_dir)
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
    let stderr = collect_stderr(&mut process);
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

fn collect_stderr(process: &mut Process) -> Tail {
    let tail = Arc::new(Mutex::new(VecDeque::with_capacity(TAIL_LINES)));
    if let Process::Child(child) = process
        && let Some(stderr) = child.stderr.take()
    {
        let tail = tail.clone();
        tauri::async_runtime::spawn(async move {
            let mut lines = BufReader::new(stderr).lines();
            while let Ok(Some(line)) = lines.next_line().await {
                let mut tail = tail.lock().unwrap();
                if tail.len() == TAIL_LINES {
                    tail.pop_front();
                }
                tail.push_back(line);
            }
        });
    }
    tail
}

/// Adds the core's last words to why it stopped: its stderr, or else its log, which is all an elevated core has.
fn with_tail(reason: String, stderr: &Mutex<VecDeque<String>>, data_dir: &Path) -> String {
    let mut lines: Vec<String> = stderr.lock().unwrap().iter().cloned().collect();
    if lines.is_empty() {
        lines = log_tail(data_dir);
    }
    if lines.is_empty() {
        reason
    } else {
        format!("{reason}: {}", lines.join("\n"))
    }
}

fn log_tail(data_dir: &Path) -> Vec<String> {
    let Ok(mut file) = std::fs::File::open(data_dir.join("logs").join("core.log")) else {
        return Vec::new();
    };
    let Ok(size) = file.metadata().map(|meta| meta.len()) else {
        return Vec::new();
    };
    let start = size.saturating_sub(TAIL_BYTES);
    if file.seek(SeekFrom::Start(start)).is_err() {
        return Vec::new();
    }
    let mut bytes = Vec::new();
    if file.take(size - start).read_to_end(&mut bytes).is_err() {
        return Vec::new();
    }
    let text = String::from_utf8_lossy(&bytes);
    let mut lines: Vec<String> = text
        .rsplit_terminator('\n')
        .take(TAIL_LINES)
        .map(|line| line.trim_end_matches('\r').to_owned())
        .collect();
    lines.reverse();
    lines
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
mod tests {
    use super::*;
    use crate::core_rpc::{CALL_TIMEOUT, CODE_NOT_RUNNING};
    use serde_json::json;

    struct Channel(mpsc::UnboundedSender<(String, Value)>);

    #[test]
    fn failed_handshakes_exhaust_the_restart_limit_until_a_stable_run() {
        let mut restarts = 0;
        for seconds in [2, 4, 8, 16, 16] {
            assert_eq!(
                restart_delay(&mut restarts, Duration::ZERO),
                Some(Duration::from_secs(seconds))
            );
        }
        assert_eq!(restart_delay(&mut restarts, Duration::ZERO), None);
        assert_eq!(
            restart_delay(&mut restarts, STABLE_RUN),
            Some(Duration::from_secs(2))
        );
    }

    #[test]
    fn crash_log_tail_is_bounded_even_for_one_long_line() {
        let data_dir =
            std::env::temp_dir().join(format!("poros-log-test-{}", random_hex(4).unwrap()));
        std::fs::create_dir_all(data_dir.join("logs")).unwrap();
        let mut bytes = vec![b'x'; TAIL_BYTES as usize * 2];
        bytes.extend(b"\nlast line\n");
        std::fs::write(data_dir.join("logs/core.log"), bytes).unwrap();
        let tail = log_tail(&data_dir);
        std::fs::remove_dir_all(&data_dir).unwrap();
        assert_eq!(tail.last().map(String::as_str), Some("last line"));
        assert!(tail.iter().map(String::len).sum::<usize>() <= TAIL_BYTES as usize);
    }

    fn idle_core() -> (Core, mpsc::UnboundedReceiver<(String, Value)>) {
        let (events, received) = mpsc::unbounded_channel();
        let (core, _) = Core::channel(Channel(events));
        (core, received)
    }

    #[test]
    fn only_the_current_core_can_publish_events() {
        let (core, mut events) = idle_core();
        let shared = &core.shared;
        shared.set_status(CoreState::Ready, false, None);
        let first = core.status();
        shared.set_status(CoreState::Starting, false, None);
        shared.event(first.generation, "closing", Value::Null);
        shared.set_status(CoreState::Starting, false, None);
        shared.set_status(CoreState::Ready, false, None);
        let current = core.status();
        assert_eq!(current.generation, first.generation + 1);
        assert!(current.revision > first.revision);
        shared.event(first.generation, "stale", Value::Null);
        shared.event(current.generation, "current", Value::Null);
        shared.set_status(CoreState::Down, false, None);
        shared.event(current.generation, "down", Value::Null);
        assert_eq!(events.try_recv().unwrap().0, "current");
        assert!(events.try_recv().is_err());
    }

    #[tokio::test]
    async fn shutdown_persists_before_the_supervisor_subscribes() {
        let (core, _) = idle_core();
        core.shutdown().await;
        assert!(*core.shared.stop.subscribe().borrow());
    }

    impl Sink for Channel {
        fn event(&self, _generation: u64, method: &str, params: Value) {
            let _ = self.0.send((method.to_string(), params));
        }
        fn status(&self, _: &CoreStatus) {}
    }

    async fn wait_ready(core: &Core, elevated: bool, timeout: Duration) {
        let deadline = Instant::now() + timeout;
        loop {
            let status = core.status();
            if status.state == CoreState::Ready && status.elevated == elevated {
                return;
            }
            assert!(
                Instant::now() < deadline,
                "core did not become ready: {status:?}"
            );
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    }

    fn start_test_core(
        program: std::ffi::OsString,
    ) -> (Core, PathBuf, mpsc::UnboundedReceiver<(String, Value)>) {
        let data_dir =
            std::env::temp_dir().join(format!("poros-core-test-{}", random_hex(4).unwrap()));
        let core = start_test_core_with(program, data_dir.clone());
        (core.0, data_dir, core.1)
    }

    fn start_test_core_in(
        data_dir: PathBuf,
    ) -> (Core, PathBuf, mpsc::UnboundedReceiver<(String, Value)>) {
        let program = std::env::var_os("POROS_TEST_CORE").expect("POROS_TEST_CORE");
        let core = start_test_core_with(program, data_dir.clone());
        (core.0, data_dir, core.1)
    }

    fn start_test_core_with(
        program: std::ffi::OsString,
        data_dir: PathBuf,
    ) -> (Core, mpsc::UnboundedReceiver<(String, Value)>) {
        let (tx, events) = mpsc::unbounded_channel();
        let core = Core::start(
            CoreConfig {
                program: program.into(),
                data_dir,
            },
            Channel(tx),
        );
        (core, events)
    }

    fn assert_idle_connection(state: &Value) {
        assert_eq!(state["state"], "idle");
        assert_eq!(state["serverId"], "");
        assert_eq!(state["tun"], Value::Bool(false));
        assert_eq!(state["systemProxy"], Value::Bool(false));
        assert_eq!(state["since"].as_u64(), Some(0));
        assert_eq!(state["error"], "");
    }

    async fn assert_idle_state(core: &Core) {
        let generation = core.status().generation;
        let connection = core
            .call(generation, "connection.state", Value::Null)
            .await
            .expect("connection.state");
        assert_idle_connection(&connection);
        let protection = core
            .call(generation, "killSwitch.state", Value::Null)
            .await
            .expect("killSwitch.state");
        assert_eq!(protection["on"], Value::Bool(false));
        assert_eq!(protection["full"], Value::Bool(false));
        assert!(matches!(
            protection.get("activating"),
            None | Some(Value::Bool(false))
        ));
        assert_eq!(protection["error"], "");
    }

    /// Talks to a real core. Set POROS_TEST_CORE to the built PorosCore.exe to run it.
    #[tokio::test(flavor = "multi_thread")]
    async fn calls_the_core_and_receives_its_events() {
        let Some(program) = std::env::var_os("POROS_TEST_CORE") else {
            eprintln!("POROS_TEST_CORE is not set, skipping");
            return;
        };
        let (core, data_dir, mut events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;

        let generation = core.status().generation;
        let info = core
            .call(generation, "app.info", Value::Null)
            .await
            .expect("app.info");
        assert_eq!(info["elevated"], Value::Bool(core.status().elevated));
        assert!(info["dataDir"].as_str().map(Path::new) == Some(data_dir.as_path()));
        assert!(info["singBox"].as_str().is_some_and(|v| !v.is_empty()));
        assert!(info["xray"].as_str().is_some_and(|v| !v.is_empty()));
        assert!(info["tunSupported"].is_boolean());
        assert!(info["tunRequiresElevation"].is_boolean());
        assert!(info["tunStrictRouteSupported"].is_boolean());
        assert!(info["nativeGuard"].is_boolean());
        assert!(info["windowsFirewallPrompt"].is_boolean());
        assert!(info["systemProxyWinInet"].is_boolean());
        assert!(info["systemProxySupported"].is_boolean());
        assert!(info["networkHelper"].is_string());

        assert_idle_state(&core).await;
        let stopped = core
            .call(generation, "connection.stop", Value::Null)
            .await
            .expect("connection.stop");
        assert_idle_connection(&stopped);
        let (method, params) = tokio::time::timeout(CALL_TIMEOUT, events.recv())
            .await
            .unwrap()
            .unwrap();
        assert_eq!(method, "connection.changed");
        assert_idle_connection(&params);
        assert_idle_state(&core).await;

        let error = core
            .call(generation, "no.such.method", Value::Null)
            .await
            .expect_err("unknown method");
        assert_eq!(error.code, -32601);

        let invalid = core
            .call(
                generation,
                "network.helper",
                serde_json::json!({"action": "invalid"}),
            )
            .await
            .expect_err("invalid network action");
        assert_eq!(invalid.code, 1);
        assert_eq!(invalid.data.unwrap()["reason"], "invalid_value");

        let settings = core
            .call(generation, "settings.get", Value::Null)
            .await
            .expect("settings.get");
        assert_eq!(settings["hasProxyPassword"], false);
        assert!(settings.get("proxyPassword").is_none());
        let next = core
            .call(
                generation,
                "settings.set",
                serde_json::json!({"tun": true, "proxyPassword": "test-only"}),
            )
            .await
            .expect("settings.set");
        assert_eq!(next["hasProxyPassword"], true);
        assert!(next.get("proxyPassword").is_none());
        let (method, params) = tokio::time::timeout(CALL_TIMEOUT, events.recv())
            .await
            .unwrap()
            .unwrap();
        assert_eq!(method, "settings.changed");
        assert_eq!(params["tun"], Value::Bool(true));
        assert_eq!(params, next);

        // A new core takes over the data folder once the old one has let it go.
        let previous = core.status();
        core.restart(previous.revision).await.expect("restart");
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        let current = core.status();
        assert_eq!(current.generation, previous.generation + 1);
        assert!(current.revision > previous.revision);
        let stale = core
            .call(previous.generation, "settings.set", json!({"tun":false}))
            .await
            .unwrap_err();
        assert_eq!(stale.code, CODE_NOT_RUNNING);
        let settings = core
            .call(current.generation, "settings.get", Value::Null)
            .await
            .expect("settings.get after the restart");
        assert_eq!(settings["tun"], Value::Bool(true));
        assert_eq!(settings["hasProxyPassword"], true);
        assert!(settings.get("proxyPassword").is_none());
        let secret = core
            .call(
                current.generation,
                "settings.reveal",
                serde_json::json!({"field": "proxyPassword"}),
            )
            .await
            .expect("settings.reveal");
        assert_eq!(secret["value"], "test-only");
        assert!(
            data_dir.join("logs").join("core.log").exists(),
            "the core keeps its log in the data folder"
        );

        core.shutdown().await;
        assert_eq!(core.status().state, CoreState::Down);
        let error = core
            .call(current.generation, "app.info", Value::Null)
            .await
            .expect_err("a stopped core");
        assert_eq!(error.code, CODE_NOT_RUNNING);
        std::fs::remove_dir_all(&data_dir).expect("the stopped core must release its data folder");
    }

    #[cfg(windows)]
    #[tokio::test(flavor = "multi_thread")]
    async fn a_queued_profile_change_cannot_follow_a_restart() {
        let Some(program) = std::env::var_os("POROS_TEST_CORE") else {
            return;
        };
        let (core, data_dir, _events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        let previous = core.status();
        let change = ProfileRequest::Change {
            mode: crate::core_profile::Mode::Password,
            password: random_hex(16).unwrap(),
            stop: false,
        };
        let (restart, stale) = tokio::join!(
            core.restart(previous.revision),
            core.open_profile(previous.revision, change)
        );
        restart.unwrap();
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .unwrap();
        let current = core.status().generation;
        core.shutdown().await;
        std::fs::remove_dir_all(data_dir).unwrap();
        assert!(
            stale.is_err(),
            "a second process accepted an earlier profile change"
        );
        assert_eq!(current, previous.generation + 1);
        assert_eq!(info["profileProtection"], "plain");
    }

    #[tokio::test]
    async fn an_update_cannot_overtake_a_replacement() {
        let (events, _) = mpsc::unbounded_channel();
        let (core, mut requests) = Core::channel(Channel(events));
        core.shared.set_status(CoreState::Ready, false, None);
        let (result, ()) = tokio::join!(core.restart(core.status().revision), async {
            let request = Request::receive(&core.shared, &mut requests).await.unwrap();
            let update = crate::update::reserve_and_start(
                &core.changes,
                "0.1.1",
                |_, _| async { panic!("must not reserve the old process") },
                |_| panic!("must not start the updater"),
            )
            .await;
            assert_eq!(update.unwrap_err().code, CODE_UPDATE_FAILED);
            drop(request);
        });
        assert_eq!(result.unwrap_err().code, CODE_NOT_RUNNING);
        let permit = core.changes.install().unwrap();
        let denied = core
            .call(core.status().generation, "connection.start", Value::Null)
            .await
            .unwrap_err();
        assert_eq!(denied.code, CODE_UPDATE_FAILED);
        drop(permit);
        assert!(core.changes.replace().is_ok());
    }

    #[tokio::test]
    async fn a_reserved_update_must_keep_its_core_until_exit() {
        let Some(program) = std::env::var_os("POROS_TEST_CORE") else {
            return;
        };
        let (core, data_dir, _events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        let generation = core.status().generation;
        crate::update::reserve_and_start(
            &core.changes,
            "0.1.1",
            |method, params| {
                assert_eq!(method, "updates.install");
                assert_eq!(params, json!({"version": "0.1.1"}));
                std::future::ready(Ok(json!({"archive":"test.zip"})))
            },
            |_| Ok(()),
        )
        .await
        .unwrap();
        let restart = core.restart(core.status().revision).await;
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        let current = core.status().generation;
        core.shutdown().await;
        std::fs::remove_dir_all(data_dir).unwrap();
        assert_eq!(restart.unwrap_err().code, CODE_UPDATE_FAILED);
        assert_eq!(current, generation);
    }

    #[tokio::test]
    async fn a_delayed_reset_must_name_the_damage_prompt_the_user_saw() {
        let (events, _) = mpsc::unbounded_channel();
        let (core, mut requests) = Core::channel(Channel(events));
        core.shared
            .report(CoreState::Down, false, None, Some(REASON_DATA_DAMAGED));
        let prompt = core.status().revision;
        core.shared.set_status(CoreState::Starting, false, None);
        core.shared
            .report(CoreState::Down, false, None, Some(REASON_DATA_DAMAGED));
        let result = tokio::time::timeout(Duration::from_secs(1), core.reset_data(prompt))
            .await
            .expect("a stale reset was queued");
        assert_eq!(result.unwrap_err().code, CODE_NOT_RUNNING);
        assert!(matches!(
            requests.try_recv(),
            Err(mpsc::error::TryRecvError::Empty)
        ));
    }

    #[tokio::test]
    async fn a_reset_cannot_follow_a_second_damage_prompt() {
        let (events, _) = mpsc::unbounded_channel();
        let (core, mut requests) = Core::channel(Channel(events));
        let damaged = || {
            core.shared
                .report(CoreState::Down, false, None, Some(REASON_DATA_DAMAGED))
        };
        damaged();
        let (result, ()) = tokio::join!(core.reset_data(core.status().revision), async {
            let stale = requests.recv().await.unwrap();
            core.shared.set_status(CoreState::Starting, false, None);
            damaged();
            assert!(core.shared.requests.try_send(stale).is_ok());
            requests.close();
            assert!(
                Request::receive(&core.shared, &mut requests)
                    .await
                    .is_none()
            );
        });
        assert_eq!(result.unwrap_err().code, CODE_NOT_RUNNING);
    }

    #[tokio::test]
    async fn a_reset_requires_a_live_supervisor_and_a_successful_launch() {
        let dir = std::env::temp_dir().join(format!("poros-reset-{}", random_hex(4).unwrap()));
        std::fs::create_dir(&dir).unwrap();
        let file = dir.join(DATA_FILE);
        std::fs::write(&file, b"damaged").unwrap();
        let config = CoreConfig {
            program: dir.join("missing-core"),
            data_dir: dir.clone(),
        };
        let (events, _) = mpsc::unbounded_channel();
        let (core, mut requests) = Core::channel(Channel(events));
        core.shared
            .report(CoreState::Down, false, None, Some(REASON_DATA_DAMAGED));
        let (result, ()) = tokio::join!(core.reset_data(core.status().revision), async {
            let request = Request::receive(&core.shared, &mut requests).await.unwrap();
            assert!(request.run(&config, &core.shared, None).await.is_none());
        });
        assert_eq!(result.unwrap_err().code, CODE_START_FAILED);
        assert_eq!(std::fs::read(&file).unwrap(), b"damaged");
        core.shutdown().await;
        assert_eq!(
            core.reset_data(core.status().revision)
                .await
                .unwrap_err()
                .code,
            CODE_NOT_RUNNING
        );
        assert_eq!(std::fs::read(&file).unwrap(), b"damaged");
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[cfg(windows)]
    #[tokio::test(flavor = "multi_thread")]
    async fn protected_profile_lasts_only_until_shell_exit() {
        use crate::core_profile::{LOCKED, Mode, PASSWORD};

        async fn wait_for_input(core: &Core, reason: &str) {
            let deadline = Instant::now() + CONNECT_TIMEOUT;
            while core.status().reason != Some(reason) {
                assert!(Instant::now() < deadline, "missing profile prompt");
                tokio::time::sleep(Duration::from_millis(40)).await;
            }
            assert!(core.status().error.is_none());
            assert!(
                core.call(core.status().generation, "app.info", Value::Null)
                    .await
                    .is_err()
            );
            assert!(core.reset_data(core.status().revision).await.is_err());
        }

        let Some(program) = std::env::var_os("POROS_TEST_CORE") else {
            return;
        };
        let (core, data_dir, _events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .unwrap();
        assert_eq!(info["profileProtection"], "plain");
        let password = random_hex(16).unwrap();
        core.call(
            core.status().generation,
            "settings.set",
            json!({"proxyUsername":"portable-user"}),
        )
        .await
        .unwrap();
        core.open_profile(
            core.status().revision,
            ProfileRequest::Change {
                mode: Mode::Password,
                password: password.clone(),
                stop: false,
            },
        )
        .await
        .unwrap();
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        core.restart(core.status().revision).await.unwrap();
        wait_ready(&core, false, CONNECT_TIMEOUT).await;

        let generation = core.status().generation;
        core.shared.rpc.interrupt_reader();
        let deadline = Instant::now() + CONNECT_TIMEOUT;
        while core.status().generation == generation {
            assert!(
                Instant::now() < deadline,
                "the failed channel was not replaced"
            );
            tokio::time::sleep(Duration::from_millis(40)).await;
        }
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        assert_eq!(core.status().generation, generation + 1);
        assert!(
            core.call(generation, "settings.get", Value::Null)
                .await
                .is_err()
        );
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .unwrap();
        assert_eq!(info["profileProtection"], "password");
        assert!(info.get("session").is_none());
        assert_eq!(
            core.call(core.status().generation, "settings.get", Value::Null)
                .await
                .unwrap()["proxyUsername"],
            "portable-user"
        );
        core.shutdown().await;

        let path = data_dir.join(DATA_FILE);
        let before = std::fs::read(&path).unwrap();
        let (core, _, _events) = start_test_core_in(data_dir.clone());
        wait_for_input(&core, LOCKED).await;
        core.open_profile(
            core.status().revision,
            ProfileRequest::Unlock {
                password: "wrong".into(),
            },
        )
        .await
        .unwrap();
        wait_for_input(&core, PASSWORD).await;
        assert!(std::fs::read(&path).unwrap() == before);
        core.open_profile(
            core.status().revision,
            ProfileRequest::Unlock {
                password: password.clone(),
            },
        )
        .await
        .unwrap();
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        core.open_profile(
            core.status().revision,
            ProfileRequest::Change {
                mode: Mode::Plain,
                password: String::new(),
                stop: false,
            },
        )
        .await
        .unwrap();
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        assert_eq!(
            core.call(core.status().generation, "app.info", Value::Null)
                .await
                .unwrap()["profileProtection"],
            "plain"
        );
        core.shutdown().await;
        let (core, _, _events) = start_test_core_in(data_dir.clone());
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        assert_eq!(
            core.call(core.status().generation, "settings.get", Value::Null)
                .await
                .unwrap()["proxyUsername"],
            "portable-user"
        );
        core.shutdown().await;

        let log = std::fs::read_to_string(data_dir.join("logs/core.log")).unwrap();
        assert!(!log.contains(&password));
        std::fs::remove_dir_all(&data_dir).unwrap();
    }

    /// Goes through UAC, so it runs only in the test machine with POROS_TEST_ELEVATE=1, where the prompt is
    /// turned off for the run.
    #[tokio::test(flavor = "multi_thread")]
    async fn elevates_the_core_and_comes_back_without_rights() {
        let (Some(program), Some(_)) = (
            std::env::var_os("POROS_TEST_CORE"),
            std::env::var_os("POROS_TEST_ELEVATE"),
        ) else {
            eprintln!("POROS_TEST_CORE and POROS_TEST_ELEVATE are not set, skipping");
            return;
        };
        let (core, data_dir, _events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .expect("app.info");
        assert_eq!(info["elevated"], Value::Bool(false));

        core.elevate(core.status().revision).await.expect("elevate");
        wait_ready(&core, true, HANDOVER_TIMEOUT).await;
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .expect("app.info");
        assert_eq!(info["elevated"], Value::Bool(true), "{info}");

        core.restart(core.status().revision).await.expect("restart");
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .expect("app.info");
        assert_eq!(info["elevated"], Value::Bool(false), "{info}");

        core.shutdown().await;
        std::fs::remove_dir_all(&data_dir).expect("the stopped core must release its data folder");
    }

    /// A data file the core cannot read stops it at once, without restarts, until the user asks for clean data;
    /// the old file stays beside. Set POROS_TEST_CORE to run it.
    #[tokio::test(flavor = "multi_thread")]
    async fn waits_for_the_user_on_damaged_data() {
        let Some(program) = std::env::var_os("POROS_TEST_CORE") else {
            eprintln!("POROS_TEST_CORE is not set, skipping");
            return;
        };
        let (core, data_dir, _events) = start_test_core(program);
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        core.shutdown().await;
        let file = data_dir.join(DATA_FILE);
        let mut data = std::fs::read(&file).expect("the data file");
        for (i, byte) in data.iter_mut().take(8192).enumerate() {
            *byte = (i * 7) as u8;
        }
        std::fs::write(&file, data).expect("damage the data file");

        let (core, _, _events) = start_test_core_in(data_dir.clone());
        let deadline = Instant::now() + CONNECT_TIMEOUT;
        while core.status().reason != Some(REASON_DATA_DAMAGED) {
            assert!(
                Instant::now() < deadline,
                "the damaged data was not told: {:?}",
                core.status()
            );
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        assert_eq!(core.status().state, CoreState::Down);
        // No restart comes on its own: the next would fail the same way.
        tokio::time::sleep(Duration::from_secs(3)).await;
        assert_eq!(core.status().reason, Some(REASON_DATA_DAMAGED));

        core.reset_data(core.status().revision)
            .await
            .expect("reset_data");
        wait_ready(&core, false, CONNECT_TIMEOUT).await;
        let aside = std::fs::read_dir(&data_dir)
            .unwrap()
            .filter_map(Result::ok)
            .filter(|entry| {
                entry
                    .file_name()
                    .to_string_lossy()
                    .starts_with("poros.db.damaged-")
            })
            .count();
        assert_eq!(aside, 1, "the damaged file stays beside the new one");
        assert!(
            core.reset_data(core.status().revision).await.is_err(),
            "a core with good data keeps it"
        );
        core.shutdown().await;
        std::fs::remove_dir_all(&data_dir).expect("the stopped core must release its data folder");
    }
}
