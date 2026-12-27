plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.kotlin.multiplatform.library) apply false
    alias(libs.plugins.kotlin.multiplatform) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
    alias(libs.plugins.skie) apply false
}

subprojects {
    configurations.configureEach {
        resolutionStrategy {
            force(
                "org.ow2.asm:asm:9.8",
                "org.ow2.asm:asm-commons:9.8",
                "org.ow2.asm:asm-util:9.8",
                "org.ow2.asm:asm-analysis:9.8",
                "org.ow2.asm:asm-tree:9.8",
            )
        }
    }
}
