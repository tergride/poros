import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.test")
    id("org.jetbrains.kotlin.android")
}

layout.buildDirectory.set(file("../build/window-test"))
extensions.configure<com.android.build.api.dsl.TestExtension> {
    namespace = "dev.tergride.poros.check.windowtest"
    compileSdk = 37
    targetProjectPath = ":app"
    sourceSets.getByName("main").java.srcDir("../src/screenTest/java")
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
    defaultConfig {
        minSdk = 34
        targetSdk = 37
        missingDimensionStrategy("abi", "universal")
        testInstrumentationRunner = "dev.tergride.poros.mobile.CheckWindowRunner"
    }
}

kotlin {
    compilerOptions { jvmTarget = JvmTarget.JVM_1_8 }
}

// Use the same instrumentation libraries as the external observer.
val mobile = project(":poros-android")
evaluationDependsOn(mobile.path)
dependencies {
    for (dependency in mobile.configurations["androidTestImplementation"].dependencies) {
        implementation(dependency.copy())
    }
}

configurations.matching { it.name in setOf("debugCompileClasspath", "debugRuntimeClasspath") }.configureEach {
    shouldResolveConsistentlyWith(mobile.configurations["debugAndroidTestRuntimeClasspath"])
}

// Only the application itself produces the target APK.
configurations.matching { it.name == "debugTestedApks" }.configureEach { isTransitive = false }
