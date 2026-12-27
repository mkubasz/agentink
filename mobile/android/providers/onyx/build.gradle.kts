plugins {
    alias(libs.plugins.agentink.android.library)
    alias(libs.plugins.agentink.android.compose)
}

android {
    namespace = "dev.agentink.mobile.providers.onyx"

    defaultConfig {
        consumerProguardFiles("consumer-rules.pro")
    }

    buildFeatures {
        buildConfig = true
    }

    packaging {
        jniLibs {
            pickFirsts += setOf("lib/arm64-v8a/libc++_shared.so")
            excludes += setOf(
                "lib/x86_64/libmmkv.so",
                "lib/x86_64/libc++_shared.so",
                "lib/armeabi-v7a/**",
                "lib/armeabi/**",
                "lib/x86/**",
            )
        }
    }
}

dependencies {
    implementation(projects.android.providers.core)
    implementation(libs.androidx.core.ktx)
    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.androidx.compose.ui)

    // Scoped Maven repo `repo.boox.com` and `maven.ghostscript.com` are wired in settings.gradle.kts;
    // enable `libs.onyxsdk.pen` + `libs.hiddenapibypass` here when implementing BOOX wet-ink rendering.

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
}
