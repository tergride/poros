#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

platform="$(go env GOHOSTOS)-$(go env GOHOSTARCH)"
if [[ "$platform" != "${1:-$platform}" ]]; then
    echo "Expected $1, running on $platform" >&2
    exit 1
fi
config=src-tauri/tauri.unix.conf.json
case "$platform" in
    linux-amd64) bundle=deb ;;
    darwin-amd64|darwin-arm64)
        bundle=app
        MACOSX_DEPLOYMENT_TARGET=$(node -p "require('./$config').bundle.macOS.minimumSystemVersion")
        export MACOSX_DEPLOYMENT_TARGET
        ;;
    *) echo "Unsupported platform: $platform" >&2; exit 1 ;;
esac

out="$PWD/deployment"
mkdir -p "$out/release"
target=$(rustc --print host-tuple)
version=$(cargo metadata --manifest-path src-tauri/Cargo.toml --format-version 1 --no-deps --locked | node -p "JSON.parse(require('node:fs').readFileSync(0)).packages[0].version")
package="$out/release/Poros-$version-$platform"
export POROS_VERSION="$version"
export VITE_POROS_UNIX_VERSION="$version"
export VITE_POROS_UNIX_PLATFORM="$platform"
(
    cd core
    go tool tygo generate
    tags=with_quic,with_wireguard,with_utls,with_dhcp,with_openvpn,with_openconnect,badlinkname,tfogo_checklinkname0,with_naive_outbound
    if [[ "$bundle" == deb ]]; then
        # The static Linux archive requires Chromium's own LLVM toolchain.
        export CGO_ENABLED=0
        tags+=,with_purego
        cronet=github.com/sagernet/cronet-go/lib/linux_amd64
        go mod download "$cronet"
        install -m644 "$(go list -m -f '{{.Dir}}' "$cronet")/libcronet.so" "$out/libcronet.so"
    else
        export CGO_ENABLED=1
    fi
    if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
        printf 'tags=%s\ncgo=%s\n' "$tags" "$CGO_ENABLED" >> "$GITHUB_OUTPUT"
    fi
    singbox=$(go list -m -f '{{.Version}}' github.com/sagernet/sing-box)
    flags="-w -s -X github.com/sagernet/sing-box/constant.Version=$singbox -X internal/godebug.defaultGODEBUG=multipathtcp=0 -checklinkname=0"
    go test -mod=readonly -tags "$tags" -timeout 90s ./internal/sysproxy ./internal/network
    go build -mod=readonly -trimpath -ldflags "-s -w" -o "$out/PorosNetwork.bin" ./cmd/poros-network
    if [[ "$bundle" == app ]]; then
        codesign --force --sign - --identifier dev.tergride.poros.network "$out/PorosNetwork.bin"
    fi
    digest=$(shasum -a 256 "$out/PorosNetwork.bin" | cut -d ' ' -f1)
    flags+=" -X PorosCore/internal/network.Digest=$digest"
    desktop_tests='TestUnavailableDesktopModes|TestDesktopKeyMigration|TestUnavailableKeyIsNotReplaced|TestTrustedNetworkTool|TestTunSubnetConflict'
    desktop_tests+='|TestLinuxGuardLossClearsProtection|TestLinuxGuardStartupAllowsHandshake|TestPFActivationRequiresConfirmation|TestMacResetPermission'
    desktop_tests+='|TestPFActiveTransports|TestPFTransportProtocols|TestPFXHTTPDownload'
    desktop_tests+='|TestConnectionThroughSingBox|TestConnectionThroughXray|TestConnectionThroughWireGuard'
    desktop_tests+='|TestF5Login|TestF5LoginScope|TestF5LoginProtection|TestBrowserLoginCancellation'
    desktop_tests+='|TestMissingTunnelSecrets|TestF5EndpointWithoutStoredPassword|TestWireGuardEndpointFile|TestUpdateKeepsWireGuardPeersDistinct'
    desktop_tests+='|TestKillSwitchMigration|TestRestoreConnectionOnLaunch|TestKillSwitchUnconfirmedStopPreventsInstallation|TestUpdateReservesIdleDuringBackgroundWork'
    desktop_tests+='|TestOverlappingStopsKeepRuntimeFailure|TestNetworkLossBelongsToOneConnection|TestRefusalPublishesPendingProxyRecovery'
    desktop_tests+='|TestKillSwitchDisableClearsConfirmedReleaseFailure|TestStopRetainsShutdownErrorAfterProxyRecovery|TestStopRetriesSystemProxyRelease'
    go test -mod=readonly -tags "$tags" -ldflags "-checklinkname=0" -timeout 90s ./engine -run "^($desktop_tests)$"
    if [[ "${POROS_CHECK_TUN:-}" == 1 ]]; then
        go test -mod=readonly -tags "$tags" -ldflags "-checklinkname=0" -c -o "$out/handoff.test" ./internal/boxmain
        if [[ "$bundle" == deb ]]; then
            sudo -n /usr/bin/timeout 45 /usr/bin/unshare --net -- /usr/bin/python3 -I \
                "$PWD/../script/check_linux_tun.py" "$out/handoff.test" | tee "$out/handoff.log"
        else
            go build -mod=readonly -o "$out/check-utun" ../script/check_tun_darwin.go
            "$out/check-utun" "$out/handoff.test" | tee "$out/handoff.log"
            go test -mod=readonly -c -o "$out/network.test" ./internal/network
            sudo -n /usr/bin/env POROS_TEST_SCOPED_UTUN=1 "$out/network.test" -test.v -test.run '^TestScopedUtun$' -test.timeout=90s | tee "$out/network.log"
            grep -q '^--- PASS: TestScopedUtun ' "$out/network.log"
        fi
        for case_name in '' /datagram /dual-stack /dual-stack/{udp6,tcp4,tcp6,dns-udp4,dns-udp6,dns-tcp4,dns-tcp6}; do
            grep -q "^[[:space:]]*--- PASS: TestExternalTunHandoff$case_name (" "$out/handoff.log"
        done
    fi
    go build -mod=readonly -trimpath -tags "$tags" -ldflags "$flags" -o "$out/PorosCore-$target" .
)

npm ci
# The largest image in the application ICO is a square PNG.
node --input-type=module <<'JS'
import { readFileSync, writeFileSync } from 'node:fs'
const icon = readFileSync('src-tauri/icons/icon.ico')
const offset = icon.readUInt32LE(18)
writeFileSync('deployment/icon.png', icon.subarray(offset, offset + icon.readUInt32LE(14)))
JS
npm run tauri -- icon "$out/icon.png" --output "$out/icons"
staging=$(mktemp -d "$out/check.XXXXXXXX")
cleanup() {
    if [[ -d "$staging/mounted/Poros.app" ]]; then
        hdiutil detach "$staging/mounted" || return 1
    fi
    rm -rf -- "${staging:?}"
}
trap cleanup EXIT
release=src-tauri/target/release
if [[ "$bundle" == deb ]]; then
    npm run tauri -- build --config "$config" --no-bundle -- --locked
    # Keep Cronet next to its loader without installing a shared library in /usr/bin.
    # Installed files must be readable by the desktop user even under a private build umask.
    build_umask=$(umask)
    umask 022
    root="$staging/deb"
    # Debian sorts a tilde before the final version with the same numbers.
    deb_version="${version/-/\~}"
    mkdir -p "$root"/{DEBIAN,usr/bin,usr/lib/poros,usr/share/doc/poros}
    install -m755 "$release/Poros" "$root/usr/lib/poros/"
    install -m755 "$out/PorosCore-$target" "$root/usr/lib/poros/PorosCore"
    install -m755 "$out/PorosNetwork.bin" "$root/usr/lib/poros/PorosNetwork"
    install -m644 "$out/libcronet.so" "$root/usr/lib/poros/"
    ln -s ../lib/poros/Poros "$root/usr/bin/poros"
    install -m644 LICENSE THIRD-PARTY-NOTICES.txt "$root/usr/share/doc/poros/"
    install -Dm644 "$out/icons/128x128.png" "$root/usr/share/icons/hicolor/128x128/apps/poros.png"
    install -Dm644 script/poros.desktop "$root/usr/share/applications/poros.desktop"
    metainfo=dev.tergride.poros.metainfo.xml
    install -Dm644 "script/$metainfo" "$root/usr/share/metainfo/$metainfo"
    cat > "$root/DEBIAN/control" <<EOF
Package: poros
Version: $deb_version
Architecture: amd64
Maintainer: Tergride
Homepage: https://poros.tergride.dev/
Bugs: https://github.com/tergride/poros/issues
Section: net
Priority: optional
Depends: libwebkit2gtk-4.1-0, libgtk-3-0t64, libayatana-appindicator3-1, gnome-keyring | org.freedesktop.secrets
Recommends: dconf-cli, pkexec
Description: Open-source VPN and proxy client
 Poros is an open-source VPN and proxy client. It supports profiles and
 subscriptions, server testing, and custom traffic routing.
 .
 Beta for Ubuntu 24.04 x64 with GNOME. The system proxy requires GSettings
 and dconf. Profiles require an unlocked Secret Service collection.
 TUN requires the optional network helper, iproute2, nftables and
 systemd-resolved. The TUN kill switch uses nftables.
 Automatic updates are unavailable.
EOF
    umask "$build_umask"
    dpkg-deb --build --root-owner-group "$root" "$package.deb"
    dpkg-deb --info "$package.deb"
    test "$(dpkg-deb --field "$package.deb" Architecture)" = amd64
    test "$(dpkg-deb --field "$package.deb" Version)" = "$deb_version"
    test "$(dpkg-deb --field "$package.deb" Maintainer)" = Tergride
    dpkg-deb --extract "$package.deb" "$staging/extracted"
    bin="$staging/extracted/usr/lib/poros"
    test "$staging/extracted/usr/bin/poros" -ef "$bin/Poros"
    test -x "$bin/Poros"
    cmp "$out/PorosNetwork.bin" "$bin/PorosNetwork"
    test -x "$bin/PorosNetwork"
    cmp "script/$metainfo" "$staging/extracted/usr/share/metainfo/$metainfo"
    cmp script/poros.desktop "$staging/extracted/usr/share/applications/poros.desktop"
    python3 -c 'import ctypes, sys; ctypes.CDLL(sys.argv[1])' "$bin/libcronet.so"
else
    # Keep the application and DMG version intact. Apple bundle fields use numeric components.
    bundle_version="${version%%-*}"
    app_config=$(node -p "JSON.stringify({...require('./$config'),version:process.env.POROS_VERSION.split('-')[0]})")
    npm run tauri -- build --config "$app_config" --bundles app -- --locked
    mkdir "$staging/image"
    cp -R "$release/bundle/macos/Poros.app" "$staging/image/"
    ln -s /Applications "$staging/image/Applications"
    # DiskImages can report a transient busy resource on a freshly signed bundle.
    for attempt in 1 2 3 4; do
        if hdiutil create -ov -volname Poros -srcfolder "$staging/image" -format UDZO "$package.dmg" 2>"$staging/create.log"; then
            break
        fi
        cat "$staging/create.log" >&2
        if [[ "$attempt" == 4 ]] || ! grep -Fq 'Resource busy' "$staging/create.log"; then
            exit 1
        fi
        sleep "$((attempt * 3))"
    done
    hdiutil verify "$package.dmg"
    hdiutil attach -nobrowse -readonly -mountpoint "$staging/mounted" "$package.dmg"
    app="$staging/mounted/Poros.app"
    codesign --verify --deep --strict --verbose "$app"
    cmp "$out/PorosNetwork.bin" "$app/Contents/Resources/PorosNetwork.bin"
    codesign --verify --strict "$app/Contents/Resources/PorosNetwork.bin"
    plist="$app/Contents/Info.plist"
    test "$(plutil -extract CFBundleIdentifier raw "$plist")" = dev.tergride.poros
    test "$(plutil -extract CFBundleShortVersionString raw "$plist")" = "$bundle_version"
    test "$(plutil -extract CFBundleVersion raw "$plist")" = "$bundle_version"
    test "$(plutil -extract CFBundleName raw "$plist")" = Poros
    test "$(plutil -extract LSMinimumSystemVersion raw "$plist")" = "$MACOSX_DEPLOYMENT_TARGET"
    test "$(plutil -extract NSHumanReadableCopyright raw "$plist")" = "© 2026-2027 Tergride"
    for language in en ru; do
        plutil -lint "$app/Contents/Resources/$language.lproj/InfoPlist.strings"
    done
    bin="$app/Contents/MacOS"
    test -x "$bin/Poros"
    for executable in "$bin/Poros" "$bin/PorosCore" "$app/Contents/Resources/PorosNetwork.bin"; do
        lipo "$executable" -verify_arch "$(uname -m)"
        minimum=$(otool -l "$executable" | awk '$1 == "minos" {print $2}')
        echo "$(basename "$executable") requires macOS $minimum"
        test "$minimum" = "$MACOSX_DEPLOYMENT_TARGET" || test "$minimum" = "$MACOSX_DEPLOYMENT_TARGET.0"
    done
fi

test -x "$bin/PorosCore"
export POROS_TEST_CORE="$bin/PorosCore"
export TAURI_CONFIG
TAURI_CONFIG=$(cat "$config")
ipc_cases=(
    core_process::tests::calls_the_core_and_receives_its_events
    browser_login::tests::only_the_approved_gateway_starts_a_private_session
    browser_login::tests::only_the_two_secure_gateway_cookies_complete_a_login
    data_dir::tests::imports_once_without_changing_the_previous_profile
    data_dir::tests::keeps_both_profiles_on_conflict
    data_dir::tests::refuses_links_without_installing_a_partial_copy
    instance::desktop::tests::forwards_links_and_reclaims_stale_socket
    instance::desktop::tests::refuses_redirected_socket_directory
    system::desktop::tests::owns_only_the_login_entry_of_this_executable
    savefile::tests::exports_are_private_and_reject_links
)
ipc_test=(cargo test --locked --release --manifest-path src-tauri/Cargo.toml --lib -- --exact "${ipc_cases[@]}" --nocapture)
if [[ "$bundle" == deb ]]; then
    # Keep both the D-Bus service and its files separate from the desktop session.
    mkdir -m 700 "$staging/home" "$staging/run"
    env -u GNOME_KEYRING_CONTROL HOME="$staging/home" XDG_RUNTIME_DIR="$staging/run" \
        XDG_DATA_HOME="$staging/home/.local/share" XDG_CONFIG_HOME="$staging/home/.config" \
        dbus-run-session -- bash -ec '
            head -c 32 /dev/urandom | base64 | gnome-keyring-daemon --unlock --components=secrets >/dev/null
            gnome-keyring-daemon --start --components=secrets >/dev/null
            export HOME="$1"
            shift
            exec "$@"
        ' poros-keyring "$HOME" "${ipc_test[@]}"
else
    "${ipc_test[@]}"
fi | tee "$staging/ipc.log"
grep -Fq "test result: ok. ${#ipc_cases[@]} passed;" "$staging/ipc.log"
