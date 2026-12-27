import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    `kotlin-dsl`
}

group = "dev.agentink.buildlogic"

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_17)
    }
}

dependencies {
    compileOnly(libs.android.gradlePlugin)
    compileOnly(libs.kotlin.gradlePlugin)
    compileOnly(libs.compose.gradlePlugin)
}

gradlePlugin {
    plugins {
        register("androidApplication") {
            id = "agentink.android.application"
            implementationClass = "dev.agentink.buildlogic.AgentInkAndroidApplicationConventionPlugin"
        }
        register("androidLibrary") {
            id = "agentink.android.library"
            implementationClass = "dev.agentink.buildlogic.AgentInkAndroidLibraryConventionPlugin"
        }
        register("androidCompose") {
            id = "agentink.android.compose"
            implementationClass = "dev.agentink.buildlogic.AgentInkAndroidComposeConventionPlugin"
        }
        register("kmpLibrary") {
            id = "agentink.kmp.library"
            implementationClass = "dev.agentink.buildlogic.AgentInkKmpLibraryConventionPlugin"
        }
    }
}
