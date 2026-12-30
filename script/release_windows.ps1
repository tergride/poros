#Requires -Version 7.0
# Publishes verified Windows, Linux and macOS packages from the same commit. The Windows ZIP,
# self-extracting archive and latest.json keep the existing updater contract.
# The release stays a draft until all six files are verified, so no Poros ever sees a release it cannot
# install. A full release of a version that came out as a beta from the same commit makes that pre-release the latest
# release, without a new build.
#
#   script\release_windows.ps1          a full release from a clean main that origin/main holds
#   script\release_windows.ps1 -Alpha   a manual-only prerelease from dev
#   script\release_windows.ps1 -Beta    a pre-release from a clean dev that origin/dev holds; only Poros with beta
#                                       versions on finds it
#   script\release_windows.ps1 -DesktopRun ID -DryRun  checks the artifacts without publishing
#   script\release_windows.ps1 -DryRun  checks and builds Windows locally, publishes nothing
#   script\release_windows.ps1 -PackageOnly  builds Windows without checking or publishing releases
#
# With -DesktopRun, use -NetworkPublicKey and -NetworkSequence to select the
# already assembled local Windows release. Other targets still come from that run.
# For a local service trial, add -NetworkPublicKey and -NetworkSequence to -PackageOnly.
# Repeat the same command with -NetworkSignature FILE to package that exact build.
# -PackageOnly also works with the build tools and windres on PATH.
[CmdletBinding(DefaultParameterSetName = 'Release')]
param(
    [Parameter(ParameterSetName = 'Release')][switch]$DryRun,
    [Parameter(ParameterSetName = 'Release')][switch]$Alpha,
    [Parameter(ParameterSetName = 'Release')][switch]$Beta,
    [Parameter(ParameterSetName = 'Release')][long]$DesktopRun,
    [Parameter(Mandatory, ParameterSetName = 'Package')][switch]$PackageOnly,
    [string]$NetworkPublicKey,
    [uint64]$NetworkSequence,
    [Parameter(ParameterSetName = 'Package')][string]$NetworkSignature,
    [Parameter(Mandatory, ParameterSetName = 'Release')]
    [Parameter(ParameterSetName = 'Package')][string]$Toolchain
)

$ErrorActionPreference = 'Stop'
$repository = 'tergride/poros'
$root = Split-Path $PSScriptRoot -Parent
$deployment = Join-Path $root 'deployment\windows-amd64'
$output = Join-Path $root 'deployment\release'
. (Join-Path $PSScriptRoot 'windows_build_tools.ps1')
$network = Get-PorosNetworkBuildPath $NetworkPublicKey $NetworkSequence
if (!$network -and ($PSBoundParameters.ContainsKey('NetworkPublicKey') -or $PSBoundParameters.ContainsKey('NetworkSequence'))) {
    throw 'Missing Windows signing parameters.'
}
if ($NetworkSignature) {
    if (!$network -or !$PackageOnly) { throw 'A network signature requires a local network package build.' }
    $NetworkSignature = (Resolve-Path -LiteralPath $NetworkSignature).ProviderPath
}
if ($network -and !$PackageOnly) {
    if ($DesktopRun -le 0) { throw 'A signed release requires a Desktop build ID.' }
    Set-PorosWindowsBuildTools $Toolchain
} elseif ($network) {
    $deployment = Join-Path $network 'windows-amd64'
    $output = Join-Path $network 'release'
}
# The archive is flat: the program, its license and the notices; the data folder is never in it.
$programFiles = 'Poros.exe', 'PorosCore.exe', 'updater.exe', 'libcronet.dll'
if ($network) { $programFiles += 'PorosNetwork.exe', 'PorosNetworkSetup.exe', 'PorosNetwork.manifest' }
$licenseFile = '^(licen[cs]e|copying|notice|unlicense|(tailscale|wireguard)-license$)'
# The license texts in the first part of THIRD-PARTY-NOTICES.txt, for a package without a license file of its own.
$licenseTexts = @{
    'MIT'          = 'MIT License'
    'BSD-3-Clause' = 'BSD 3-Clause License'
    'ISC'          = 'ISC License'
    'Apache-2.0'   = 'Apache License 2.0'
    'MPL-2.0'      = 'Mozilla Public License 2.0'
    'OFL-1.1'      = 'SIL Open Font License 1.1'
}

function Write-Utf8([string]$Path, [string]$Text) {
    [IO.File]::WriteAllText($Path, ($Text -replace "`r`n", "`n"), [Text.UTF8Encoding]::new($false))
}

function Assert-Exit([string]$What) {
    if ($LASTEXITCODE) { throw "$What failed with exit code $LASTEXITCODE" }
}

# A package built into the release: its name with the version, its license files and its license expression.
function New-Package([string]$Name, [string]$Folder, [string]$License, [string[]]$More = @()) {
    $files = @(Get-ChildItem $Folder -File -ErrorAction Ignore | Where-Object Name -Match $licenseFile |
            ForEach-Object FullName) + @($More | Where-Object { $_ } | ForEach-Object { [IO.Path]::GetFullPath($_) })
    [pscustomobject]@{ Name = $Name; Files = @($files | Sort-Object -Unique); License = $License }
}

function Get-RustCrates {
    $manifest = Join-Path $root 'src-tauri\Cargo.toml'
    # Normal dependencies only: build scripts and macros run at build time, tests not at all.
    $built = [Collections.Generic.HashSet[string]]::new([string[]]@(
            cargo tree --manifest-path $manifest --locked -e normal --target x86_64-pc-windows-msvc --prefix none -f '{p}' |
                ForEach-Object { ($_ -split ' ')[0, 1] -join ' ' }))
    Assert-Exit 'cargo tree'
    $metadata = cargo metadata --manifest-path $manifest --locked --format-version 1 --filter-platform x86_64-pc-windows-msvc |
        ConvertFrom-Json -Depth 64
    Assert-Exit 'cargo metadata'
    foreach ($crate in $metadata.packages) {
        # A crate without a source is Poros itself.
        if (-not $crate.source -or -not $built.Contains("$($crate.name) v$($crate.version)")) { continue }
        $folder = Split-Path $crate.manifest_path
        $more = if ($crate.license_file) { Join-Path $folder $crate.license_file }
        New-Package "$($crate.name) $($crate.version)" $folder $crate.license $more
    }
}

function Get-NpmPackages {
    Push-Location $root
    try {
        $folders = npm ls --omit=dev --all --parseable
        Assert-Exit 'npm ls (node_modules has to match package-lock.json: npm ci)'
    }
    finally {
        Pop-Location
    }
    # The first folder is Poros itself.
    foreach ($folder in $folders | Select-Object -Skip 1 | Sort-Object -Unique) {
        $package = Get-Content (Join-Path $folder 'package.json') -Raw -Encoding utf8 | ConvertFrom-Json
        $license = $package.license
        if ($license -and $license -isnot [string]) { $license = $license.type }
        New-Package "$($package.name) $($package.version)" $folder $license
    }
}

function Get-GoModules([string[]]$Binaries) {
    $cache = go env GOMODCACHE
    # The module cache spells an upper-case letter as '!' and its lower case.
    $cached = { param($path, $version) Join-Path $cache ([regex]::Replace("$path@$version", '[A-Z]', { '!' + $args[0].Value.ToLowerInvariant() })) }
    $modules = [ordered]@{}
    foreach ($binary in $Binaries) {
        $required = $null
        foreach ($entry in go version -m $binary) {
            $fields = $entry.Trim() -split '\s+'
            if ($fields[0] -eq 'dep') {
                $required = "$($fields[1]) $($fields[2])"
                $modules[$required] = @{ Name = $required; Folder = & $cached $fields[1] $fields[2] }
            }
            # A replacement follows the module it replaces: a folder of this repository or another module.
            elseif ($fields[0] -eq '=>' -and $required) {
                if ($fields[1].StartsWith('.')) {
                    $folder = [IO.Path]::GetFullPath((Join-Path $root "core\$($fields[1])"))
                    $copy = [IO.Path]::GetRelativePath($root, $folder) -replace '\\', '/'
                    $modules[$required] = @{ Name = "$required, built from the copy in $copy"; Folder = $folder }
                }
                else {
                    $modules[$required] = @{ Name = "$required => $($fields[1]) $($fields[2])"; Folder = & $cached $fields[1] $fields[2] }
                }
            }
        }
        Assert-Exit "go version -m $(Split-Path $binary -Leaf)"
    }
    foreach ($module in $modules.Values) { New-Package $module.Name $module.Folder '' }
}

# Appends one part of the list: each license text once, under the packages it belongs to.
function Add-Packages([Text.StringBuilder]$Text, [string]$Title, [object[]]$Packages) {
    if (-not $Packages) { throw "no packages found for: $Title" }
    $texts = [Collections.Specialized.OrderedDictionary]::new([StringComparer]::Ordinal)
    $borrowed = [Collections.Generic.List[string]]::new()
    foreach ($package in $Packages | Sort-Object Name) {
        foreach ($file in $package.Files) {
            $body = ((Get-Content $file -Raw -Encoding utf8) -replace "`r`n", "`n").Trim()
            if (-not $texts.Contains($body)) { $texts[$body] = [Collections.Generic.List[string]]::new() }
            $texts[$body].Add("$($package.Name), $(Split-Path $file -Leaf)")
        }
        if ($package.Files) { continue }
        $ids = @([regex]::Matches([string]$package.License, '[\w.+-]+').Value | Where-Object { $_ -and $_ -notin 'AND', 'OR', 'WITH' })
        $known = @($ids | Where-Object { $licenseTexts.Contains($_) })
        # Under "A OR B" one text is enough, under "A AND B" every one is needed.
        $enough = if ($package.License -match '\bAND\b') { $known -and $known.Count -eq $ids.Count } else { $known }
        if (-not $enough) {
            throw "$($package.Name) has no license file, and THIRD-PARTY-NOTICES.txt has no text of its license '$($package.License)'"
        }
        $used = if ($package.License -match '\bAND\b') { $known } else { $known[0] }
        $borrowed.Add("    $($package.Name): $($package.License), $(($used | ForEach-Object { $licenseTexts[$_] }) -join ' and ')")
    }
    $rule = '=' * 78
    $line = '-' * 78
    [void]$Text.Append("`n`n`n$rule`n$Title`n$rule`n")
    if ($borrowed.Count) {
        [void]$Text.Append("`nWithout a license file of their own, under the texts in the first part of this file:`n`n")
        [void]$Text.Append(($borrowed -join "`n") + "`n")
    }
    foreach ($body in $texts.Keys) {
        [void]$Text.Append("`n$line`n$($texts[$body] -join "`n")`n$line`n`n$body`n")
    }
}

# THIRD-PARTY-NOTICES.txt with the Rust crates, npm packages and Go modules of this build appended, those of the
# program of the self-extracting archive too. Uses the tools that build_windows.ps1 put on PATH.
function Write-Notices([string]$Path, [string]$Setup) {
    $text = [Text.StringBuilder]::new()
    [void]$text.Append(((Get-Content (Join-Path $root 'THIRD-PARTY-NOTICES.txt') -Raw -Encoding utf8) -replace "`r`n", "`n").TrimEnd())
    Add-Packages $text 'Rust crates in Poros.exe' @(Get-RustCrates)
    Add-Packages $text 'npm packages of the interface in Poros.exe, with the dependencies of their build tools' @(Get-NpmPackages)
    $goFiles = @($programFiles | Where-Object { $_ -like '*.exe' -and $_ -ne 'Poros.exe' })
    $binaries = @($goFiles | ForEach-Object { Join-Path $deployment $_ }) + $Setup
    Add-Packages $text "Go modules in $($goFiles -join ', ') and the self-extracting archive" @(Get-GoModules $binaries)
    Write-Utf8 $Path $text.ToString()
}

# The program of the self-extracting archive, core/cmd/setup, with the icon, the version and the manifest of its
# setup.rc. The release archive goes after it later.
function Build-Setup([string]$Path) {
    $package = Join-Path $root 'core\cmd\setup'
    $resources = Join-Path $package 'rsrc_windows_amd64.syso'
    $numbers = ((($version -split '-', 2)[0] -split '\.') + '0') -join ','
    Push-Location $package
    try {
        $windres = if ($Toolchain) { Join-Path $Toolchain 'mingw64\bin\windres.exe' } else { 'windres.exe' }
        & $windres '-O' 'coff' '-I' (Join-Path $root 'src-tauri\icons') `
            "-DPOROS_VERSION=$version" "-DPOROS_VERSION_NUMBERS=$numbers" '-i' 'setup.rc' '-o' $resources
        Assert-Exit 'windres'
        go build -o $Path -trimpath -ldflags "-w -s -H=windowsgui -X main.version=$version" .
        Assert-Exit 'go build of the self-extracting archive'
    }
    finally {
        Remove-Item $resources -ErrorAction Ignore
        Pop-Location
    }
}

# The self-extracting archive: the program, the archive and a trailer that it reads at the end of its own file, the
# size of the archive as eight bytes little-endian and the mark PorosSFX.
function Join-Setup([string]$Program, [string]$Archive, [string]$Path) {
    $target = [IO.File]::Create($Path)
    try {
        foreach ($part in $Program, $Archive) {
            $source = [IO.File]::OpenRead($part)
            try { $source.CopyTo($target) } finally { $source.Dispose() }
        }
        [byte[]]$trailer = [BitConverter]::GetBytes([long](Get-Item $Archive).Length) + [Text.Encoding]::ASCII.GetBytes('PorosSFX')
        $target.Write($trailer, 0, $trailer.Length)
    }
    finally {
        $target.Dispose()
    }
}

Set-Location $root

$changelog = (Get-Content CHANGELOG.md -Raw -Encoding utf8) -replace "`r`n", "`n"
$section = [regex]::Match($changelog, ('(?ms)^## (' + $PorosVersionPattern + ')(?:[ \t][^\n]*)?\n(.*?)(?=^## |\z)'))
if (-not $section.Success) { throw 'CHANGELOG.md has no version section: add "## <version>" first.' }
$version = $section.Groups[1].Value
$notes = $section.Groups[2].Value.Trim()
$releaseNotes = [ordered]@{}
foreach ($language in 'ru', 'en') {
    $releaseNotes[$language] = [regex]::Match($notes, "(?s)<!-- $language -->(.*?)(?=<!-- \w+ -->|\z)").Groups[1].Value.Trim()
    if (-not $releaseNotes[$language]) {
        throw "CHANGELOG.md: $version needs a <!-- $language --> part."
    }
}
$tag = "v$version"
# The file properties of Poros.exe come from the crate's version.
$crateVersion = [regex]::Match((Get-Content src-tauri\Cargo.toml -Raw), '(?m)^version = "([^"]+)"').Groups[1].Value
if ($crateVersion -ne $version) { throw "src-tauri/Cargo.toml has version $crateVersion, CHANGELOG.md has ${version}: make them the same." }

$assetNames = @(
    "Poros-$version-windows-amd64.zip", "Poros-$version-windows-amd64.exe", 'latest.json',
    "Poros-$version-linux-amd64.deb", "Poros-$version-darwin-amd64.dmg", "Poros-$version-darwin-arm64.dmg"
)

function Assert-DesktopAssets($Release, [hashtable]$Hashes) {
    if ($Release.assets.Count -ne $assetNames.Count) { throw "Unexpected number of release files for $tag." }
    foreach ($name in $assetNames) {
        $asset = @($Release.assets | Where-Object name -CEQ $name)
        if ($asset.Count -ne 1 -or $asset[0].state -ne 'uploaded' -or $asset[0].size -le 0) {
            throw "Missing or incomplete release file: $name"
        }
        if ($Hashes -and $asset[0].digest -ne "sha256:$($Hashes[$name])") {
            throw "GitHub digest does not match $name. The release is still a draft."
        }
    }
}

if (-not $PackageOnly) {
    $branch = Get-PorosReleaseBranch $version -Alpha:$Alpha -Beta:$Beta
    $prerelease = $Alpha -or $Beta
    $problems = @()
    if ((git rev-parse --abbrev-ref HEAD) -ne $branch) { $problems += "Release $version must be built from $branch" }
    $status = git status --porcelain
    if ($status) { $problems += 'the working tree has changes' }
    git fetch origin $branch --quiet
    Assert-Exit 'git fetch'
    $head = git rev-parse HEAD
    if ($head -ne (git rev-parse "origin/$branch")) { $problems += "HEAD is not what origin/$branch holds" }
    if ($problems -and -not $DryRun) { throw ($problems -join '; ') }
    $problems | ForEach-Object { Write-Warning "$_; going on because of -DryRun." }

    gh auth status *> $null
    if ($LASTEXITCODE) { throw 'gh is not signed in to GitHub: run gh auth login.' }
    $released = gh release view $tag --repo $repository --json isDraft,isPrerelease,assets 2> $null
    if (-not $LASTEXITCODE) {
        $released = $released | ConvertFrom-Json
        if ($released.isDraft) { throw "$repository has a draft of ${tag}: delete it on GitHub and run again." }
        if ($prerelease -or -not $released.isPrerelease) { throw "$repository already has the release ${tag}: add a newer section to CHANGELOG.md." }
        # The tag of a GitHub release is lightweight; a peeled line comes only with an annotated one.
        $refs = git ls-remote origin "refs/tags/$tag" "refs/tags/$tag^{}"
        Assert-Exit 'git ls-remote'
        $built = (@($refs) | Sort-Object { $_ -notmatch '\^\{\}$' } | Select-Object -First 1) -split '\s+' | Select-Object -First 1
        if ($built -ne $head) {
            throw "the beta $tag was built from $built, and main is at ${head}: add a newer section to CHANGELOG.md for a full release."
        }
        if ($network) { throw 'Promote the existing beta without selecting a new Windows package.' }
        Assert-DesktopAssets $released
        if ($DryRun) {
            "the beta $tag would become the latest full release (-DryRun)"
            return
        }
        gh release edit $tag --repo $repository --prerelease=false --latest
        if ($LASTEXITCODE) { throw "the beta $tag did not become a full release; change it on GitHub." }
        "the beta $tag is now the latest release: https://github.com/$repository/releases/tag/$tag"
        return
    }
    git ls-remote --exit-code --tags origin "refs/tags/$tag" *> $null
    if (-not $LASTEXITCODE) { throw "origin already has the tag $tag without a release: delete it or take a newer version." }
    if ($LASTEXITCODE -ne 2) { throw "the tags of origin could not be read: git ls-remote exited with $LASTEXITCODE" }
}

if (!$PackageOnly -and ($DesktopRun -or !$DryRun)) {
    if (!$DesktopRun) {
        $runs = gh run list --repo $repository --commit $head --status success --json databaseId,name | ConvertFrom-Json
        Assert-Exit 'gh run list'
        $DesktopRun = ($runs | Where-Object name -CEQ 'Desktop build' | Select-Object -First 1).databaseId
        if (!$DesktopRun) { throw "No successful Desktop build for $head." }
    }
    $folder = & (Join-Path $PSScriptRoot 'get_desktop_packages.ps1') -RunId $DesktopRun -Commit $head -Version $version
    $files = Get-PorosDesktopFiles -Folder $folder -Names $assetNames -Commit $head -Version $version `
        -Build $network -PublicKey $NetworkPublicKey -Sequence $NetworkSequence
    $feed = Get-Content -LiteralPath $files['latest.json'] -Raw | ConvertFrom-Json
    if ($feed.version -cne $version -or $feed.notes.ru -cne $releaseNotes.ru -or $feed.notes.en -cne $releaseNotes.en) {
        throw 'The selected Windows feed does not match CHANGELOG.md.'
    }
    $hashes = @{}
    foreach ($name in $assetNames) { $hashes[$name] = (Get-FileHash -LiteralPath $files[$name]).Hash }
    if ($DryRun) {
        Write-Host "Verified $tag for all desktop targets at $head"
        if ($network) { Write-Host "Windows network package $NetworkSequence verified" }
        return
    }
    git fetch origin $branch --quiet
    Assert-Exit 'git fetch before publication'
    if ((git rev-parse HEAD) -ne $head -or (git rev-parse "origin/$branch") -ne $head -or
        (git rev-parse --abbrev-ref HEAD) -ne $branch -or (git status --porcelain)) {
        throw 'The checkout or the remote branch changed during verification.'
    }
    $notesPath = Join-Path $folder 'notes.md'
    Write-Utf8 $notesPath "$notes`n"
    $paths = $assetNames | ForEach-Object { $files[$_] }
    $create = 'release', 'create', $tag, '--repo', $repository, '--target', $head, '--title', "Poros $version",
    '--notes-file', $notesPath, '--draft'
    if ($prerelease) { $create += '--prerelease' }
    gh @create @paths
    if ($LASTEXITCODE) { throw "Cannot create $tag. Check GitHub for a partial draft." }
    $draft = gh release view $tag --repo $repository --json isDraft,isPrerelease,targetCommitish,assets | ConvertFrom-Json
    if ($LASTEXITCODE -or !$draft.isDraft -or $draft.isPrerelease -ne $prerelease -or $draft.targetCommitish -ne $head) {
        throw "Cannot verify the draft of $tag. Check its target and release channel on GitHub."
    }
    Assert-DesktopAssets $draft $hashes
    $publish = 'release', 'edit', $tag, '--repo', $repository, '--draft=false'
    if (-not $prerelease) { $publish += '--latest' }
    gh @publish
    if ($LASTEXITCODE) { throw "The draft of $tag was uploaded. Check its publication status on GitHub." }
    "published https://github.com/$repository/releases/tag/$tag"
    return
}

if ($NetworkSignature) {
    Set-PorosWindowsBuildTools $Toolchain
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    $receipt = Get-Content -LiteralPath (Join-Path $network 'build.json') -Raw | ConvertFrom-Json
    if ($receipt.version -cne $version -or $receipt.publicKey -ne $NetworkPublicKey -or
        $receipt.app -ne (Get-FileHash -LiteralPath (Join-Path $deployment 'Poros.exe')).Hash -or
        $receipt.updater -ne (Get-FileHash -LiteralPath (Join-Path $deployment 'updater.exe')).Hash) {
        throw 'The Windows build or the network signing key changed. Use the original build.'
    }
    Invoke-PorosNetworkManifest attach $deployment $NetworkPublicKey $NetworkSequence $NetworkSignature
} else {
    $env:POROS_VERSION = $version
    try {
        & (Join-Path $PSScriptRoot 'build_windows.ps1') -Toolchain $Toolchain -NetworkPublicKey $NetworkPublicKey -NetworkSequence $NetworkSequence
    } finally { Remove-Item Env:POROS_VERSION -ErrorAction Ignore }
    if ($network) { return }
}
Set-Location $root
if (-not $PackageOnly -and ((git status --porcelain) -join "`n") -ne ($status -join "`n")) {
    $message = 'the build changed files of the repository: see git status'
    if (-not $DryRun) { throw $message }
    Write-Warning "$message; going on because of -DryRun."
}

if ($network) {
    if (Test-Path -LiteralPath $output) { throw 'A package for this network build already exists.' }
    $finalOutput = $output
    $output = Join-Path $network ('.package-' + [guid]::NewGuid().ToString('N'))
} elseif (Test-Path $output) {
    Remove-Item -Recurse -Force $output
}
New-Item -ItemType Directory -Path $output | Out-Null
$setupProgram = Join-Path $output 'setup-program.exe'
Build-Setup $setupProgram
$notices = Join-Path $output 'THIRD-PARTY-NOTICES.txt'
Write-Notices $notices $setupProgram
$file = "Poros-$version-windows-amd64.zip"
$archive = Join-Path $output $file
$files = @($programFiles | ForEach-Object { Join-Path $deployment $_ }) + (Join-Path $root 'LICENSE') + $notices
Compress-Archive -Path $files -DestinationPath $archive
$setup = Join-Path $output "Poros-$version-windows-amd64.exe"
Join-Setup $setupProgram $archive $setup
Remove-Item $setupProgram
$info = (Get-Item -LiteralPath $setup).VersionInfo
if ($info.ProductVersion -cne $version -or $info.FileDescription -cne 'Poros Setup' -or
    $info.CompanyName -cne 'Tergride' -or $info.OriginalFilename -cne (Split-Path $setup -Leaf)) {
    throw 'Unexpected metadata in the Windows setup program.'
}

$feed = [ordered]@{
    version = $version
    file    = $file
    size    = (Get-Item $archive).Length
    sha256  = (Get-FileHash $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    notes   = $releaseNotes
}
$feedPath = Join-Path $output 'latest.json'
Write-Utf8 $feedPath (($feed | ConvertTo-Json) + "`n")
if ($network) {
    & (Join-Path $PSScriptRoot 'test_windows_package.ps1') -Path $output -NetworkPublicKey $NetworkPublicKey -NetworkSequence $NetworkSequence
    $base = (Resolve-Path -LiteralPath $network).ProviderPath
    if ([IO.Path]::GetDirectoryName((Resolve-Path -LiteralPath $output).ProviderPath) -ne $base -or
        [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($finalOutput)) -ne $base) {
        throw 'Unexpected network package output path.'
    }
    [IO.Directory]::Move($output, $finalOutput)
    $archive = Join-Path $finalOutput $file
    $setup = [IO.Path]::ChangeExtension($archive, 'exe')
    $feedPath = Join-Path $finalOutput 'latest.json'
}

"$tag is built and not published:`n  $archive`n  $setup`n  $feedPath"
