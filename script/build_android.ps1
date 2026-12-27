#Requires -Version 7.0
# Build the Android check APK without requiring permission to create symbolic links.
param(
    [ValidateSet('arm64-v8a', 'armeabi-v7a', 'x86_64')]
    [string]$Abi = 'arm64-v8a'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$tauri = Join-Path $root 'src-tauri'
$project = Join-Path $tauri 'gen/android'
$target = @{
    'arm64-v8a' = @('aarch64-linux-android', 'aarch64-linux-android')
    'armeabi-v7a' = @('armv7-linux-androideabi', 'armv7a-linux-androideabi')
    'x86_64' = @('x86_64-linux-android', 'x86_64-linux-android')
}
$rust, $clang = $target[$Abi]
$hostTag = if ($IsWindows) { 'windows-x86_64' } elseif ($IsMacOS) { 'darwin-x86_64' } else { 'linux-x86_64' }
$tools = Join-Path $env:NDK_HOME "toolchains/llvm/prebuilt/$hostTag/bin"
$extension = if ($IsWindows) { '.cmd' } else { '' }
$linker = Join-Path $tools "${clang}29-clang$extension"
if (!(Test-Path -LiteralPath $linker)) { throw "Missing NDK compiler: $linker" }

function Invoke-AndroidStep([scriptblock]$Command) {
    & $Command
    if ($LASTEXITCODE -ne 0) { throw "Android build failed ($LASTEXITCODE): $Command" }
}

$triple = $rust.Replace('-', '_')
$saved = @{}
$names = @(
    'TAURI_ANDROID_PROJECT_PATH', 'WRY_ANDROID_PACKAGE', 'WRY_ANDROID_LIBRARY',
    'WRY_ANDROID_KOTLIN_FILES_OUT_DIR', 'CARGO_TARGET_DIR', 'CARGO_PROFILE_DEV_DEBUG',
    'CARGO_PROFILE_DEV_INCREMENTAL', 'RUSTFLAGS', "CARGO_TARGET_$($triple.ToUpperInvariant())_LINKER",
    "CC_$triple", "AR_$triple"
)
foreach ($name in $names) { $saved[$name] = [Environment]::GetEnvironmentVariable($name) }
Push-Location $root
try {
    if (!(Test-Path $project)) {
        Invoke-AndroidStep { npm run tauri -- android init --ci --skip-targets-install --config src-tauri/tauri.android.conf.json }
    }
    Invoke-AndroidStep { npm run build:android }
    $env:TAURI_ANDROID_PROJECT_PATH = $project
    $env:WRY_ANDROID_PACKAGE = (Get-Content "$tauri/tauri.android.conf.json" -Raw | ConvertFrom-Json).identifier
    $env:WRY_ANDROID_LIBRARY = 'poros_lib'
    $packageDir = Join-Path "$project/app/src/main/java" $env:WRY_ANDROID_PACKAGE.Replace('.', '/')
    if (!(Test-Path "$packageDir/MainActivity.kt")) { throw 'Android template does not match the package name' }
    $env:WRY_ANDROID_KOTLIN_FILES_OUT_DIR = (New-Item -ItemType Directory -Force "$packageDir/generated").FullName
    $env:CARGO_TARGET_DIR = "$tauri/target/android-check"
    $env:CARGO_PROFILE_DEV_DEBUG = '0'
    $env:CARGO_PROFILE_DEV_INCREMENTAL = 'false'
    Set-Item "Env:CARGO_TARGET_$($triple.ToUpperInvariant())_LINKER" $linker
    Set-Item "Env:CC_$triple" $linker
    Set-Item "Env:AR_$triple" (Join-Path $tools 'llvm-ar')
    $env:RUSTFLAGS = '-C link-arg=-Wl,-z,max-page-size=16384'
    Invoke-AndroidStep {
        cargo build --manifest-path src-tauri/Cargo.toml --locked --lib --target $rust --features tauri/custom-protocol
    }

    $jni = Join-Path $env:CARGO_TARGET_DIR "libs-$Abi"
    $lib = New-Item -ItemType Directory -Force "$jni/$Abi"
    Copy-Item -LiteralPath "$env:CARGO_TARGET_DIR/$rust/debug/libporos_lib.so" -Destination $lib.FullName
    # The Tauri CLI normally links the same library into the generated project.
    $wrapper = "$project/gradle/wrapper/gradle-wrapper.jar"
    Invoke-AndroidStep {
        & "$env:JAVA_HOME/bin/java" -cp $wrapper org.gradle.wrapper.GradleWrapperMain -p $project --no-daemon `
            "-PabiList=$Abi" "-PporosRustLibs=$jni" :app:assembleUniversalDebug -x :app:rustBuildUniversalDebug
    }
    $apk = "$project/app/build/outputs/apk/universal/debug/app-universal-debug.apk"
    $buildTools = Join-Path $env:ANDROID_HOME 'build-tools/37.0.0'
    $exe = if ($IsWindows) { '.exe' } else { '' }
    Invoke-AndroidStep { & "$env:JAVA_HOME/bin/java" -jar "$buildTools/lib/apksigner.jar" verify $apk }
    Invoke-AndroidStep { & "$buildTools/zipalign$exe" -c -P 16 4 $apk }
    $out = New-Item -ItemType Directory -Force "$root/deployment/android"
    Copy-Item -LiteralPath $apk -Destination "$($out.FullName)/Poros-check-$Abi.apk"
    Write-Host "Built $($out.FullName)/Poros-check-$Abi.apk"
} finally {
    Pop-Location
    foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $saved[$name]) }
}
