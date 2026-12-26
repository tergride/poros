#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ "${GITHUB_ACTIONS:-}" != true || "${HOST_TYPE:-}" != github-hosted || "${RUNNER_OS:-}" != macOS ||
      "$(uname -s)" != Darwin || "$(id -u)" == 0 ]]; then
    echo "The GUI test requires a disposable GitHub-hosted macOS runner." >&2
    exit 1
fi
if [[ $# != 2 || ! -f "$1" || "$1" != *.dmg || "$2" != "${RUNNER_TEMP:?}/poros-ui" ]]; then
    echo 'Usage: bash script/check_macos_ui.sh package.dmg "$RUNNER_TEMP/poros-ui"' >&2
    exit 1
fi
output=$2
mkdir -m 700 "$output"
work=$(mktemp -d "$RUNNER_TEMP/poros-ui.XXXXXXXX")
mounted=false
cleanup() {
    if [[ "$mounted" == true ]]; then
        hdiutil detach "$work/mount" || return 1
    fi
    rm -rf -- "${work:?}"
}
trap cleanup EXIT

mkdir "$work/mount"
hdiutil attach -nobrowse -readonly -mountpoint "$work/mount" "$1"
mounted=true
app="$work/Poros.app"
ditto "$work/mount/Poros.app" "$app"
hdiutil detach "$work/mount"
mounted=false
codesign --verify --deep --strict --verbose "$app"
# Keep the local policy verdict separate from starting a locally built app without quarantine.
if spctl --assess --type execute --verbose=4 "$app" >"$work/assessment" 2>&1; then
    if grep -Fq 'override' "$work/assessment"; then
        verdict='accepted with a runner policy override'
    else
        verdict='accepted under runner policy'
    fi
else
    status=$?
    codesign --display --verbose=4 "$app" >"$work/signature" 2>&1
    if [[ "$status" == 3 ]] && grep -Fq 'rejected' "$work/assessment" && grep -Fxq 'Signature=adhoc' "$work/signature"; then
        verdict='rejected (expected for the ad hoc signature, status=3)'
    else
        echo "Gatekeeper: unexpected assessment failure (status=$status)" | tee "$output/summary.txt"
        exit 1
    fi
fi
echo "Gatekeeper: $verdict" | tee "$output/summary.txt"

config=src-tauri/tauri.unix.conf.json
MACOSX_DEPLOYMENT_TARGET=$(node -p "require('./$config').bundle.macOS.minimumSystemVersion")
export MACOSX_DEPLOYMENT_TARGET
xcrun clang -Wall -fobjc-arc -fblocks script/check_macos_ui.host.m -framework AppKit -framework CoreGraphics -o "$work/host"
# Use the runner's login session for Keychain just as the IPC tests do. Only ever
# create profiles under a new application directory on this disposable machine.
support="$HOME/Library/Application Support"
profile="$support/dev.tergride.poros"
previous="$support/dev.tergride.project-poros"
if [[ -e "$previous" || -L "$previous" || -e "$profile" || -L "$profile" ]]; then
    echo "The GUI test requires an unused application directory." >&2
    exit 1
fi
mkdir -p "$support"
run_ui() {
    local phase=$1 bundle=$2 result=0
    if [[ "$phase" != restored ]]; then
        mkdir -m 700 "$profile" || return 1
    fi
    env -i HOME="$HOME" TMPDIR="$TMPDIR" USER="$(id -un)" LOGNAME="$(id -un)" PATH=/usr/bin:/bin:/usr/sbin:/sbin LANG=en_US.UTF-8 \
        "$work/host" "$phase" "$bundle" "$app/Contents/MacOS/PorosCore" "$PWD/script/check_macos_ui.js" "$output" \
        | tee -a "$output/summary.txt" || result=1
    if [[ "$phase" != advanced || "$result" != 0 ]]; then
        mv "$profile" "$work/profile-$phase" || return 1
    fi
    return "$result"
}
failed=0
run_ui release "$app" || failed=1

# Link the driver into a separate test executable using the same shell and frontend build.
TAURI_CONFIG=$(cat "$config")
export TAURI_CONFIG
xcrun clang -Wall -fobjc-arc -fblocks -c script/check_macos_ui.m -o "$work/probe.o"
cargo rustc --manifest-path src-tauri/Cargo.toml --locked --release --example check_macos_ui \
    --features tauri/custom-protocol -- -C "link-arg=$work/probe.o" \
    -C link-arg=-Wl,-framework,WebKit -C link-arg=-Wl,-framework,AppKit
probe="$work/test/Poros.app"
mkdir -p "$probe/Contents/MacOS"
cp "$app/Contents/Info.plist" "$probe/Contents/"
ditto "$app/Contents/Resources" "$probe/Contents/Resources"
install -m 755 src-tauri/target/release/examples/check_macos_ui "$probe/Contents/MacOS/Poros"
codesign --force --sign - "$probe"
if run_ui advanced "$probe"; then
    run_ui restored "$probe" || failed=1
else
    failed=1
fi
run_ui simple "$probe" || failed=1
for image in advanced-{mode,launch,profiles,settings} restored-{profiles,settings} simple-{mode,launch,portal}; do
    test -s "$output/$image.png" || failed=1
done
exit "$failed"
