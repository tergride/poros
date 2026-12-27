fn main() {
    println!("cargo:android_library_path={}", env!("CARGO_MANIFEST_DIR"));
}
