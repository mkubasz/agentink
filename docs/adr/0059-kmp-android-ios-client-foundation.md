# 0059 — Kotlin Multiplatform, Android, and iOS client foundation under `mobile/`

- **Status:** accepted (2026-12-29, INK-56)
- **Date:** 2026-12-24
- **Spec:** [INK-56](../specs/archive/INK-56-kmp-android-ios-client-foundation.md) · **Decision points:** D1–D4 (owner, 2026-12-24)
- **Amends:** [ADR 0002](0002-monorepo-layout.md) (adds top-level `mobile/`) · **Clarifies:** [ADR 0011](0011-standalone-hub-with-unbrainrot-integration-boundaries.md) (standalone AgentInk mobile clients with zero build coupling to `unbrainrot-app`)

## Context

AgentInk (`cmd/inkd`, `cmd/ink`, `worker/`, `ui/{tauri,gpui,wails}`) currently reaches e-ink
tablets only via WebDAV/Syncthing PDFs or a browser. The owner wants a native Android (BOOX/tablet)
and iPad client foundation extracted from the proven Kotlin Multiplatform (KMP), Android, and iOS
setup of `unbrainrot-app`, modernized where starting greenfield allows cleaner architecture.

In `unbrainrot-app` (ADR_0030), 731 pre-existing Android files forced two separate Gradle projects
(`android/` and `multiplatform/`), duplicated version catalogs and Gradle wrappers, and ~2,500 lines
of fake `java.*`/`android.*` shim classes inside `nativeMain`. Starting greenfield in `agentink`
allows keeping `unbrainrot-app`'s proven toolchain, iPad SwiftUI/SwiftPM/XcodeGen workflow, SKIE
safety guards, Darwin HTTP privacy guard, and BOOX/tablet provider boundaries while eliminating
the legacy split and shims.

## Decision

1. **Unified top-level `mobile/` Gradle workspace (D1 = A).** All mobile builds live under
   `mobile/` with one Gradle `9.9.2` wrapper (SHA-256 verified, JDK 25 daemon toolchain via Foojay),
   one version catalog (`mobile/gradle/libs.versions.toml`), `configuration-cache=true`,
   `RepositoriesMode.FAIL_ON_PROJECT_REPOS`, and reusable Gradle convention plugins in
   `mobile/build-logic/`. `just gate` (`test`, `lint`, `provenance`) remains fast and independent
   of Gradle/Android/Xcode; mobile verification runs through dedicated `just mobile-*` recipes.
2. **Clean greenfield KMP shared core (`:shared`, D2 = A).** `:shared` uses Kotlin `2.4.21`
   Multiplatform with AGP `9.5.2`'s official `com.android.kotlin.multiplatform.library` plugin
   alongside `iosArm64`, `iosSimulatorArm64`, `macosArm64`, and `linuxArm64` targets. Shared code
   lives in `commonMain` using native multiplatform libraries (`ktor-client-core`,
   `kotlinx-serialization-json`, `kotlinx-coroutines-core`, `okio`, `atomicfu`) with platform
   HTTP engines (`OkHttp` on Android, `Darwin` on Apple, `CIO` on Linux) — zero `java.*`/`android.*`
   shims.
3. **Swift interop safety & Darwin HTTP privacy invariants (D2 = A).**
   - SKIE `0.10.16` exports static `Shared.framework` slices with analytics explicitly disabled.
   - A Gradle `checkSwiftErrors` task verifies that every public entry point in the Swift facade
     carries `@Throws(Throwable::class)` so Kotlin exceptions cannot abort the iPad process.
   - `HttpEngine.apple.kt` disables `NSURLCache`, cookies, and `NSURLCredentialStorage` on the
     Darwin `NSURLSession`, guarded by `PrivateRequestsTest` so hub tokens and responses never
     persist to disk.
   - `mobile/iosApp/Packages/AgentInk/Frameworks/Shared.xcframework/Info.plist` is committed while
     compiled slices are gitignored and populated by `:shared:install<Debug|Release>Framework<Target>`
     and `build-shared-framework.sh`. `mobile/xcode-stand-in.sh` supports macOS hosts with only
     Command Line Tools for macOS KMP + `swift test` verification.
4. **Tablet-first targets and BOOX/MuPDF repository readiness (D3 = B).**
   - Android targets `compileSdk = 37.2`, `minSdk = 35`, `targetSdk = 37`, ABI filters
     `arm64-v8a` and `x86_64`, `gate` build type, R8 optimization, and `jniLibs` packaging rules
     for Onyx/MMKV/libc++ compatibility.
   - Scoped Maven repositories for BOOX Onyx (`repo.boox.com`) and MuPDF (`maven.ghostscript.com`)
     are configured with strict `content { includeGroup(...) }` filters so resolution stays fast
     and isolated.
   - Android platform capabilities are separated into `:providers:core`, `:providers:tablet`, and
     `:providers:onyx` (ready for BOOX stylus/refresh integration).
   - iOS targets `iOS 18.0` iPad-only (`TARGETED_DEVICE_FAMILY: "2"`) with Swift `6.0`.
5. **Native UI per platform under `dev.agentink.*` (D4 = A).**
   - Android uses Jetpack Compose + Material 3 (`:androidApp`, `:ui:components`, `:providers:*`)
     with application ID `dev.agentink.mobile`.
   - iOS uses SwiftUI inside a modular local Swift Package (`mobile/iosApp/Packages/AgentInk/`)
     plus declarative XcodeGen (`mobile/iosApp/project.yml`, no `.xcodeproj` in git) with bundle
     ID prefix `dev.agentink.ios` and `-Xlinker -dead_strip` on `Shared` consumers.
   - Shared KMP package and framework bundle ID use `dev.agentink.shared`.
   - The initial vertical slice implements a typed `HubClient` for `GET /v1/status` and
     `GET /healthz/live` matching `internal/platform/api/types.go:129` (`Status`), exercised from
     KMP, Android JVM/Robolectric, and SwiftPM (`swift test`) tests.

## Alternatives

- **Nested under `ui/mobile/` (Q1 B):** groups graphical clients under `ui/`, but mixes shared
  KMP networking/domain libraries with thin desktop WebView shells (`tauri`, `gpui`, `wails`) and
  lengthens Gradle/Xcode paths.
- **Two separate Gradle roots `multiplatform/` + `android/` (Q1 C):** mirrors `unbrainrot-app`
  literally, but duplicates `libs.versions.toml` and Gradle wrappers and recreates the legacy split
  that `unbrainrot-app` only accepted due to 731 pre-existing Android files.
- **Empty build skeleton without Ktor/SKIE slice (Q2 B):** smaller initial diff, but leaves Ktor
  engines, `kotlinx.serialization`, Darwin no-cache privacy, SKIE XCFramework export, and SwiftPM
  linkage unproven until a later feature spec.
- **Offline SQLite outbox in this spec (Q2 C):** premature schema and sync protocol design before
  the mobile build foundation and API surface settle.
- **Universal phone + `minSdk 31` / `29` without BOOX repos (Q3 A / C):** owner chose tablet-first
  BOOX/iPad parity (`minSdk 35`, iPad-only, scoped BOOX/MuPDF repos) to match existing hardware.
- **Compose Multiplatform UI (Q4 B):** drops the SwiftUI/SPM/XcodeGen workflow and fast macOS
  `swift test` loop proven in `unbrainrot-app`.

## Consequences

- Adding a new Android UI/provider module or KMP module takes minimal boilerplate via
  `build-logic/` convention plugins and one `libs.versions.toml`.
- Android, KMP macOS/native, and SwiftPM unit tests run locally even on macOS hosts with only
  Command Line Tools (using Android Studio JBR 25 + `mobile/xcode-stand-in.sh`).
- Full iPad simulator builds (`xcodegen` + `xcodebuild`) require a macOS host with Xcode.app and
  XcodeGen installed.
- AgentInk remains completely independent of `unbrainrot-app` (ADR 0011): zero shared build
  artifacts or code imports; mobile clients speak exclusively to `inkd`'s documented HTTP API.
- Third-party Gradle/Android/KMP dependencies are recorded in `ACKNOWLEDGMENTS.md`.

## Layout update (2026-12-27)
After the import the directories were regrouped as `mobile/core` (was `shared`), `mobile/android/{app,providers,ui}`
(was `androidApp`, `providers`, `ui`) and `mobile/ios` (was `iosApp`); Gradle paths now equal the directories
(`:core`, `:android:app`, `:android:providers:*`, `:android:ui:components`). The decisions above are unchanged;
the module names in the text are the old ones. See `docs/architecture/mobile-kmp-foundation.md` for the current tree.
