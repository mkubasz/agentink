pluginManagement {
    includeBuild("build-logic")
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        mavenCentral()
        gradlePluginPortal()
    }
}

plugins {
    id("org.gradle.toolchains.foojay-resolver-convention") version "1.0.0"
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
        maven("https://maven.ghostscript.com") {
            content {
                includeGroup("com.artifex.mupdf")
            }
        }
        maven("https://repo.boox.com/repository/maven-public/") {
            content {
                includeGroup("com.onyx.android.sdk")
                includeModule("com.tencent", "mmkv")
                includeModule("pub.devrel", "easypermissions")
            }
        }
    }
}

enableFeaturePreview("TYPESAFE_PROJECT_ACCESSORS")

rootProject.name = "AgentInkMobile"

include(":core")
include(":android:app")
include(":android:providers:core")
include(":android:providers:tablet")
include(":android:providers:onyx")
include(":android:ui:components")
