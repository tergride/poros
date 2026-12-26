// Only the CI example links the WKWebView driver. The shipped executable has no test bridge.
fn main() {
    #[cfg(target_os = "macos")]
    {
        let probe = objc2::runtime::AnyClass::get(c"PorosUIProbe")
            .expect("build with script/check_macos_ui.sh");
        // SAFETY: +[PorosUIProbe start] takes no arguments and returns void.
        unsafe {
            let _: () = objc2::msg_send![probe, start];
        }
        poros_lib::run();
    }
}
