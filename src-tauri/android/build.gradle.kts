import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

val targets = mapOf(
    "arm64-v8a" to ("arm64" to "aarch64-linux-android"),
    "armeabi-v7a" to ("arm" to "armv7a-linux-androideabi"),
    "x86_64" to ("amd64" to "x86_64-linux-android"),
)
val abis = providers.gradleProperty("abiList").orNull?.split(',') ?: listOf("arm64-v8a", "armeabi-v7a")
val nativeDir = layout.buildDirectory.dir("go/" + abis.joinToString("_"))
val rustDir = providers.gradleProperty("porosRustLibs").orNull
val ndk = providers.environmentVariable("NDK_HOME").get()
val host = when {
    System.getProperty("os.name").startsWith("Windows") -> "windows-x86_64"
    System.getProperty("os.name").startsWith("Mac") -> "darwin-x86_64"
    else -> "linux-x86_64"
}
val compiler = file("$ndk/toolchains/llvm/prebuilt/$host/bin/clang").invariantSeparatorsPath +
    if (host == "windows-x86_64") ".exe" else ""

extensions.configure<com.android.build.api.dsl.LibraryExtension> {
    namespace = "dev.tergride.poros.mobile"
    compileSdk = 37
    defaultConfig {
        minSdk = 29
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        consumerProguardFiles("consumer-rules.pro")
    }
    sourceSets.getByName("main").jniLibs.srcDir(nativeDir.get().asFile)
    sourceSets.getByName("androidTest").java.srcDir("src/screenTest/java")
    if (rustDir != null) sourceSets.getByName("main").jniLibs.srcDir(rustDir)
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
}

kotlin {
    compilerOptions { jvmTarget = JvmTarget.JVM_1_8 }
}

dependencies {
    implementation(project(":tauri-android"))
    implementation("androidx.appcompat:appcompat:1.7.1")
    testImplementation("junit:junit:4.13.2")
    androidTestImplementation("androidx.test:runner:1.5.0")
    androidTestImplementation("androidx.test.ext:junit:1.1.4")
}

val coreDir = file("../../core")
val singBox = providers.exec {
    workingDir(coreDir)
    commandLine("go", "list", "-mod=readonly", "-m", "-f", "{{.Version}}", "github.com/sagernet/sing-box")
}.standardOutput.asText.get().trim()

for (abi in abis) {
    val (arch, triple) = targets.getValue(abi)
    val library = nativeDir.get().file("$abi/libporos_core.so").asFile
    val buildCore = tasks.register<Exec>("buildCore_$arch") {
        workingDir(coreDir)
        environment("GOOS", "android")
        environment("GOARCH", arch)
        if (arch == "arm") environment("GOARM", "7")
        environment("CGO_ENABLED", "1")
        environment("CC", "\"$compiler\" --target=${triple}29")
        environment("CGO_LDFLAGS", "-Wl,-z,max-page-size=16384")
        commandLine(
            "go", "build", "-mod=readonly", "-buildmode=c-shared", "-trimpath",
            "-tags", "with_quic,with_wireguard,with_utls,with_dhcp,with_openvpn,with_openconnect,with_naive_outbound,badlinkname,tfogo_checklinkname0",
            "-ldflags", "-s -w -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=$singBox",
            "-o", library, "./cmd/poros-mobile",
        )
    }
    tasks.named("preBuild") { dependsOn(buildCore) }
}
