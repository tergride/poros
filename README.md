<div align="center">

<img src="src/assets/img/mark.png" width="96" alt="Poros logo">

# Project Poros

[Website](https://poros.tergride.dev/) · [Source code](https://github.com/tergride/poros) · [Support](https://github.com/tergride/poros/issues) · [Changelog](CHANGELOG.md) · [Releases](https://github.com/tergride/poros/releases)

**A portable VPN and proxy client for Windows**<br>
on [sing-box](https://github.com/SagerNet/sing-box) and [Xray-core](https://github.com/XTLS/Xray-core), with a simple mode for every day and an advanced one with every setting

[![Latest release](https://img.shields.io/github/v/release/tergride/poros?style=flat-square&label=release&color=1e6fe0)](https://github.com/tergride/poros/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/tergride/poros/total?style=flat-square&label=downloads&color=5b52ee)](https://github.com/tergride/poros/releases)
[![Windows 10 and 11](https://img.shields.io/badge/Windows-10%20%7C%2011-7354eb?style=flat-square)](#download)
[![License GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-8a4be8?style=flat-square)](LICENSE)

**English** · [Русский](README.ru.md)

[Download](#download) · [What it does](#what-it-does) · [Portable profiles](#protecting-and-moving-windows-profiles) · [For developers](#for-developers) · [License](#license)

<img src="e2e/visual.spec.ts-snapshots/main-connected-chromium-win32.png" width="860" alt="Poros in simple mode, connected">

</div>

## Download

**Linux.** Download the [beta for Ubuntu 24.04 x64 with GNOME](https://github.com/tergride/poros/releases) as a DEB package. Install updates manually.

**Windows.** Choose one of two files from the [latest release](https://github.com/tergride/poros/releases/latest):

- `Poros-<version>-windows-amd64.exe` is a self-extracting archive. It unpacks Poros into the folder you choose, `%LOCALAPPDATA%\Programs\Poros` by default, and, if their boxes are ticked, adds shortcuts on the desktop and in the Start menu and starts Poros. It writes nothing to the registry.
- `Poros-<version>-windows-amd64.zip` holds the same files: unpack it into any folder you can write to and run `Poros.exe`.

> [!NOTE]
> - Poros needs 64-bit Windows 10 or 11 and is tested on Windows 11. It also needs the WebView2 Runtime, which Windows 11 has built in; without it Poros offers the download page.
> - Windows SmartScreen may warn about an unknown publisher. Download Poros from its GitHub releases. Poros verifies the network component signature. The app has no Windows Authenticode signature.
> - Local proxy and System work on Windows without administrator rights or a service. TUN requires a signed Poros network component. You can install it when you select TUN or in **Settings → Connection**. Windows requests administrator approval to install, update, or remove the service. The window and core run with your usual permissions. Only one user can use TUN at a time.

## What it does

On the first launch, choose the interface mode and startup options. On Windows, the second step also lets you register `poros://` links. You can change the mode from the menu and the startup options in Settings.

- **Simple mode:** subscriptions and servers with latency tests, routing presets with your own lists, an IP and DNS leak check.
- **Advanced mode:** your own groups and profiles, the profile editor, chains, routing rules, OpenVPN, OpenVPN|BY, OpenConnect, and WireGuard endpoints, DNS with FakeIP exceptions, WARP, settings for inbounds, TUN, protocols, network and security, connections, the log and traffic statistics.
- **Protocols:** VLESS with REALITY and XHTTP, VMess, Trojan, Shadowsocks and ShadowTLS, Hysteria and Hysteria2, TUIC, AnyTLS, WireGuard, Naive, SSH, Snell, SOCKS and HTTP, OpenVPN, OpenVPN|BY with the Belarusian BTLS, belt and bash, OpenConnect, MASQUE. Subscriptions come as links, base64, Clash YAML and sing-box or Xray JSON.
- **Kill switch.** In While connected mode, Poros blocks VPN traffic if the server connection drops or restarts. Direct routes in the preset keep working through Poros. This feature is experimental on macOS with TUN. When you start TUN, traffic may go directly to the network until the filters are active. On Windows, the service and a second process keep the TUN block active across core restarts while the window is open. To release the block, press **Stop**, quit Poros, or turn off the kill switch in Settings. If Poros cannot confirm that Windows released the block, press **Stop** again. Updates can proceed once Poros confirms that all its filters have been removed.
- **Connection modes.** Choose Local proxy, System, or TUN from the main window or tray. Local proxy only handles apps you configure to use the Poros address and port. TUN routes traffic through a virtual adapter. If a previous installation or backup has both System and TUN enabled, Poros keeps TUN and shows a notice.
- **TLS spoofing.** Poros preserves these settings and asks whether to connect once without spoofing or cancel. Regular TLS and SNI still work.
- **System.** Poros prepares the server connection before enabling the system proxy. Traffic may go directly to the network until the OS confirms the change. Only apps that honor the system proxy settings use this proxy.
- **Restore connection on startup.** Poros reconnects to the same server if the connection was active when you quit. It stays disconnected after you press Stop or on the first launch without a saved state. Minimizing to the tray keeps Poros running.
- **Tools:** OTP codes, QR codes, a speed test, Ctrl+K search, hotkeys, backups.
- **System:** a tray menu with the preset choice, start with Windows, `poros://` links, updates.

**WireGuard.** Poros imports each peer as a separate profile. When you select a profile as the main server, the routing preset determines which traffic it carries. Poros does not turn imported `AllowedIPs` into routes automatically. To send only selected traffic through a peer, open Routing → Endpoints, add a copy of the profile, and specify the networks or domains.

**VLESS.** Xray Multiplex has its own settings, separate from sing-box multiplexing. It is off by default. Importing an Xray configuration preserves explicit settings.

**OpenConnect.** For a direct connection to an F5 gateway with SAML, enable SAML in the profile. Check the gateway address and approve sign-in before TUN starts. Poros opens a private sign-in window and keeps session data out of the profile. Both the sign-in window and the core must trust the gateway certificate. On the first TUN connection, the “While connected” kill switch activates after sign-in. Traffic from other apps stays unblocked until then. Existing protection stays on and can prevent a new sign-in.

<table>
  <tr>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/wizard-1-mode-chromium-win32.png" alt="The first-run wizard"><br><sub>The first-run wizard</sub></td>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/adv-profiles-chromium-win32.png" alt="Profiles in advanced mode"><br><sub>Advanced mode</sub></td>
  </tr>
  <tr>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/adv-routing-chromium-win32.png" alt="Routing presets and rules"><br><sub>Routing presets and rules</sub></td>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/dialog-ip-chromium-win32.png" alt="The IP and DNS leak check"><br><sub>The IP and DNS leak check</sub></td>
  </tr>
</table>

<sub>The screenshots show the interface in Russian; it is in English too.</sub>

## Portable

Extract Poros to a writable folder. Poros keeps its data, including the WebView2 profile, in `config` next to `Poros.exe`. If the folder is read-only, Poros explains the problem and exits. Each Windows user can run one copy of Poros. Opening it again brings the running window back. If another user has TUN enabled, wait for them to disconnect before enabling TUN.

### Protecting and moving Windows profiles

**New Windows profiles are unencrypted by default.** Anyone with access to the folder can read server credentials, subscription links, keys and OTP secrets.

To encrypt profiles and settings, including names and addresses, go to **Settings → Backup → Set master password**. Enter it once per launch, including when Poros starts with Windows. Restarting the core within the same session does not prompt you again. A forgotten password cannot be recovered.

If a connection is active, choose **Stop and apply** to change protection. Stopping releases the kill switch, so traffic may go directly to the network. Cancel to keep the current connection and protection settings. Logs and traffic history are separate. Backups have their own password setting.

To move a profile to another Windows account or PC, exit Poros and copy the folder. The new account needs write access to the folder and the master password if you set one. Only one instance can use the same folder at a time.

Before upgrading, make a password-protected backup. If an earlier version protected credentials with Windows DPAPI, open the folder on the original PC under the original Windows account first. Poros asks you to choose between unencrypted storage and a master password before migrating those credentials. If Poros cannot read them, it leaves the data file unchanged. Earlier versions do not support the new format.

### Removing Poros

If you installed the network service, stop TUN and remove the service in **Settings → Connection** before deleting Poros. This affects all users of the PC. In **Settings → Help**, select **Remove traces** to review and remove entries for this copy. Windows may retain entries that require administrator rights. Back up any data you need before deleting the folder.

## Updates

Open **Settings → Help → What's new** to read the release notes for your installed version and earlier versions offline. If an update includes release notes, select **What's new** in the update banner to read them before installing.

Poros checks for releases at startup and every four hours and downloads a new version in the background. Before installing, press **Stop**, wait for the connection to close and select **Restart and update**. The kill switch is off during installation. Poros stays disconnected after the restart. In **Settings → Help** you can disable automatic checks or enable beta versions. Alpha builds are available only by manual download. A stable release supersedes every beta with the same base version. Clients older than 0.14.0 require a manual install to move to the first `-beta.N` release. To update by hand, unpack the new archive over the folder, or run the new self-extracting archive with the same folder: neither has a `config`, so your data stays.

If your old version uses the **Always** kill switch, switch to **While connected** and press **Stop** before updating. Otherwise, the old version may keep the network blocked for another minute after installation. On first launch, Poros converts any remaining **Always** setting to **While connected** and shows a one-time notice. Traffic is unblocked before connecting and after you stop.

## For providers

A subscription page can open Poros with the subscription in it. The link is `poros://addsub/` followed by the subscription URL, in base64url without padding or as it is:

```js
const base64url = (text) =>
  btoa(String.fromCharCode(...new TextEncoder().encode(text))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')

const link = 'poros://addsub/' + base64url(subscriptionUrl)
// or: 'poros://addsub/' + subscriptionUrl
```

Poros adds nothing on its own: the link opens the add dialog with the URL filled in, and a subscription that is already added is offered for an update. A name after `#` at the end of the URL (`https://example.com/sub#My%20VPN`, inside the base64 too) becomes the subscription's name for good and replaces the name the provider sends in `Profile-Title`. Without it, Poros shows the provider's name and follows its changes. Poros takes these links once the first-run wizard or **Settings → Start** turns them on.

## For developers

### Building

The [Desktop build](.github/workflows/desktop.yml) workflow runs on pushes to `dev` except changes limited to the READMEs and `e2e/`. It also supports manual runs once the workflow is on the default branch. Download `Poros-<platform>-<commit SHA>` from the run for up to three days. These test builds may differ from the published release. The workflow cannot publish releases.

| Platform | Package |
|---|---|
| `windows-amd64` | Portable ZIP, self-extracting EXE and `latest.json` |
| `linux-amd64` | Beta DEB for Ubuntu 24.04 x64 with GNOME |
| `darwin-amd64` | DMG for Intel Macs running macOS 13 Ventura or later |
| `darwin-arm64` | DMG for Apple Silicon Macs running macOS 13 Ventura or later |

macOS builds are experimental. On a Mac, use test data only. Automatic updates are unavailable on Linux and macOS. System proxy support targets GNOME with GSettings and dconf, and Wi-Fi and Ethernet services on macOS. macOS may ask for permission to change network settings. These settings affect applications that honor the system proxy. Restart Poros after a crash to restore the previous settings. The Mac app has an ad hoc signature and is not notarized. macOS may block it. Run `bash script/build_unix.sh` on a matching system with the tools and system libraries listed in the workflow to build the package and test communication with the bundled core.

The development build includes an optional network helper for TUN. Install the DEB on Linux or move Poros.app to `/Applications` on macOS. Enable TUN to review the prompt or manage the helper under Settings → Connection. Approve installation and network changes separately. On macOS, the helper stays active until you quit Poros after you first approve network changes. Stop removes the routes, temporary DNS and protection. While the helper is running, reconnecting or switching presets requires no additional password. The helper manages the interface, IPv4 and IPv6 routes and temporary DNS settings while the core runs as your account. Disconnect before updating or removing the helper. Remove it before uninstalling Poros.

Linux requires `pkexec`, an authentication agent, `iproute2`, `nftables`, `/dev/net/tun` and the systemd-resolved stub with `resolvectl`. Poros does not install these tools or replace your resolver. Use private tunnel subnets with a free peer address.

The macOS development build offers an experimental TUN Kill switch. Move Poros to `/Applications`, install or update the helper, then allow the PF state reset under Settings → Connection. This permission persists until revoked. Each new activation clears connection states for **all users and apps** and may interrupt calls, downloads and SSH. Traffic may leave directly while protection is activating. Poros waits for confirmation before starting the VPN. Without permission, running TUN without protection requires separate confirmation.

When the IP and DNS check is enabled, Poros asks the system resolver for random names. If bash.ws cannot identify DNS servers, Poros retries with ipleak.net. The service sees the exit IP and resolver addresses. The result remains unknown if there is insufficient information.

PF allows local devices except direct DNS on TCP and UDP ports 53 and 853. Apps under your account can reach the bootstrap DNS resolvers at 1.1.1.1 and 8.8.8.8 over TCP 443. During a connection they can also reach the first server and active endpoints directly, including backup OpenVPN addresses. Poros allows up to 32 exact combinations of IP address, port and protocol (TCP or UDP). If more are required, the connection will not start. Port hopping may fail. Direct TCP and UDP connections selected by the preset and direct DNS queries use dedicated Poros sockets for the duration of the session. If the helper stops, its recovery process removes the block and traffic may leave directly. Stop TUN and turn off Kill switch before revoking permission.

On Linux, the TUN kill switch uses a temporary nftables table. In While connected mode, the network helper keeps the block in place across reconnects and core crashes. Local devices remain accessible except for direct DNS on TCP and UDP ports 53 and 853. Disconnect TUN before switching modes. If the network helper stops, Linux removes the block and traffic may leave directly. Check the warning and reconnect to restore protection.

The development build stores the profile key in an unlocked Secret Service collection on Linux and in Keychain on macOS. Unlock the store before starting Poros. The first open migrates the key from the beta profile. Make a password-protected backup before upgrading. Do not reopen a migrated profile with an older build or copy the database by itself to another account. Use a password-protected backup for transfers. Copies retained in older data folders may still contain the original key.

Local Windows builds need the VS 2022 Build Tools C++ workload and the WebView2 Runtime, plus Go, Rust with the MSVC target and Node.js. The script uses the current environment by default. To use a single tools folder, put the tools under `go\go`, `gopath`, `rust` (with `rustup` and `cargo` inside) and `node`.

```powershell
script\build_windows.ps1 -Toolchain <folder>
```

The output goes to `deployment\windows-amd64`: `Poros.exe`, `PorosCore.exe`, `updater.exe` and `libcronet.dll`. A build without `POROS_VERSION` (`X.Y.Z`) has no version and does not update itself.

To reproduce the workflow in a clean checkout, put the tools and MinGW `windres.exe` on `PATH` and run the following in PowerShell 7. Packaging writes to `deployment\release` and requires no GitHub credentials. Verification checks the ZIP contents, size, SHA-256 and embedded copy in the EXE.

```powershell
script\release_windows.ps1 -PackageOnly
script\test_windows_package.ps1
```

#### Experimental Windows service package

For a local Windows x64 build with the optional TUN service, set `$publicKey` to the 64 hexadecimal digits of an Ed25519 public key and `$sequence` to a new positive, increasing package number. Keep the private key with the signer. Use the same checkout and tool versions for both steps.

```powershell
$build = @{ PackageOnly = $true; NetworkPublicKey = $publicKey; NetworkSequence = $sequence }
script\release_windows.ps1 @build
```

Check the four components and the build number in `deployment\windows-network\<sequence>\PorosNetwork.payload` before signing the exact binary payload with Ed25519. Return the raw 64-byte detached signature as `$signatureFile`. The build reads the original files again and verifies the signature before packaging.

```powershell
script\release_windows.ps1 @build -NetworkSignature $signatureFile
script\test_windows_package.ps1 -Path "deployment\windows-network\$sequence\release" -NetworkPublicKey $publicKey -NetworkSequence $sequence
```

The signature covers the service, its setup utility, PorosCore and libcronet. The ZIP also contains the app, updater, license and notices. Extracting it leaves the service uninstalled. This build uses a standard account for the app and core. Installing, updating or removing the service requires administrator approval. Test it on an isolated Windows system.

### Android check build

The Android 10+ debug APK (`dev.tergride.poros.check`) previews HTTPS subscriptions, server links, files, and QR codes from images before saving them. You can refresh subscriptions manually, choose a server and routing preset, and create or restore password-protected Poros backups. Restoring replaces the current groups and servers. Compatible routing presets are optional. Desktop settings and OTP codes stay in the backup.

By default, the VPN covers all apps in the Android user profile. In Apps you can include or exclude visible apps with a launcher. Changing this list reconnects the VPN. If a selected app disappears, fix the list before reconnecting. The selected preset determines which traffic goes through the server.

Use Protection to open Android VPN settings and check always-on VPN and system lockdown while the tunnel is running. Apps outside the VPN may lose network access under lockdown. Without a confirmed block, traffic can go directly during a reconnect.

Compatible sing-box profiles can connect over VLESS, VMess, Trojan, AnyTLS, Hysteria, Hysteria 2, and TUIC with TLS verification enabled. VLESS also supports REALITY through sing-box. Both Hysteria versions require a single port. Realm is unavailable. Shadowsocks supports AEAD and 2022 without plugins or ShadowTLS. TCP latency tests skip UDP-only transports. You can keep other profiles for transfer.

WireGuard imports each peer as a separate server. Choose a peer in the server list. Poros uses the selected routing preset and app list. Importing `AllowedIPs` does not change phone routes.

Automated fixtures are restricted to Poros. Poros checks example.com over the VPN when connecting and once a minute while connected. The on-demand IP and DNS check uses ipinfo.io. A successful response does not rule out leaks.

After `npm ci`, set `JAVA_HOME` to JDK 21, `ANDROID_HOME` to an SDK with platform 37.0 and Build Tools 37.0.0, and `NDK_HOME` to NDK 28.2.13676358. Use PowerShell 7 with Go, Cargo, Node.js and the JDK on PATH.

```powershell
rustup target add aarch64-linux-android armv7-linux-androideabi
pwsh -NoProfile -File ./script/build_android.ps1 -Abi arm64-v8a
pwsh -NoProfile -File ./script/build_android.ps1 -Abi armeabi-v7a
```

The first build initializes the Tauri Android project. Each run checks the debug signature and ZIP alignment before copying its APK to `deployment/android`. The Kotlin plugin and the JNI entry point live in `src-tauri/android` and `core/cmd/poros-mobile`.

### Commands

| Command | What it does |
|---|---|
| `npm run dev` | The interface alone in a browser at `http://127.0.0.1:1420`, with the shell stubbed out |
| `npm run tauri dev` | The app window with the interface reloading on every change |
| `npm run typecheck` | `vue-tsc` over the interface |
| `npm test` | Vitest |
| `npm run e2e` | Playwright in headless Chromium against the dev server |
| `cargo clippy --manifest-path src-tauri/Cargo.toml` | Lints the shell |

### Layout

| Folder | What is in it |
|---|---|
| `src` | The interface: Vue 3, TypeScript, Tailwind CSS, shadcn-vue components, fonts and images |
| `src-tauri` | The Tauri 2 shell in Rust: the window, the tray, the data folder, the bridge to the core |
| `core` | The Go core: subscriptions, links, the sing-box and Xray-core configurations, the connection, server tests, the kill switch guard, the updater and the self-extracting archive |
| `third_party` | Copies of Go modules with a change Poros needs, see its [README](third_party/README.md) |
| `e2e` | Playwright checks of the interface |
| `res` | Tray icons and the sing-box JSON schema |
| `script` | `build_windows.ps1` builds the portable folder, `build_unix.sh` packages Linux and macOS, `get_desktop_packages.ps1` verifies Actions artifacts, `release_windows.ps1` publishes the desktop release, `gen_schema.sh` regenerates `res/schema/sing-box.json` |

### The core and the app

`Poros.exe` starts `PorosCore.exe` from its own folder and talks to it over a named pipe it creates with a random name, one instance only. Both speak JSON-RPC 2.0, one message per line, and the core answers nothing before a hello carrying the token it got on its command line. The interface reaches the core only through the shell. The core's methods and events are the Go types in `core/engine/api.go`, and `go tool tygo generate` in `core` writes them to `src/platform/core-types.ts`, with the server model of `core/profile/profile.go` in `src/platform/profile-types.ts`. For `npm run tauri dev`, `POROS_CORE_PATH` points at a built `PorosCore.exe`.

### Releases

Use PowerShell 7.4 or newer and an authenticated GitHub CLI. `script\release_windows.ps1 -Toolchain <folder> -DesktopRun <run-id> -DryRun` verifies the four packages from a successful Desktop build for HEAD against GitHub's SHA-256 digests and the English and Russian notes in `CHANGELOG.md`. The version must match `src-tauri/Cargo.toml`. Without a run ID, `-DryRun` builds Windows locally.

For publication, omit `-DryRun`. Use a clean, synchronized `dev` with `-Alpha` for `X.Y.Z-alpha.N` or `-Beta` for `X.Y.Z-beta.N`. Build `X.Y.Z` separately from `main` for a stable release. The script uploads the Windows ZIP, EXE and `latest.json`, the Linux DEB and both Mac DMGs to a draft and verifies all six files before publication.

## License

© 2026-2027 Tergride. The Linux AppStream metadata file is available under CC0-1.0.

Project Poros is licensed under GPL-3.0: see [LICENSE](LICENSE).

The interface uses [Onest](https://github.com/googlefonts/onest), [Unbounded](https://github.com/googlefonts/unbounded) and [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) under the SIL Open Font License 1.1, and shows country flags with a subset of Noto Color Emoji (SIL Open Font License 1.1). The fonts and the license texts of the first three are in `src/assets/fonts`.

[`THIRD-PARTY-NOTICES.txt`](THIRD-PARTY-NOTICES.txt) lists the projects Poros includes, with their licenses. In a release archive it also lists every Rust crate, npm package and Go module of the build with its license file.
