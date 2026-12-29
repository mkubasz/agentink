package dev.agentink.buildlogic

import com.android.build.api.dsl.ApplicationExtension
import org.gradle.api.JavaVersion
import org.gradle.api.Plugin
import org.gradle.api.Project
import org.gradle.kotlin.dsl.configure

class AgentInkAndroidApplicationConventionPlugin : Plugin<Project> {
    override fun apply(target: Project) {
        with(target) {
            pluginManager.apply("com.android.application")

            extensions.configure<ApplicationExtension> {
                compileSdk {
                    version = release(37) { minorApiLevel = 2 }
                }
                defaultConfig {
                    minSdk = 35
                    targetSdk = 37
                    testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
                    ndk {
                        abiFilters += listOf("arm64-v8a", "x86_64")
                    }
                }
                buildTypes {
                    release {
                        optimization {
                            enable = true
                            packageScope.set(setOf("androidx.**", "kotlin.**", "kotlinx.**"))
                        }
                    }
                    create("gate") {
                        initWith(getByName("debug"))
                        applicationIdSuffix = ".gate"
                        matchingFallbacks += listOf("debug")
                    }
                }
                compileOptions {
                    sourceCompatibility = JavaVersion.VERSION_17
                    targetCompatibility = JavaVersion.VERSION_17
                }
                buildFeatures {
                    buildConfig = true
                }
                testOptions {
                    unitTests.isIncludeAndroidResources = true
                    unitTests.isReturnDefaultValues = true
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
        }
    }
}
