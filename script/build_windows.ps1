#Requires -Version 7.0
# Builds the portable Windows folder using the current environment or a tools folder.
param(
    [string]$Toolchain
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$out = Join-Path $root 'deployment\windows-amd64'

if ($Toolchain) {
    $env:GOPATH = "$Toolchain\gopath"
    $env:GOCACHE = "$Toolchain\gocache"
    $env:RUSTUP_HOME = "$Toolchain\rust\rustup"
    $env:CARGO_HOME = "$Toolchain\rust\cargo"
    $env:npm_config_cache = "$Toolchain\npm-cache"
    $env:PATH = "$Toolchain\go\go\bin;$Toolchain\rust\cargo\bin;$Toolchain\node;$env:PATH"
}

function Invoke-Step([string]$name, [scriptblock]$step) {
    Write-Host "== $name"
    & $step
    if ($LASTEXITCODE -ne 0) { throw "$name failed with exit code $LASTEXITCODE" }
}

if (Test-Path $out) { Remove-Item -Recurse -Force $out }
New-Item -ItemType Directory -Force $out | Out-Null

$tags = 'with_quic,with_wireguard,with_utls,with_dhcp,with_openvpn,with_openconnect,badlinkname,tfogo_checklinkname0,with_purego,with_naive_outbound'
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
$version = [regex]::Match((Get-Content (Join-Path $root 'src-tauri\Cargo.toml') -Raw), '(?m)^version = "(\d+\.\d+\.\d+)"').Groups[1].Value
if (-not $version) { throw 'Expected a numeric Poros version in Cargo.toml.' }
$numbers = (($version -split '\.') + '0') -join ','
$windres = if ($Toolchain) { Join-Path $Toolchain 'mingw64\bin\windres.exe' } else { 'windres.exe' }

function Build-Component([string]$Name, [string]$Package, [string]$Define, [string]$Flags) {
    $resource = Join-Path $Package 'poros_windows_amd64.syso'
    if (Test-Path -LiteralPath $resource) { throw "Resource file already exists: $resource" }
    try {
        Invoke-Step "$Name resources" {
            & $windres '-O' 'coff' '-I' (Join-Path $root 'src-tauri\icons') "-D$Define" `
                "-DPOROS_VERSION=$version" "-DPOROS_VERSION_NUMBERS=$numbers" '-i' 'version.rc' '-o' $resource
        }
        Invoke-Step $Name { go build -o "$out\$Name.exe" -trimpath -ldflags $Flags -tags $tags $Package }
    }
    finally {
        Remove-Item -LiteralPath $resource -ErrorAction Ignore
    }
}

Push-Location (Join-Path $root 'core')
try {
    # The interface is built from these types: a change to core/engine/api.go reaches it here.
    Invoke-Step 'types' { go tool tygo generate }
    $cronet = 'github.com/sagernet/cronet-go/lib/windows_amd64'
    Invoke-Step 'cronet' { go mod download $cronet }
    Copy-Item (Join-Path (go list -m -f '{{.Dir}}' $cronet) 'libcronet.dll') $out
    $singbox = go list -m -f '{{.Version}}' github.com/sagernet/sing-box
    # A windows program, not a console one: the sign-in task and the entry that gives the proxy back at sign-in start
    # the core in the user's session, where a console would stand on the desktop.
    $ldflags = "-w -s -H=windowsgui -X 'github.com/sagernet/sing-box/constant.Version=$singbox' -X 'internal/godebug.defaultGODEBUG=multipathtcp=0' -checklinkname=0"
    Build-Component 'PorosCore' '.' 'POROS_CORE' $ldflags
    Build-Component 'updater' './cmd/updater' 'POROS_UPDATER' '-w -s -H=windowsgui'
}
finally {
    Pop-Location
}

Push-Location $root
try {
    if (-not (Test-Path 'node_modules')) { Invoke-Step 'npm ci' { npm ci } }
    Invoke-Step 'app' { npx tauri build --no-bundle }
    Copy-Item 'src-tauri\target\release\Poros.exe' $out
    foreach ($exe in 'Poros', 'PorosCore', 'updater') {
        $info = (Get-Item "$out\$exe.exe").VersionInfo
        $description = @{ Poros = 'Poros'; PorosCore = 'Poros Core'; updater = 'Poros Updater' }[$exe]
        if ($info.FileVersion -cne $version -or $info.ProductVersion -cne $version -or
            $info.CompanyName -cne 'Tergride' -or $info.ProductName -cne 'Poros' -or
            $info.FileDescription -cne $description -or $info.LegalCopyright -cne '© 2026 Tergride') {
            throw "Unexpected metadata in $exe.exe"
        }
    }
}
finally {
    Pop-Location
}

Write-Host "== done: $out"
Get-ChildItem $out | Select-Object Name, Length | Format-Table -AutoSize
