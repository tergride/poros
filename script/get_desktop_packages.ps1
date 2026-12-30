#Requires -Version 7.4
# PowerShell 7.4 preserves native binary output when redirecting the artifact ZIP.
param(
    [Parameter(Mandatory)][ValidateRange(1, [long]::MaxValue)][long]$RunId,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{40}$')][string]$Commit,
    [Parameter(Mandatory)][string]$Version
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'windows_build_tools.ps1')
if ($Version -cnotmatch "\A$PorosVersionPattern\z") { throw 'Unexpected desktop package version.' }
$repository = 'tergride/poros'
$api = "repos/$repository/actions"
$run = gh api "$api/runs/$RunId" | ConvertFrom-Json
if ($LASTEXITCODE -or $run.conclusion -cne 'success' -or $run.head_sha -cne $Commit -or
    $run.head_repository.full_name -cne $repository -or $run.path -cne '.github/workflows/desktop.yml' -or
    $run.event -cnotin 'push', 'workflow_dispatch' -or $run.head_branch -cnotin 'dev', 'main') {
    throw "Expected a successful Desktop build of $repository at $Commit."
}
$artifacts = (gh api "$api/runs/$RunId/artifacts?per_page=100" | ConvertFrom-Json).artifacts
if ($LASTEXITCODE) { throw "Cannot list artifacts of run $RunId." }
$packages = [ordered]@{
    'windows-amd64' = @("Poros-$Version-windows-amd64.zip", "Poros-$Version-windows-amd64.exe", 'latest.json')
    'linux-amd64'   = @("Poros-$Version-linux-amd64.deb")
    'darwin-amd64'  = @("Poros-$Version-darwin-amd64.dmg")
    'darwin-arm64'  = @("Poros-$Version-darwin-arm64.dmg")
}
$out = Join-Path (Split-Path $PSScriptRoot -Parent) "deployment/actions/$($Commit.Substring(0,7))"
[void][IO.Directory]::CreateDirectory($out)
foreach ($platform in $packages.Keys) {
    $matchesFound = @($artifacts | Where-Object name -CEQ "Poros-$platform-$Commit")
    if ($matchesFound.Count -ne 1) { throw "Missing or ambiguous $platform artifact." }
    $item = $matchesFound[0]
    if ($item.expired -or $item.workflow_run.id -ne $RunId -or $item.workflow_run.head_sha -cne $Commit -or
        $item.digest -cnotmatch '^sha256:[a-f0-9]{64}$') { throw "Invalid $platform artifact metadata." }
    $archive = Join-Path $out "$platform-actions.zip"
    if (!(Test-Path -LiteralPath $archive) -or "sha256:$((Get-FileHash -LiteralPath $archive).Hash)" -ne $item.digest) {
        gh api "$api/artifacts/$($item.id)/zip" > $archive
        if ($LASTEXITCODE -or "sha256:$((Get-FileHash -LiteralPath $archive).Hash)" -ne $item.digest) {
            throw "Download or digest check failed for $platform."
        }
    }
    $zip = [IO.Compression.ZipFile]::OpenRead($archive)
    try {
        if ($zip.Entries.Count -ne $packages[$platform].Count) { throw "Unexpected files for $platform." }
        foreach ($name in $packages[$platform]) {
            $entry = $zip.GetEntry($name)
            if (!$entry -or $entry.Length -le 0 -or $entry.Length -gt 512MB) { throw "Missing or invalid $name." }
            $path = Join-Path $out $name
            if (!(Test-Path -LiteralPath $path)) { [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $path) }
            $stream = $entry.Open()
            try { $hash = (Get-FileHash -InputStream $stream).Hash }
            finally { $stream.Dispose() }
            if ((Get-FileHash -LiteralPath $path).Hash -ne $hash) { throw "Local file differs from the artifact: $name" }
        }
    } finally { $zip.Dispose() }
    Write-Host "Verified $platform at $Commit"
}
& (Join-Path $PSScriptRoot 'test_windows_package.ps1') -Path $out
$out
