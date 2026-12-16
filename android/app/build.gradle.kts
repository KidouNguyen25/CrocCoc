plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "io.github.croccoc.app"
    compileSdk = 36

    defaultConfig {
        applicationId = "io.github.croccoc.app"
        minSdk = 29
        targetSdk = 35
        // Version name follows the product version; the build number is Android's own.
        versionName = "0.3.0"
        versionCode = 1
    }

    // The engine is an executable shipped as a native library. It must be
    // extracted on install so the app can start it as a child process.
    packaging.jniLibs.useLegacyPackaging = true

    splits.abi {
        isEnable = true
        reset()
        include("arm64-v8a", "armeabi-v7a", "x86_64")
        isUniversalApk = true
    }

    buildFeatures.compose = true
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin.compilerOptions.jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)

dependencies {
    implementation(platform("androidx.compose:compose-bom:2025.09.00"))
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.11.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
}
