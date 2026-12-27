# AgentInk iPad App (`mobile/iosApp`)

Native SwiftUI iPad client backed by the shared Kotlin Multiplatform core (`mobile/shared`) via
SKIE and `Shared.xcframework`.

## Architecture

- **`project.yml`** — declarative XcodeGen project definition (`AgentInk.xcodeproj` is generated
  and gitignored).
- **`Packages/AgentInk/Package.swift`** — local modular SwiftPM package supporting both iOS 18
  and macOS 15 so module unit tests run quickly on macOS via `swift test`.
- **`Packages/AgentInk/Frameworks/Shared.xcframework/Info.plist`** — tracked XCFramework
  manifest; compiled slices are gitignored and synced by `build-shared-framework.sh`.

## Adding a Swift Module

1. Append the module name and its internal dependencies to `agentInkModules` in
   `Packages/AgentInk/Package.swift`.
2. Create `Sources/<Module>/` and `Tests/<Module>Tests/` with at least one Swift file each.
3. If the app target imports the module, add it to `products` under `targets.AgentInk` in
   `project.yml` and run `just mobile-ios-generate`.

## Commands (from repository root)

| Command | Description |
|---|---|
| `just mobile-shared-test` | Run KMP `:shared` tests (Android host JVM + macOS native + Darwin `PrivateRequestsTest`) |
| `just mobile-shared-framework [platform] [config]` | Build and install `Shared.xcframework` slice (`macosx`, `iphonesimulator`, `iphoneos`) |
| `just mobile-ios-test` | Build `macosx` slice of `Shared.xcframework` and run `swift test` across all SwiftPM modules |
| `just mobile-ios-generate` | Generate `AgentInk.xcodeproj` via `xcodegen` |
| `just mobile-ios-build` | Generate project and build iPad Simulator scheme (requires Xcode.app + `xcodegen`) |
| `just mobile-android-test` | Run all Android unit tests and assemble the debug APK |
| `just mobile-check` | Run KMP shared tests, Android tests/APK build, and SwiftPM tests |
