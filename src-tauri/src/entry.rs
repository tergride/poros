#[cfg(not(target_os = "android"))]
include!("lib.rs");

#[cfg(target_os = "android")]
#[tauri::mobile_entry_point]
pub fn run() {
    poros_android::builder()
        .run(tauri::generate_context!())
        .expect("failed to run Poros");
}
