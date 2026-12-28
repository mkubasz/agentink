import org.jetbrains.kotlin.gradle.tasks.KotlinNativeCompile

plugins {
    alias(libs.plugins.agentink.kmp.library)
    alias(libs.plugins.skie)
}

kotlin {
    android {
        namespace = "dev.agentink.shared"
        compileSdk {
            version = release(37) { minorApiLevel = 2 }
        }
        minSdk = 35
        withHostTestBuilder {}
    }

    listOf(iosArm64(), iosSimulatorArm64(), macosArm64()).forEach { target ->
        target.binaries.framework {
            baseName = "Shared"
            isStatic = true
            binaryOption("bundleId", "dev.agentink.shared")
        }
    }

    sourceSets {
        commonMain.dependencies {
            api(libs.kotlinx.coroutines.core)
            api(libs.kotlinx.serialization.json)
            implementation(libs.kotlinx.atomicfu)
            implementation(libs.ktor.client.core)
            implementation(libs.okio)
        }
        androidMain.dependencies {
            implementation(libs.ktor.client.okhttp)
        }
        appleMain.dependencies {
            implementation(libs.ktor.client.darwin)
        }
        linuxMain.dependencies {
            implementation(libs.ktor.client.cio)
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation(libs.kotlinx.coroutines.test)
            implementation(libs.ktor.client.mock)
        }
    }
}

skie {
    analytics {
        enabled = false
        disableUpload = true
    }
}

val checkSwiftErrors = tasks.register("checkSwiftErrors") {
    val swiftEntry = layout.projectDirectory.file("src/appleMain/kotlin/dev/agentink/shared/SwiftFacade.kt")
    inputs.file(swiftEntry)
    doLast {
        val lines = swiftEntry.asFile.readLines().map(String::trim)
        val crashing = lines.filterIndexed { index, line ->
            val isPrivateOrInternal = line.startsWith("private ") || line.startsWith("internal ") || line.startsWith("protected ")
            val isCallable = Regex("""^(override |suspend |operator )*fun |^(class .*|)constructor\(""").containsMatchIn(line)
            if (isPrivateOrInternal || !isCallable) {
                false
            } else {
                val prevLine = if (index > 0) lines[index - 1] else ""
                !line.contains("@Throws(Throwable::class)") && prevLine != "@Throws(Throwable::class)"
            }
        }
        check(crashing.isEmpty()) {
            "An unhandled Kotlin exception would terminate the iPad app; add @Throws(Throwable::class): $crashing"
        }
    }
}

tasks.withType<KotlinNativeCompile>().configureEach {
    dependsOn(checkSwiftErrors)
}

// Layering of the shared core (INK-64, ADR 0062): no UI or Android framework in `core`, and no
// platform API in `commonMain`. Platform code belongs in androidMain / appleMain / linuxMain.
val checkCoreLayering = tasks.register("checkCoreLayering") {
    val common = layout.projectDirectory.dir("src/commonMain")
    val buildScript = layout.projectDirectory.file("build.gradle.kts")
    inputs.dir(common)
    inputs.file(buildScript)
    doLast {
        val forbiddenImports = Regex("""^import (android\.|androidx\.|platform\.|java\.|javax\.|kotlinx\.cinterop|swiftui|UIKit)""")
        val offenders = common.asFile.walkTopDown().filter { it.isFile && it.extension == "kt" }.flatMap { file ->
            file.readLines().filter { forbiddenImports.containsMatchIn(it.trim()) }.map { "${file.name}: ${it.trim()}" }
        }.toList()
        check(offenders.isEmpty()) { "commonMain must not import platform APIs; use expect/actual: $offenders" }

        val uiDependencies = buildScript.asFile.readLines().map(String::trim)
            .filter { line -> listOf("api(", "implementation(", "compileOnly(", "runtimeOnly(").any(line::startsWith) }
            .filter { it.contains("libs.androidx.compose") || it.contains("material3") || it.contains("project(\":android") }
        check(uiDependencies.isEmpty()) { ":core must stay free of UI and Android modules: $uiDependencies" }
    }
}

tasks.named("check") {
    dependsOn(checkCoreLayering)
}

tasks.withType<Test>().configureEach {
    dependsOn(checkCoreLayering)
}

val xcframeworkSlices = mapOf(
    "iosArm64" to "ios-arm64",
    "iosSimulatorArm64" to "ios-arm64-simulator",
    "macosArm64" to "macos-arm64",
)

for (configuration in listOf("debug", "release")) {
    for ((target, slice) in xcframeworkSlices) {
        val variant = configuration.replaceFirstChar(Char::uppercase) +
            "Framework" +
            target.replaceFirstChar(Char::uppercase)
        val skieBinaries = layout.buildDirectory.dir("skie/binaries")
        tasks.matching { it.name == "link$variant" }.configureEach {
            doFirst {
                skieBinaries.get().asFile.walkTopDown()
                    .filter { it.isDirectory && it.name == "swift-generated-sources" && it.parentFile.parentFile.name == target }
                    .toList()
                    .forEach { it.deleteRecursively() }
            }
        }
        tasks.register<Sync>("install$variant") {
            dependsOn("link$variant")
            from(layout.buildDirectory.dir("bin/$target/${configuration}Framework")) {
                include("Shared.framework/**")
            }
            into(rootDir.resolve("ios/Packages/AgentInk/Frameworks/Shared.xcframework/$slice"))
        }
    }
}
