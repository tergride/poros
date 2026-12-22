#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

platform="$(go env GOHOSTOS)-$(go env GOHOSTARCH)"
if [[ "$platform" != "${1:-$platform}" ]]; then
    echo "Expected $1, running on $platform" >&2
    exit 1
fi
case "$platform" in
    linux-amd64) bundle=deb ;;
    darwin-amd64|darwin-arm64) bundle=app ;;
    *) echo "Unsupported platform: $platform" >&2; exit 1 ;;
esac

out="$PWD/deployment"
mkdir -p "$out/release"
target=$(rustc --print host-tuple)
version=$(cargo metadata --manifest-path src-tauri/Cargo.toml --format-version 1 --no-deps --locked | node -p "JSON.parse(require('node:fs').readFileSync(0)).packages[0].version")
package="$out/release/Poros-$version-$platform"
(
    cd core
    go tool tygo generate
    # Cronet is linked from the platform's static archive on Unix.
    tags=with_quic,with_wireguard,with_utls,with_dhcp,with_openvpn,with_openconnect,badlinkname,tfogo_checklinkname0,with_naive_outbound
    singbox=$(go list -m -f '{{.Version}}' github.com/sagernet/sing-box)
    flags="-w -s -X github.com/sagernet/sing-box/constant.Version=$singbox -X internal/godebug.defaultGODEBUG=multipathtcp=0 -checklinkname=0"
    CGO_ENABLED=1 go build -mod=readonly -trimpath -tags "$tags" -ldflags "$flags" -o "$out/PorosCore-$target" .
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
config=src-tauri/tauri.unix.conf.json
npm run tauri -- build --config "$config" --bundles "$bundle" -- --locked

staging=$(mktemp -d "$out/check.XXXXXXXX")
bundles=src-tauri/target/release/bundle
if [[ "$bundle" == deb ]]; then
    cp "$bundles"/deb/*.deb "$package.deb"
    dpkg-deb --info "$package.deb"
    test "$(dpkg-deb --field "$package.deb" Architecture)" = amd64
    dpkg-deb --extract "$package.deb" "$staging"
    bin="$staging/usr/bin"
    test -x "$bin/Poros"
    file "$bin/Poros" "$bin/PorosCore"
else
    mkdir "$staging/image"
    cp -R "$bundles/app/Poros.app" "$staging/image/"
    ln -s /Applications "$staging/image/Applications"
    hdiutil create -ov -volname Poros -srcfolder "$staging/image" -format UDZO "$package.dmg"
    hdiutil verify "$package.dmg"
    hdiutil attach -nobrowse -readonly -mountpoint "$staging/mounted" "$package.dmg"
    trap 'hdiutil detach "$staging/mounted"' EXIT
    app="$staging/mounted/Poros.app"
    codesign --verify --deep --strict --verbose "$app"
    bin="$app/Contents/MacOS"
    test -x "$bin/Poros"
    lipo "$bin/Poros" -verify_arch "$(uname -m)"
    lipo "$bin/PorosCore" -verify_arch "$(uname -m)"
fi

test -x "$bin/PorosCore"
export POROS_TEST_CORE="$bin/PorosCore"
export TAURI_CONFIG
TAURI_CONFIG=$(cat "$config")
cargo test --locked --release --manifest-path src-tauri/Cargo.toml --lib \
    core_process::tests::calls_the_core_and_receives_its_events -- --exact --nocapture | tee "$staging/ipc.log"
grep -q 'test result: ok. 1 passed' "$staging/ipc.log"
