#Requires -Version 7.0

$PorosVersionPattern = '(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-(?:alpha|beta)\.[1-9][0-9]*)?'

function Get-PorosReleaseBranch([string]$Version, [switch]$Alpha, [switch]$Beta) {
    if ($Version -cnotmatch "\A$PorosVersionPattern\z" -or
        [bool]$Alpha -ne $Version.Contains('-alpha.') -or [bool]$Beta -ne $Version.Contains('-beta.')) {
        throw 'Use -Alpha for X.Y.Z-alpha.N, -Beta for X.Y.Z-beta.N, and neither for X.Y.Z.'
    }
    if ($Alpha -or $Beta) { return 'dev' }
    'main'
}

function Set-PorosWindowsBuildTools([string]$Toolchain) {
    if (!$Toolchain) { return }
    $env:GOPATH = "$Toolchain\gopath"
    $env:GOCACHE = "$Toolchain\gocache"
    $env:RUSTUP_HOME = "$Toolchain\rust\rustup"
    $env:CARGO_HOME = "$Toolchain\rust\cargo"
    $env:npm_config_cache = "$Toolchain\npm-cache"
    $env:PATH = "$Toolchain\go\go\bin;$Toolchain\rust\cargo\bin;$Toolchain\node;$env:PATH"
}

function Get-PorosNetworkBuildPath([string]$PublicKey, [uint64]$Sequence) {
    if (!$PublicKey -and !$Sequence) { return }
    if ($PublicKey -cnotmatch '\A[0-9a-fA-F]{64}\z' -or $PublicKey -match '^0+$' -or !$Sequence) {
        throw 'Specify a hex Ed25519 public key and a positive network package sequence together.'
    }
    Join-Path (Split-Path $PSScriptRoot -Parent) "deployment\windows-network\$Sequence"
}

# The verifier is built from this checkout, never extracted from the package.
function Invoke-PorosNetworkManifest {
    param(
        [ValidateSet('prepare','attach','verify')][string]$Mode,
        [string]$Path, [string]$PublicKey, [uint64]$Sequence, [string]$File
    )
    if (!(Get-PorosNetworkBuildPath $PublicKey $Sequence)) { throw 'Missing network signing parameters.' }
    $arguments = @($Mode, $Path, "$Sequence")
    if ($File) { $arguments += $File }
    Push-Location (Join-Path $PSScriptRoot '..\core')
    try {
        go run -mod=readonly -tags poros_tun_service -ldflags "-X PorosCore/internal/tunpkg.PublicKey=$PublicKey" ./cmd/poros-network-manifest @arguments
        if ($LASTEXITCODE) { throw "Cannot $Mode the network package manifest." }
    } finally { Pop-Location }
}

# Resolve the three local Windows files without replacing any downloaded
# artifact. Their source receipt is separate from the service signature.
function Get-PorosDesktopFiles {
    param(
        [string]$Folder, [string[]]$Names, [string]$Commit, [string]$Version,
        [string]$Build, [string]$PublicKey, [uint64]$Sequence
    )
    $files = @{}
    foreach ($name in $Names) { $files[$name] = Join-Path $Folder $name }
    if (!$Build) {
        if ($PublicKey -or $Sequence) { throw 'Missing Windows build folder.' }
        return $files
    }
    if (!(Get-PorosNetworkBuildPath $PublicKey $Sequence)) { throw 'Missing Windows signing parameters.' }
    if ($Commit -cnotmatch '^[0-9a-f]{40}$' -or $Version -cnotmatch "\A$PorosVersionPattern\z" -or
        (Test-Path -LiteralPath (Join-Path $Build 'trial.sig'))) {
        throw 'Expected a signed release build for a specific commit and version.'
    }
    $receipt = Get-Content -LiteralPath (Join-Path $Build 'source.json') -Raw | ConvertFrom-Json -AsHashtable
    if ($receipt.commit -isnot [string] -or $receipt.commit -cne $Commit -or
        $receipt.files -isnot [Collections.IDictionary] -or $receipt.files.Count -ne 3) {
        throw 'The Windows package was not built from this commit.'
    }
    $windows = Join-Path $Build 'release'
    foreach ($name in "Poros-$Version-windows-amd64.zip","Poros-$Version-windows-amd64.exe",'latest.json') {
        $path = Join-Path $windows $name
        if (!$files.ContainsKey($name) -or $receipt.files[$name] -isnot [string] -or
            $receipt.files[$name] -notmatch '\A[0-9a-f]{64}\z' -or
            (Get-FileHash -LiteralPath $path).Hash -ne $receipt.files[$name]) {
            throw "Local Windows package changed after assembly: $name"
        }
        $files[$name] = $path
    }
    $null = & (Join-Path $PSScriptRoot 'test_windows_package.ps1') -Path $windows -NetworkPublicKey $PublicKey -NetworkSequence $Sequence
    return $files
}
