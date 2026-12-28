# Mobile KMP, Android, and iOS Foundation

- **Decision records:** [ADR 0059](../adr/0059-kmp-android-ios-client-foundation.md) (amends [ADR 0002](../adr/0002-monorepo-layout.md), clarifies [ADR 0011](../adr/0011-standalone-hub-with-unbrainrot-integration-boundaries.md)), [ADR 0060](../adr/0060-tablet-only-adaptive-navigation-shell.md) (tablet-only `>= 7"` Android adaptive navigation shell)
- **Specs:** [INK-56](../specs/INK-56-kmp-android-ios-client-foundation.md), [INK-57](../specs/archive/INK-57-tablet-navigation-menu-and-shell-draft.md)

> **Direction (2026-12-27, [ADR 0061](../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md)):**
> tablets show the shared web UI in a WebView. The Compose and SwiftUI views below are a reference draft; this
> workspace keeps the hub client contract, the device bridges (BOOX) and the privacy guards.

## Overview

`mobile/` is a single unified Gradle workspace (`9.9.2`, JDK 25 daemon via Foojay) containing:
1. A Kotlin Multiplatform (`:core`) core compiled for Android (`com.android.kotlin.multiplatform.library`), Apple (`iosArm64`, `iosSimulatorArm64`, `macosArm64`), and Linux (`linuxArm64`).
2. Modular Android Jetpack Compose + BOOX/tablet provider modules (`:android:app`, `:providers:*`, `:ui:components`).
3. A modular iPad SwiftUI app built with XcodeGen (`mobile/ios/project.yml`) and a local Swift Package (`mobile/ios/Packages/AgentInk/Package.swift`) that consumes `Shared.xcframework` generated via SKIE.

All mobile clients communicate with `inkd` strictly over its documented HTTP API (`/v1/*`, `/healthz/live`) — never through direct event-log or filesystem access.

## Module & Dependency Graph

Layout (2026-12-27): three top-level groups, `core/` (the part shared by every client), `android/` and `ios/`,
with the build tooling beside them. Gradle project paths equal the directories.

```
mobile/
├── core/                            # :core  KMP library (dev.agentink.shared), the shared part
│   └── src/
│       ├── commonMain/              # HubStatus DTO, HubClient, HubConfig, AgentInkApiFacade, SwiftFacade
│       ├── commonTest/              # Serialization & client unit tests
│       ├── androidMain/             # OkHttp Ktor engine
│       ├── appleMain/               # Darwin Ktor engine (no URLCache/cookies/credentials)
│       ├── appleTest/               # PrivateRequestsTest (verifies NSURLCache stays empty)
│       └── linuxMain/               # CIO Ktor engine
├── android/
│   ├── app/                         # :android:app  thin Compose shell (dev.agentink.mobile)
│   ├── providers/
│   │   ├── core/                    # :android:providers:core  DeviceProfile, capability contracts
│   │   ├── tablet/                  # :android:providers:tablet  generic Android tablet provider
│   │   └── onyx/                    # :android:providers:onyx  BOOX Onyx e-ink seam (scoped repo.boox.com)
│   └── ui/components/               # :android:ui:components  Compose primitives ("Leśny zielnik" palette)
├── ios/                             # iPad SwiftUI shell (dev.agentink.ios), built on macOS only
│   ├── project.yml                  # Declarative XcodeGen manifest (no .xcodeproj in git)
│   ├── build-shared-framework.sh    # Clean-env (env -i) Gradle bridge invoked by Xcode / just
│   ├── App/                         # Thin SwiftUI @main entry + Info.plist
│   ├── UITests/                     # XCUITest skeleton
│   └── Packages/AgentInk/           # Local SwiftPM package (iOS 18 + macOS 15 for fast swift test)
│       ├── Package.swift
│       ├── Frameworks/Shared.xcframework/Info.plist   # Tracked manifest; slices gitignored
│       ├── Sources/{ProvidersCore,ProvidersTablet,UIComponents,HubConnection}/
│       └── Tests/{ProvidersCoreTests,ProvidersTabletTests,UIComponentsTests,HubConnectionTests}/
├── build-logic/                     # Composite build: reusable Gradle convention plugins
│   └── convention/                  # agentink.kmp.library, .android.application, .android.library, .android.compose
├── gradle/                          # libs.versions.toml (single source of versions), daemon JVM, wrapper 9.9.2
├── scripts/android-dev.sh           # Android develop/build/test/run cycle (Linux and macOS)
└── xcode-stand-in.sh                # Command-Line-Tools-only macOS stand-in for KMP macOS tests
```

### Layering and generated inputs (INK-64, ADR 0062)
- `:core` has no UI or Android dependency and `commonMain` imports no platform API (`android.*`, `androidx.*`, `platform.*`,
  `java.*`); platform code lives in `androidMain` / `appleMain` / `linuxMain` behind `expect/actual`. The Gradle task
  `:core:checkCoreLayering` enforces both and runs before every test task. `SwiftFacade.kt` lives in `appleMain`.
- Colour tokens are generated: `AgentInkTokens.kt` / `AgentInkTokens.swift` come from `desktop/ui/assets/styles/00-tokens.css`
  (`just tokens` in the main repository) and are never edited by hand; `just mobile-tokens-check` compares them with
  `contracts/tokens/`.
- The navigation model is `contracts/navigation.json`; `NavigationContractTest` fails when the Compose catalog drifts from it.
  The hub status fixture `contracts/examples/hub-status/status.json` is decoded by `HubContractFixtureTest`.
- The native draft screens stay frozen until the tablet wrapper (INK-62) is decided; no new native screen for something the
  web UI already shows (ADR 0061).

### Dependency Rules
- `:core` depends on **no** Android UI or provider module; it owns multiplatform networking, contracts, and domain
  logic (`commonMain`). Both `android/` and `ios/` depend on `core/`, never the other way round, and `android/`
  and `ios/` never depend on each other.
- `:android:providers:tablet` and `:android:providers:onyx` depend only on `:android:providers:core`.
- `:android:ui:components` depends only on Compose/Material3 (no providers and no `:core` network coupling).
- `:android:app` wires `:core`, `:android:providers:*` and `:android:ui:components`.
- In SwiftPM (`ios/Packages/AgentInk/Package.swift`), only modules that talk to the KMP core (e.g.,
  `HubConnection`) declare `"Shared"` as a dependency, automatically receiving `-Xlinker -dead_strip`.
- The Swift framework keeps the name `Shared` and the Kotlin package stays `dev.agentink.shared`, so the Swift
  sources did not change when the directory became `core/`.

## Android Tablet Navigation & Adaptive Shell (`>= 7"`, `sw600dp+`)

Per [ADR 0060](../adr/0060-tablet-only-adaptive-navigation-shell.md) and [INK-57](../specs/archive/INK-57-tablet-navigation-menu-and-shell-draft.md), `:android:app` targets tablets **7 inches and larger only** (`requiresSmallestWidthDp="600"` in `AndroidManifest.xml`, no phone bottom navigation bar).

- **Adaptive width classes (`TabletWindowClass` in `:ui:components`):**
  - **Medium (`600dp – 839dp`, 7"–8" tablets):** compact vertical `TabletNavigationRail` (`92dp`, font-scale aware) + single-pane workspace.
  - **Expanded (`840dp – 1199dp`, 10"–11" tablets):** compact vertical `TabletNavigationRail` + `AdaptiveTwoPane` (List-Detail / Primary-Inspector).
  - **Large (`>= 1200dp`, 12"–13.3" tablets):** permanent `TabletNavigationDrawer` (`236dp`, with group headings, full labels, inline badges, and manual collapse toggle back to the compact rail) + `AdaptiveTwoPane`.
- **Navigation hierarchy (tablet-work first):**
  - **Work:** `Inbox`, `Board`, `Missions`, `Orders` (with unread/open count badges)
  - **Realm:** `Village`, `World Map`
  - **Resources:** `Scout`, `Knowledge`, `Plans`
  - **Pinned footer:** `Settings`
- **E-Ink & stylus ergonomics:**
  - Three explicit appearance modes (`Light`, `Night`, `EInkMonochrome` — auto-selected when `DeviceProfile.EINK_ONYX` is detected), zero drop shadows, 1 dp crisp dividers, `Vollkorn` + `Nunito` typography, `DottedRule` separators, Left/Right navigation dock preference, and Zen Mode tuck-to-edge handle (`ZenRailGrip` + overlay reveal + `BackHandler`).

## Safety & Privacy Invariants

1. **No unhandled Kotlin exceptions across the Swift boundary (`checkSwiftErrors`).**
   Every `KotlinNativeCompile` task depends on `:core:checkSwiftErrors`, which inspects the public Swift facade (`SwiftFacade.kt`) and fails the build if any public function or constructor omits `@Throws(Throwable::class)`.
2. **No Apple HTTP disk cache / cookie / credential persistence (`HttpEngine.apple.kt`).**
   The Darwin Ktor engine configures `NSURLSessionConfiguration` with `urlCache = null`, `NSURLRequestReloadIgnoringLocalAndRemoteCacheData`, `httpCookieStorage = null`, `httpShouldSetCookies = false`, and `urlCredentialStorage = null`. `PrivateRequestsTest` verifies against a real local loopback HTTP server that an ordinary `NSURLSession.sharedSession` request populates `NSURLCache`, while `HubClient` leaves `NSURLCache` clean.
3. **SKIE telemetry disabled.**
   `skie { analytics { enabled = false; disableUpload = true } }` is enforced in `:core/build.gradle.kts`.
4. **Scoped external Maven repositories.**
   `settings.gradle.kts` enforces `RepositoriesMode.FAIL_ON_PROJECT_REPOS` and restricts `repo.boox.com` (`com.onyx.android.sdk`, `com.tencent:mmkv`, `pub.devrel:easypermissions`) and `maven.ghostscript.com` (`com.artifex.mupdf`) via `content { ... }` filters.

## Build & Test Workflow (`just`)

`just gate` (Go + Python tests, lint, provenance) stays completely decoupled from Gradle/Android/Xcode. Mobile verification uses dedicated recipes:

| Recipe | Purpose | Host Requirements |
|---|---|---|
| `just mobile-shared-test` | Runs KMP `:core` unit tests (Android host JVM + macOS native with Darwin `PrivateRequestsTest`) | JDK 25 (Android Studio JBR) + macOS CLT (`xcode-stand-in.sh` auto-used when Xcode.app is absent) |
| `just mobile-android-test` | Runs all Android unit tests (`:providers:*`, `:ui:components`, `:android:app`) and compiles debug APK | JDK 25 + Android SDK (`android-37.2`) |
| `just mobile-shared-framework [platform] [config]` | Builds & installs `Shared.xcframework` slice (`macosx`, `iphonesimulator`, or `iphoneos`) | JDK 25 + macOS CLT (for `macosx`) or Xcode (for iOS slices) |
| `just mobile-ios-test` | Builds macOS `Shared.xcframework` slice and runs `swift test` across all SwiftPM modules | JDK 25 + macOS CLT (`swift`) |
| `just mobile-ios-generate` | Generates `mobile/ios/AgentInk.xcodeproj` from `project.yml` | `xcodegen` |
| `just mobile-ios-build` | Generates project and builds iPad Simulator scheme | Full `Xcode.app` + `xcodegen` |
| `just mobile-check` | Runs `mobile-shared-test`, `mobile-android-test`, and `mobile-ios-test` end-to-end | JDK 25 + Android SDK + macOS CLT |
