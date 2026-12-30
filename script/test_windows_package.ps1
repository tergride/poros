#Requires -Version 7.0
# Check the three files together without running the installer.
param(
    [string]$Path = (Join-Path $PSScriptRoot '..\deployment\release'),
    [string]$NetworkPublicKey,
    [uint64]$NetworkSequence
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'windows_build_tools.ps1')
$network = Get-PorosNetworkBuildPath $NetworkPublicKey $NetworkSequence
$feed = Get-Content -LiteralPath (Join-Path $Path 'latest.json') -Raw -Encoding utf8 | ConvertFrom-Json
if ($feed.version -isnot [string] -or $feed.version -cnotmatch "\A$PorosVersionPattern\z" -or $feed.file -cne "Poros-$($feed.version)-windows-amd64.zip") {
    throw 'Unexpected Windows version or archive name in latest.json.'
}
if (-not $feed.notes.ru -or -not $feed.notes.en) { throw 'Missing release notes in latest.json.' }

$archive = Get-Item -LiteralPath (Join-Path $Path $feed.file)
if ($archive.Length -ne $feed.size -or $feed.sha256 -cnotmatch '^[0-9a-f]{64}$' -or
    (Get-FileHash -LiteralPath $archive.FullName -Algorithm SHA256).Hash -ne $feed.sha256) {
    throw 'The ZIP size or SHA-256 does not match latest.json.'
}
$zip = [IO.Compression.ZipFile]::OpenRead($archive.FullName)
try {
    if ($network) {
        Invoke-PorosNetworkManifest verify $archive.FullName $NetworkPublicKey $NetworkSequence
    } else {
        $files = 'Poros.exe', 'PorosCore.exe', 'updater.exe', 'libcronet.dll', 'LICENSE', 'THIRD-PARTY-NOTICES.txt'
        if ($zip.Entries.Count -ne $files.Count) { throw 'Unexpected number of files in the ZIP.' }
        foreach ($file in $files) {
            if ($zip.GetEntry($file).Length -le 0) { throw "Missing or empty file in the ZIP: $file" }
        }
    }
}
finally {
    $zip.Dispose()
}

# core/cmd/setup reads the ZIP length and the PorosSFX marker from the last 16 bytes.
$setup = [IO.File]::OpenRead([IO.Path]::ChangeExtension($archive.FullName, 'exe'))
$reader = [IO.BinaryReader]::new($setup)
try {
    $setup.Position = $setup.Length - 16
    $size = $reader.ReadInt64()
    if ($size -ne $archive.Length -or $setup.Length -le $size + 16 -or
        [Text.Encoding]::ASCII.GetString($reader.ReadBytes(8)) -cne 'PorosSFX') {
        throw 'Invalid self-extracting archive trailer.'
    }
    $setup.Position = $setup.Length - 16 - $size
    $embedded = [IO.MemoryStream]::new($reader.ReadBytes($size))
    try {
        if ((Get-FileHash -InputStream $embedded -Algorithm SHA256).Hash -ne $feed.sha256) {
            throw 'The installer contains a different ZIP.'
        }
    }
    finally {
        $embedded.Dispose()
    }
}
finally {
    $reader.Dispose()
}
Write-Host "Verified $($archive.Name), its self-extracting archive and latest.json."
