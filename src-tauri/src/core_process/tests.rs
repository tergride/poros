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
    let data_dir = std::env::temp_dir().join(format!("poros-core-test-{}", random_hex(4).unwrap()));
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

#[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
#[tokio::test(flavor = "multi_thread")]
async fn switches_to_a_verified_tunnel_worker() {
    use crate::core_profile::Mode;

    let Ok(scenario) = std::env::var("POROS_TEST_NETWORK_SERVICE") else {
        return;
    };
    assert!(matches!(
        scenario.as_str(),
        "missing" | "ready" | "busy" | "incompatible"
    ));
    let program = std::env::var_os("POROS_TEST_CORE").unwrap();
    let (core, data, _events) = start_test_core(program);
    wait_ready(&core, false, CONNECT_TIMEOUT).await;
    assert!(core.elevate(core.status().revision).await.is_err());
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
            password: random_hex(16).unwrap(),
            stop: false,
        },
    )
    .await
    .unwrap();
    wait_ready(&core, false, CONNECT_TIMEOUT).await;
    let before = core.status();
    let service = |action: &'static str| {
        core.call(
            before.generation,
            "network.helper",
            json!({"action":action}),
        )
    };
    let info = core
        .call(before.generation, "app.info", Value::Null)
        .await
        .unwrap();
    assert_eq!(info["windowsTunCore"], "portable");
    match scenario.as_str() {
        "ready" => assert_eq!(service("install").await.unwrap()["networkHelper"], "ready"),
        "missing" => assert_eq!(service("remove").await.unwrap()["networkHelper"], "missing"),
        "busy" => {
            for action in ["check", "remove"] {
                assert_eq!(
                    service(action).await.unwrap_err().data.unwrap()["reason"],
                    "tun_taken",
                    "{action}"
                );
            }
        }
        "incompatible" => {
            assert_eq!(info["networkHelper"], "newer");
            assert_eq!(
                service("install").await.unwrap_err().data.unwrap()["reason"],
                "tun_unavailable"
            );
        }
        _ => unreachable!(),
    }
    let switch = core.tunnel(before.revision).await;
    if scenario == "ready" {
        switch.unwrap();
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        assert_eq!(core.status().generation, before.generation + 1);
        assert!(core.tunnel(before.revision).await.is_err());
        let info = core
            .call(core.status().generation, "app.info", Value::Null)
            .await
            .unwrap();
        assert_eq!(info["networkHelper"], "ready");
        assert_eq!(info["windowsTunCore"], "installed");
        assert_eq!(info["elevated"], false);
        assert_eq!(info["profileProtection"], "password");
        assert_eq!(
            info["dataDir"].as_str().map(Path::new),
            Some(data.as_path())
        );
        core.restart(core.status().revision).await.unwrap();
        wait_ready(&core, false, HANDOVER_TIMEOUT).await;
        assert_eq!(core.status().generation, before.generation + 2);
    } else {
        let error = switch.unwrap_err();
        let reason = if scenario == "busy" {
            "tun_taken"
        } else {
            "tun_unavailable"
        };
        assert_eq!(error.data.unwrap()["reason"], reason);
        assert_eq!(core.status().generation, before.generation);
        assert_eq!(core.status().state, CoreState::Ready);
    }
    let settings = core
        .call(core.status().generation, "settings.get", Value::Null)
        .await
        .unwrap();
    assert_eq!(settings["proxyUsername"], "portable-user");
    assert_idle_state(&core).await;
    core.shutdown().await;
    std::fs::remove_dir_all(data).unwrap();
}

#[cfg(all(windows, target_arch = "x86_64", feature = "windows-tun-service"))]
#[tokio::test(flavor = "multi_thread")]
async fn maintains_the_network_component_without_elevating_the_core() {
    if std::env::var("POROS_VM_TESTS").as_deref() != Ok("1") {
        return;
    }
    let Ok(scenario) = std::env::var("POROS_TEST_NETWORK_MAINTENANCE") else {
        return;
    };
    assert!(matches!(
        scenario.as_str(),
        "install" | "refuse" | "invalid"
    ));
    let program = crate::core_program();
    assert_eq!(
        program,
        std::env::current_exe()
            .unwrap()
            .with_file_name("PorosCore.exe")
    );
    let (core, data, _events) = start_test_core(program.into_os_string());
    wait_ready(&core, false, CONNECT_TIMEOUT).await;
    let initial = core.status();
    let service = |action: &'static str| {
        core.call(
            initial.generation,
            "network.helper",
            json!({"action":action}),
        )
    };
    assert_eq!(service("check").await.unwrap()["networkHelper"], "missing");

    let change = service("install").await;
    match scenario.as_str() {
        "install" => {
            let ready = change.unwrap();
            assert_eq!(ready["networkHelper"], "ready");
            assert_eq!(ready["windowsTunCore"], "portable");
            assert_eq!(ready["elevated"], false);
            assert_eq!(service("remove").await.unwrap()["networkHelper"], "missing");
        }
        "refuse" => assert_eq!(change.unwrap_err().code, CODE_ELEVATION_CANCELLED),
        "invalid" => assert_eq!(
            change.unwrap_err().data.unwrap()["reason"],
            "tun_unavailable"
        ),
        _ => unreachable!(),
    }
    let info = service("check").await.unwrap();
    assert_eq!(info["networkHelper"], "missing");
    assert_eq!(info["elevated"], false);
    assert_eq!(core.status().generation, initial.generation);
    assert_idle_state(&core).await;
    core.shutdown().await;
    std::fs::remove_dir_all(data).unwrap();
    println!("MAINTENANCE {scenario} verified");
}

/// Goes through UAC, so it runs only in the test machine with POROS_TEST_ELEVATE=1, where the prompt is
/// turned off for the run.
#[cfg(not(all(windows, target_arch = "x86_64", feature = "windows-tun-service")))]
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
