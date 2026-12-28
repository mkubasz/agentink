---
id: INK-56
title: Kotlin Multiplatform, Android, and iOS client foundation
step: qa
status: doing
mode: session
level: medium
branch: main
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-56, step/qa, branch/main, status/doing, area/mobile, area/kmp, area/android, area/ios]
---
<!-- spec-card -->

# INK-56 — Kotlin Multiplatform, Android, and iOS client foundation

## Summary
Extract the proven Kotlin Multiplatform (KMP), Android, and iOS project configuration and
modular structure from `/Users/mkubaszek/Projects/learning/unbrainrot-app` as a clean,
modernized foundation for native AgentInk mobile clients, applying architectural improvements
enabled by starting greenfield. Amends [ADR 0002](../adr/0002-monorepo-layout.md) and clarifies
[ADR 0011](../adr/0011-standalone-hub-with-unbrainrot-integration-boundaries.md).
Decision: [ADR 0059](../adr/0059-kmp-android-ios-client-foundation.md) (to be drafted after Clarify).
Architecture: [`mobile-kmp-foundation.md`](../architecture/mobile-kmp-foundation.md) (to be drafted after Clarify).

## Why
AgentInk currently ships a Go hub (`inkd`), CLI (`ink`), Python OCR worker, embedded browser
panel, and desktop shells (`ui/tauri`, `ui/gpui`, `ui/wails`), while mobile/tablet e-ink access
relies on WebDAV/Syncthing PDFs or a browser. Establishing a clean KMP + Android + iOS
foundation now — derived from `unbrainrot-app`'s battle-tested toolchain and patterns, minus
its legacy retrofitting compromises — gives future native Android (phone/tablet/BOOX) and iOS
(iPhone/iPad) features a solid, testable base with zero build coupling to `unbrainrot-app`.

## Discovery (from `unbrainrot-app` & local environment)
- **Proven patterns in `unbrainrot-app` to extract:**
  - Toolchain versions cached locally: Gradle `9.9.2` (SHA-256 verified wrapper + JDK 25 daemon via Foojay), Kotlin `2.4.21`, AGP `9.5.2` (including `com.android.kotlin.multiplatform.library`), Compose BOM `2026.11.01`, Coroutines `1.11.0`, Ktor `3.6.2`, Okio `3.18.2`, `kotlinx-serialization-json` `1.13.0`, SKIE `0.10.16` (analytics disabled), Swift `6.0` (local `swift 6.4.4`).
  - iOS structure (`multiplatform/iosApp/`): declarative XcodeGen `project.yml` (no committed `.xcodeproj`), modular local Swift Package (`Packages/<App>/Package.swift`) enabling fast macOS `swift test`, static `Shared.xcframework` with checked-in `Info.plist` + gitignored slices, `build-shared-framework.sh` clean-env (`env -i`) Gradle invocation, `-Xlinker -dead_strip`, and `xcode-stand-in.sh` for Command-Line-Tools-only Macs.
  - KMP-to-Swift safety & privacy: `checkSwiftErrors` Gradle guard requiring `@Throws(Throwable::class)` on Swift-facing Kotlin entry points; Darwin Ktor `HttpEngine` disabling `NSURLCache`, cookies, and credential persistence with a `PrivateRequestsTest`.
  - Android modularity (`android/`): thin `:app` Compose shell, `:providers:*` platform capability seam, `:packages:*` domain/client modules, `:ui:*` Compose modules, Robolectric + Compose UI unit tests, `gate` build type, R8 optimization, `configuration-cache=true`, `FAIL_ON_PROJECT_REPOS`.
- **Legacy compromises in `unbrainrot-app` to improve on (ADR_0030):**
  - `unbrainrot-app` had 731 pre-existing Android files, forcing two separate Gradle roots (`android/` and `multiplatform/`), duplicated `libs.versions.toml` + wrappers, and ~2,500 lines of fake `java.*`/`android.*` shims in `nativeMain`. Starting greenfield eliminates all shims via a unified Gradle build using real KMP `commonMain` + `com.android.kotlin.multiplatform.library`.
  - Repeated Android module boilerplate across 18 `build.gradle.kts` files can be replaced with `build-logic/` Gradle convention plugins.
  - `unbrainrot-app` hardcoded `minSdk = 35` and iPad-only `TARGETED_DEVICE_FAMILY: "2"`, plus BOOX Onyx/MuPDF Maven repositories needed only for stylus PDF rendering.
- **Local macOS environment facts:**
  - Android Studio JBR `25.0.4` (`/Applications/Android Studio.app/Contents/jbr/Contents/Home`) and Homebrew OpenJDK `27.0.1.1`; Android SDK (`android-37.0`, `android-37.2`, `build-tools 36.0.0`, `adb`) installed at `~/Library/Android/sdk`.
  - Apple Command Line Tools with `swift 6.4.4` installed; full `Xcode.app` and `xcodegen` are not currently installed (so `xcode-stand-in.sh` + `swift test` + Gradle KMP/Android tests can run locally right now, while `xcodegen`/`xcodebuild` iOS simulator runs stay documented for Xcode hosts).
  - `just gate` (`just test lint provenance`) must remain fast and independent of Gradle/Android/Xcode; mobile targets get dedicated `just mobile-*` recipes.

## Clarify

### Q1. Monorepo location & Gradle workspace layout
Where should the KMP + Android + iOS foundation live in `agentink`, and should Android and KMP share one unified Gradle root?
- **A (Recommended):** Top-level `mobile/` with a single unified Gradle build (`build-logic/`, `shared/`, `androidApp/`, `iosApp/`), one `gradle/libs.versions.toml`, and real KMP `commonMain` (no `java.*`/`android.*` shims).
- **B:** Under `ui/mobile/` with the same single unified Gradle build.
- **C:** Mirror `unbrainrot-app` 1:1 with two separate Gradle roots (`multiplatform/` + `android/`).
- **Answer:** A — owner confirmed via Inbox (`01MAM217YB67XNR7TCQCKJ9AHQ`, 2026-12-24).

### Q2. Initial shared KMP scope & verification slice
How much shared KMP code should this foundation include to prove the toolchain end-to-end?
- **A (Recommended):** Clean KMP (`commonMain`) with Ktor + `kotlinx.serialization` + Coroutines + Okio + SKIE, plus a thin verified `inkd` HTTP client slice (e.g. `/v1/status` health/status DTO + client + Darwin no-disk-cache `PrivateRequestsTest` + `@Throws` Swift facade + Android & SwiftPM tests).
- **B:** Pure build skeleton only (Gradle convention plugins, empty module stubs, trivial greeting smoke test, no Ktor/HTTP client yet).
- **C:** Include offline SQLite (`androidx.sqlite:sqlite-bundled`) outbox storage right away in this foundation spec.
- **Answer:** A — owner confirmed via Inbox (`01MAM2181X1DAC2DMAWQ5TKSQV`, 2026-12-24).

### Q3. Target device form factors, minimum OS versions & e-ink provider seam
What minimum Android/iOS targets and device families should the foundation configure?
- **A (Recommended):** Android `minSdk = 31` (Android 12+, covering phones and modern BOOX e-ink tablets), `compileSdk = 37.2`; iOS `18.0+` universal iPhone & iPad (`TARGETED_DEVICE_FAMILY: "1,2"`); clean `providers` capability contract seam without proprietary Onyx/MuPDF Maven repos yet.
- **B:** Mirror `unbrainrot-app` (`minSdk = 35`, iPad-only `TARGETED_DEVICE_FAMILY: "2"`, include BOOX Onyx + MuPDF Maven repos and `providers:onyx` stub).
- **C:** Broader floor: Android `minSdk = 29` (Android 10+) and iOS `17.0+` universal iPhone & iPad.
- **Answer:** B — owner confirmed via Inbox (`01MAM2185ASDC3Y701QSC2WFYG`, 2026-12-24).

### Q4. UI layer strategy & package / bundle identifier namespace
Should we keep `unbrainrot-app`'s native-per-platform UI architecture (Compose + SwiftUI), and what package/bundle ID prefix should AgentInk use?
- **A (Recommended):** Native UI per platform (Jetpack Compose on Android + SwiftUI modular SPM package on iOS, sharing logic via KMP `Shared` + SKIE) with namespace `dev.agentink.*` (`dev.agentink.mobile`, `dev.agentink.ios`, `dev.agentink.shared`).
- **B:** Compose Multiplatform (shared Compose UI on both Android and iOS instead of SwiftUI).
- **C:** Native UI per platform (Compose + SwiftUI) with `com.mkubasz.agentink` / `app.agentink` namespace (specify exact ID in note if preferred).
- **Answer:** A — owner confirmed via Inbox (`01MAM22330W6QFS9V14RWHPVN6`, 2026-12-24).

## Plan
**Delivers:** Clean, modernized KMP + Android + iOS client foundation under `mobile/` with zero coupling to `unbrainrot-app` · **ADR:** [ADR 0059](../adr/0059-kmp-android-ios-client-foundation.md) · **Architecture:** [`mobile-kmp-foundation.md`](../architecture/mobile-kmp-foundation.md)

- [x] 1. Design docs & licenses: ADR 0059, `docs/adr/README.md`, `docs/architecture/mobile-kmp-foundation.md`, `ACKNOWLEDGMENTS.md` entries.
- [x] 2. Unified Gradle `9.9.2` workspace under `mobile/`: wrapper (copied/verified SHA-256), `gradle-daemon-jvm.properties` (JDK 25), `gradle.properties` (configuration cache), `gradle/libs.versions.toml`, `settings.gradle.kts` (`FAIL_ON_PROJECT_REPOS` + scoped BOOX/MuPDF repos), root `build.gradle.kts`, `mobile/.gitignore`, and `build-logic/` convention plugins (`agentink.kmp.library`, `agentink.android.application`, `agentink.android.library`, `agentink.android.compose`).
- [x] 3. Shared KMP core (`mobile/shared/`): `commonMain` (`HubConfig`, `HubStatus` matching `internal/platform/api/types.go:129`, `HubClient`, `AgentInkHubFacade` with `@Throws`), `androidMain` (`OkHttp`), `appleMain` (`Darwin` with URLCache/cookie/credential storage disabled), `linuxMain` (`CIO`), SKIE (analytics disabled), `checkSwiftErrors` Gradle task, `install<Debug|Release>Framework<Target>` XCFramework slice tasks, `commonTest` + `appleTest` (`PrivateRequestsTest`).
- [x] 4. Android modular structure: `:providers:core` (device profile detection + capability contracts), `:providers:tablet`, `:providers:onyx` (BOOX/e-ink stub with `packaging.jniLibs` rules), `:ui:components` ("Leśny zielnik" Compose theme + status badge), and `:androidApp` (`minSdk = 35`, `compileSdk = 37.2`, `gate` build type, R8 optimization, `MainActivity`) with unit tests.
- [x] 5. iPad iOS structure (`mobile/iosApp/`): declarative XcodeGen `project.yml` (`iOS 18.0`, `TARGETED_DEVICE_FAMILY: "2"`, `dev.agentink.ios`, `SharedFramework` aggregate target + preAction), `build-shared-framework.sh`, `mobile/xcode-stand-in.sh`, checked-in `Shared.xcframework/Info.plist`, local SwiftPM package (`Packages/AgentInk/Package.swift` with `ProvidersCore`, `ProvidersTablet`, `UIComponents`, `HubConnection`, `-dead_strip`), thin SwiftUI `App/Sources/`, `UITests/`, and unit tests exercising `Shared.xcframework`.
- [x] 6. Developer ergonomics & repo hygiene: add `mobile-*` recipes to root `justfile`, ensure `.gitignore` ignores mobile build artifacts cleanly, and verify `just mobile-check` + `just gate`.

### Gate
| # | Check | Place | Command | Result |
|---|---|---|---|---|
| G1 | KMP `:shared` `checkSwiftErrors` + `commonTest` (Android JVM + macOS native) + Darwin `PrivateRequestsTest` | local | `just mobile-shared-test` | **PASS** (`BUILD SUCCESSFUL in 4s`, `:shared:checkSwiftErrors`, `:shared:testAndroidHostTest`, `:shared:macosArm64Test`, config cache reused, 2026-12-24) |
| G2 | Android unit tests (`:providers:*`, `:ui:components`, `:androidApp`) + `:androidApp:assembleDebug` | local | `just mobile-android-test` | **PASS** (`BUILD SUCCESSFUL in 2m 16s`, all 5 Android modules tested + debug APK assembled, 2026-12-24) |
| G3 | Build `Shared.xcframework` (`macosx` slice) + SwiftPM `swift test` consuming `Shared` | local | `just mobile-ios-test` | **PASS** (`Build complete! (9,33 sec)`, 6/6 Swift Testing tests passed across `UIComponentsTests`, `ProvidersTabletTests`, `ProvidersCoreTests`, `HubConnectionTests`, 2026-12-24) |
| G4 | Full AgentInk repo gate (Go tests, lint, provenance) remains green | local | `TMPDIR=/private/tmp just gate` | **PASS** (Go tests PASS, 347/347 Node web tests PASS, `golangci-lint` 0 issues, `ruff` + `mypy` PASS, `provenance: clean`, 2026-12-24) |
| G5 | iPad XcodeGen + Simulator build (requires full `Xcode.app` + `xcodegen`, absent on this CLT-only Mac) | Xcode host | `just mobile-ios-build` | **PENDING (owner/Xcode host)** — `Xcode.app` and `xcodegen` not installed on this CLT-only Mac |

## Direction (2026-12-27)

Per [ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md) the
tablet applications show the shared web UI in a WebView (one UI, [INK-54](INK-54-desktop-shell-owns-the-ui.md),
[INK-55](INK-55-hub-and-shell-responsibilities-and-tablets.md)). This foundation stays, with a new purpose:

- **Kept as the product base:** `:shared` (`HubClient`, `HubConfig`, status types) as the native side's typed
  contract; the Apple privacy invariants (no URL cache, cookies or credential storage), now also required of the
  WebView's data store; `:providers:*` (BOOX/Onyx and generic tablet) as the device-bridge layer; the build,
  signing and `just mobile-*` workflow; the tablet-only (`>= 7"`) rule.
- **Kept as a reference draft, not extended:** the Compose shell and its draft views (`:androidApp`,
  `:ui:components`) and the SwiftUI skeleton. Their breakpoint tests stay as the specification of the three
  width classes the web UI must reproduce.
- **Gate impact:** G1 to G4 are unchanged. New gates (privacy of the WebView store, the bridge allow-list) are
  added by the tablet-spike spec ([INK-62](INK-55-hub-and-shell-responsibilities-and-tablets.md), section Plan).
- **Prerequisite for any variant:** the hub validates no bearer token yet; the remote listener and SSE resume
  (INK-59, INK-60) come before a tablet can talk to a hub over a network.

## Log
- 2026-12-24 — spec opened on `main` (workflow: `spec-flow-lean`, level: `high` — new build toolchain, dependencies, and monorepo layout amending ADR 0002 & clarifying ADR 0011)
- 2026-12-24 13:56 — discovery complete; 4 architectural decisions sent to Inbox (ink49-r1)
- 2026-12-24 14:02 — Clarify ink49-r1 confirmed (Q1=A, Q2=A, Q3=B, Q4=A); ADR 0059, architecture note, and plan written
- 2026-12-24 14:07 — level medium — owner: medium, high not needed
- 2026-12-24 14:20 — G1-G4 green (mobile-shared-test, mobile-android-test, mobile-ios-test, just gate); G5 (just mobile-ios-build) awaits full Xcode.app + xcodegen host
- 2026-12-27 — imported from `upstream/feat/ink-49-50-mobile-tablet-shell` and renumbered from INK-49 (the number was already used here); ADR 0043 and 0044 became 0059 and 0060.
- 2026-12-27 — verified on Pop!_OS (Linux x86_64, JBR 25, SDK platform 37.2): `just mobile-shared-test` (5 tests, 0 failed), `just mobile-android-test` (21 tests, 0 failed, debug APK built), tablet AVD 2560x1600 at 320 dpi (1280x800 dp), install and launch of `dev.agentink.mobile`, screenshot of the Large layout. Not run here: SwiftPM, XcodeGen and the iPad simulator (macOS only), instrumented tests, a real BOOX device. Runbook: `docs/development/android-tablet-cycle/README.md`.
