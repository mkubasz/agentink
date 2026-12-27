plugins {
    alias(libs.plugins.agentink.android.library)
}

android {
    namespace = "dev.agentink.mobile.providers.core"
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.kotlinx.coroutines.core)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
}
