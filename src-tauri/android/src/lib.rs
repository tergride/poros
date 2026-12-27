use serde_json::{Value, json};
use std::time::Duration;
use tauri::{Manager, State, Wry, plugin::PluginHandle};

struct Native(PluginHandle<Wry>);

#[tauri::command]
async fn core_call(
    native: State<'_, Native>,
    method: String,
    params: Option<Value>,
) -> Result<Value, Value> {
    if method != "app.info" || params.is_some() {
        return Err(json!({"code": -32600, "message": "Unsupported mobile call"}));
    }
    let response = tokio::time::timeout(
        Duration::from_secs(15),
        native
            .0
            .run_mobile_plugin_async::<Value>("appInfo", json!({})),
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
                    app.manage(Native(handle));
                    Ok(())
                })
                .build(),
        )
        .invoke_handler(tauri::generate_handler![core_call])
}
