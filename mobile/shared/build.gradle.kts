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
    val swiftEntry = layout.projectDirectory.file("src/commonMain/kotlin/dev/agentink/shared/SwiftFacade.kt")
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
            into(rootDir.resolve("iosApp/Packages/AgentInk/Frameworks/Shared.xcframework/$slice"))
        }
    }
}
