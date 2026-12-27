use serde_json::{Value, json};
use std::time::Duration;
use tauri::{
    Manager, RunEvent, State, WebviewWindowBuilder, Wry, ipc::Channel, plugin::PluginHandle,
};

struct Native(PluginHandle<Wry>);

#[tauri::command]
async fn core_call(
    native: State<'_, Native>,
    method: String,
    params: Option<Value>,
) -> Result<Value, Value> {
    let command = match (method.as_str(), params.as_ref()) {
        ("app.info", None) => "appInfo",
        ("vpn.state", None) => "vpnState",
        ("vpn.start", None) => "vpnStart",
        ("vpn.start", Some(Value::Object(args)))
            if args.len() == 1
                && args
                    .get("approvedServer")
                    .and_then(Value::as_str)
                    .is_some_and(|id| {
                        id.len() == 16 && id.bytes().all(|c| matches!(c, b'0'..=b'9' | b'a'..=b'f'))
                    }) =>
        {
            "vpnStart"
        }
        ("vpn.stop", None) => "vpnStop",
        ("vpn.diagnose", None) => "vpnDiagnose",
        ("mobile.call", Some(Value::Object(_))) => "mobileCall",
        _ => return Err(json!({"code": -32600, "message": "Unsupported mobile call"})),
    };
    let (args, timeout) = match params {
        Some(payload) if method == "vpn.start" => (payload, 15),
        Some(payload) => (json!({ "payload": payload.to_string() }), 180),
        None => (json!({}), 15),
    };
    let response = tokio::time::timeout(
        Duration::from_secs(timeout),
        native.0.run_mobile_plugin_async::<Value>(command, args),
    )
    .await
    .map_err(|_| json!({"code": -33003, "message": "not_answering"}))?
    .map_err(|_| json!({"code": -33003, "message": "bridge_failed"}))?;
    if let Some(error) = response.get("error") {
        return Err(json!({"code": -33003, "message": error}));
    }
    Ok(response)
}

pub fn builder() -> tauri::Builder<Wry> {
    tauri::Builder::default()
        .plugin(
            tauri::plugin::Builder::<Wry>::new("poros")
                .setup(|app, api| {
                    let handle =
                        api.register_android_plugin("dev.tergride.poros.mobile", "CorePlugin")?;
                    // A new Activity registers its Android window before the plugin resumes.
                    // Reattach the configured webview without restarting the process or VPN.
                    let owner = app.clone();
                    let resumed = Channel::<Value>::new(move |_| {
                        let app = owner.clone();
                        owner.run_on_main_thread(move || {
                            let Some(config) = app.config().app.windows.first() else {
                                return;
                            };
                            if app.get_webview_window(&config.label).is_none()
                                && WebviewWindowBuilder::from_config(&app, config)
                                    .and_then(|builder| builder.build())
                                    .is_err()
                            {
                                eprintln!("Could not restore the Android webview");
                            }
                        })
                    });
                    handle.run_mobile_plugin::<Value>(
                        "watchActivity",
                        json!({ "resumed": resumed }),
                    )?;
                    app.manage(Native(handle));
                    Ok(())
                })
                .on_event(|_, event| {
                    if let RunEvent::ExitRequested {
                        api, code: None, ..
                    } = event
                    {
                        api.prevent_exit();
                    }
                })
                .build(),
        )
        .invoke_handler(tauri::generate_handler![core_call])
}
