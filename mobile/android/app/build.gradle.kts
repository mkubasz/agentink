plugins {
    alias(libs.plugins.agentink.android.application)
    alias(libs.plugins.agentink.android.compose)
}

android {
    namespace = "dev.agentink.mobile"

    defaultConfig {
        applicationId = "dev.agentink.mobile"
        versionCode = 1
        versionName = "0.1.0"
    }
}

dependencies {
    implementation(projects.core)
    implementation(projects.android.providers.core)
    implementation(projects.android.providers.tablet)
    implementation(projects.android.providers.onyx)
    implementation(projects.android.ui.components)

    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.graphics)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.material)
    implementation(libs.kotlinx.coroutines.core)
    implementation(libs.kotlinx.coroutines.android)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.compose.ui.test.junit4)

    androidTestImplementation(libs.androidx.compose.ui.test.junit4)
    androidTestImplementation(libs.androidx.espresso.core)
    androidTestImplementation(libs.androidx.junit)

    debugImplementation(libs.androidx.compose.ui.test.manifest)
    debugImplementation(libs.androidx.compose.ui.tooling)
}
