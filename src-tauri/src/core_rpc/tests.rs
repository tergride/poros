use super::*;

#[tokio::test]
async fn malformed_messages_cannot_acknowledge_changes_or_publish_events() {
    for line in [
        r#"{"jsonrpc":"2.0","id":1}"#,
        r#"{"jsonrpc":"2.0","id":1,"result":true,"error":{"code":-1,"message":"failed"}}"#,
        r#"{"jsonrpc":"2.0","id":1,"error":null}"#,
        r#"{"jsonrpc":"2.0","id":1,"error":{"code":1}}"#,
        r#"{"jsonrpc":"2.0","id":1,"error":{"code":"1","message":"failed"}}"#,
        r#"{"jsonrpc":"2.0","id":1,"method":"changed","result":true}"#,
        r#"{"jsonrpc":"2.0","id":"1","method":"changed"}"#,
        r#"{"jsonrpc":"2.0","id":null,"method":"changed"}"#,
        r#"{"jsonrpc":"2.0","method":"changed","result":null}"#,
        r#"{"jsonrpc":"2.0","method":""}"#,
        r#"{"jsonrpc":"1.0","id":1,"result":null}"#,
        r#"{"id":1,"result":true}"#,
        "broken",
    ] {
        let (link, _writes) = Link::new(0);
        let mut first = PendingCall::new(&link.pending, 1).unwrap();
        let mut second = PendingCall::new(&link.pending, 2).unwrap();
        let stream = format!("{line}\n{{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":true}}\n");
        read_lines(stream.as_bytes(), link.pending.clone(), |_, _| {
            panic!("event: {line}")
        })
        .await;
        for call in [&mut first, &mut second] {
            let error = call.reply.try_recv().unwrap().expect_err(line);
            assert_eq!(error.code, CODE_NOT_RUNNING, "{line}");
        }
    }
}

#[tokio::test]
async fn a_reply_missing_its_last_newline_cannot_confirm_a_change() {
    let (link, _writes) = Link::new(0);
    let mut call = PendingCall::new(&link.pending, 1).unwrap();
    let stream = br#"{"jsonrpc":"2.0","id":1,"result":true}"#;
    read_lines(
        stream.as_slice(),
        link.pending.clone(),
        |_, _| unreachable!(),
    )
    .await;
    assert_eq!(
        call.reply.try_recv().unwrap().unwrap_err().code,
        CODE_NOT_RUNNING
    );
}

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
        assert!(link.pending.lock().unwrap().calls.is_empty());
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
    assert!(link.pending.lock().unwrap().calls.is_empty());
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
        let error = tokio::time::timeout(Duration::from_secs(1), rpc.call(1, method, Value::Null))
            .await
            .expect("a stale command was sent")
            .unwrap_err();
        assert_eq!(error.code, CODE_NOT_RUNNING);
    }
    assert!(current.pending.lock().unwrap().calls.is_empty());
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
    assert!(pending.lock().unwrap().calls.is_empty());
    let mut next = PendingCall::new(&pending, 2).unwrap();
    link.tx.send((2, "next".into())).unwrap();
    rpc.detach();
    drop(link);
    let mut sent = Vec::new();
    write_lines(&mut sent, rx, pending.clone()).await;
    assert_eq!(sent, b"next\n");

    let replies = b"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":false}\n{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":true}\n";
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
    assert!(link.pending.lock().unwrap().calls.is_empty());
}

#[tokio::test]
async fn a_late_reply_after_timeout_cannot_answer_the_next_call() {
    let (link, _rx) = Link::new(0);
    let first = PendingCall::new(&link.pending, 1).unwrap();
    first.send(&link.tx, "app.info", Value::Null).unwrap();
    let error = first.wait("app.info", Duration::ZERO).await.unwrap_err();
    assert_eq!(error.code, CODE_TIMEOUT);
    assert!(link.pending.lock().unwrap().calls.is_empty());

    let mut next = PendingCall::new(&link.pending, 2).unwrap();
    let replies = br#"{"jsonrpc":"2.0","id":1,"error":{"code":1,"message":"late"}}
{"jsonrpc":"2.0","id":2,"result":42}
"#;
    read_lines(replies.as_slice(), link.pending, |_, _| unreachable!()).await;
    assert_eq!(next.reply.try_recv().unwrap().unwrap(), json!(42));
}

#[tokio::test]
async fn null_results_errors_and_notifications_stay_distinct() {
    let (link, _writes) = Link::new(0);
    let mut first = PendingCall::new(&link.pending, 1).unwrap();
    let mut second = PendingCall::new(&link.pending, 2).unwrap();
    let events = std::cell::RefCell::new(Vec::new());
    let stream = br#"{"jsonrpc":"2.0","method":"ready"}
{"jsonrpc":"2.0","id":2,"error":{"code":-123,"message":"failed","data":{"cause":5}}}
{"jsonrpc":"2.0","method":"changed","params":{"count":3}}
{"jsonrpc":"2.0","id":1,"result":null}
"#;
    read_lines(stream.as_slice(), link.pending.clone(), |name, params| {
        events.borrow_mut().push((name.to_owned(), params));
    })
    .await;
    assert_eq!(first.reply.try_recv().unwrap().unwrap(), Value::Null);
    let error = second.reply.try_recv().unwrap().unwrap_err();
    assert_eq!(error.code, -123);
    assert_eq!(error.message, "failed");
    assert_eq!(error.data, Some(json!({"cause":5})));
    assert_eq!(
        events.into_inner(),
        [
            ("ready".to_owned(), Value::Null),
            ("changed".to_owned(), json!({"count":3}))
        ]
    );
}

#[tokio::test]
async fn an_invalid_stream_rejects_later_calls_before_publication() {
    let rpc = Rpc::new();
    let (link, mut writes) = Link::new(0);
    read_lines(&b"bad\n"[..], link.pending.clone(), |_, _| unreachable!()).await;
    let mut session = ProfileSession::default();
    let handshake = rpc.handshake(&link, json!({}), &mut session);
    let result = tokio::time::timeout(Duration::from_secs(1), handshake)
        .await
        .unwrap();
    assert!(result.is_err());
    assert!(matches!(
        writes.try_recv(),
        Err(mpsc::error::TryRecvError::Empty)
    ));
}
