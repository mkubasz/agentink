# Android tablet: develop, build, test, run (Pop!_OS and other Linux)

The loop for the `mobile/` workspace ([ADR 0059](../../adr/0059-kmp-android-ios-client-foundation.md),
[ADR 0061](../../adr/0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md),
[INK-56](../../specs/INK-56-kmp-android-ios-client-foundation.md)) on a Linux workstation. Everything goes
through `just mobile-*`, which calls `mobile/scripts/android-dev.sh`; none of it is part of `just gate`.
The iPad half (SwiftPM, XcodeGen, Xcode) needs macOS and is not covered here.

## One-time setup

1. **JDK.** Nothing to install: the script uses the JBR bundled with Android Studio
   (`~/.local/share/JetBrains/Toolbox/apps/android-studio/jbr`, JDK 25) to start Gradle. Gradle then fetches the
   JDK 25 it wants for its daemon through the Foojay resolver on the first build. Set `JAVA_HOME` to override.
2. **Android SDK** (default `~/Android/Sdk`, or `ANDROID_HOME`). Open Android Studio once, accept its setup, and
   in *Settings > Languages & Frameworks > Android SDK* install: *Android 37.2* platform, *Platform-Tools*,
   *Emulator* and, under *SDK Tools*, *Android SDK Command-line Tools (latest)*. Android Gradle Plugin can also
   download a missing platform on the first build once the licences are accepted.
3. **Licences.** Accepting Google's licences is your decision: Studio asks, or run `just mobile-sdk-install`,
   which runs `sdkmanager --licenses` interactively (type `! just mobile-sdk-install` in the agent prompt).
4. **KVM** for a fast emulator: `/dev/kvm` must be readable and writable. If not, `sudo apt install qemu-kvm`,
   `sudo adduser $USER kvm`, log in again.
5. **USB debugging on a real tablet.** Enable developer options and USB debugging on the tablet. On Pop!_OS install
   `android-udev-rules` (or add a udev rule for the vendor) so `adb devices` shows the tablet as `device`,
   not `unauthorized` or empty. A BOOX tablet uses the same steps; keep the Onyx bridge for later.
6. Run `just mobile-doctor`. It lists what is present and what is missing, with the menu path to fix each item.

## The loop

| Step | Command | What it does |
|---|---|---|
| Develop in the IDE | `studio mobile/` | Opens the Gradle workspace; Run and *Apply Changes* work as usual |
| Develop from the CLI | `just mobile-android-watch` | Gradle continuous build: reinstalls the debug app on every source change |
| Tablet emulator | `just mobile-avd-create`, then `just mobile-emulator` | `pixel_tablet`, API 35, x86_64, GPU auto, boots in the background |
| Build, install, launch | `just mobile-android-run` | `:android:app:installDebug` then starts `dev.agentink.mobile/.MainActivity` |
| Unit tests | `just mobile-android-test` | All modules' JVM and Robolectric tests (7, 10 and 13 inch breakpoints) and `assembleDebug` |
| KMP core tests | `just mobile-shared-test` | `:core` tests on the host JVM; plus macOS native tests when run on a Mac |
| Instrumented tests | `just mobile-android-instrumented` | `connectedDebugAndroidTest` on the attached tablet or the emulator |
| Logs | `just mobile-android-logcat` | `adb logcat` filtered to the app's process |
| Look at it | `just mobile-android-screenshot` | Writes a PNG to `.bin/mobile/` and prints the path |
| Reach a hub | `just mobile-android-reverse <port>` | `adb reverse` so the tablet sees the workstation's loopback port; the emulator also sees it as `10.0.2.2:<port>` |
| Stop | `just mobile-emulator-stop` | Kills the emulator |

With several devices attached, set `ANDROID_SERIAL=<serial>` (from `adb devices`); both `adb` and Gradle honour it.

## Talking to a hub from the tablet

Today the app reads `GET /v1/status` and `/healthz/live` from a hub URL. For a local hub: start the desktop
application or `.bin/daemon/agentinkd` with a TCP listener (`--http-listen 127.0.0.1:<port>`), then
`just mobile-android-reverse <port>` and enter `http://127.0.0.1:<port>` on the tablet (or
`http://10.0.2.2:<port>` in the emulator). The debug manifest allows cleartext HTTP for this; INK-58 scopes it to
loopback, local network and Tailscale. A hub reached over a network needs the authenticated remote listener
(ADR 0058, INK-59) and is not available yet: the hub accepts no bearer token today.

## Checks before a commit

- `just mobile-check` runs what this host can run (KMP shared and Android; SwiftPM only on macOS).
- `just gate` is separate and must stay green (Go tests, lint, provenance); it never calls Gradle.
- Do not commit `.bin/mobile/`, `local.properties`, build outputs or APKs.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `no Android SDK` | Install it through Android Studio, or `export ANDROID_HOME=...` |
| `Failed to install the following Android SDK packages as some licences have not been accepted` | `just mobile-sdk-install` (accept) or accept in Studio's SDK Manager |
| `no usable /dev/kvm` | See setup step 4 |
| Emulator window is black or crashes | `AGENTINK_AVD_IMAGE` with another image, or start it by hand with `-gpu swiftshader_indirect` |
| `adb devices` shows `unauthorized` | Accept the RSA prompt on the tablet; `adb kill-server` and reconnect |
| Two `adb` servers fight | The script puts the SDK's `platform-tools` first in `PATH`; avoid mixing it with `/usr/bin/adb` in one session |
| First build is very slow | Gradle distribution, JDK 25, Kotlin and AndroidX are downloading once into `~/.gradle` |

## Variables

`JAVA_HOME`, `ANDROID_HOME`, `ANDROID_SERIAL`, `AGENTINK_AVD` (name, default `agentink_tablet`),
`AGENTINK_AVD_DEVICE` (default `pixel_tablet`), `AGENTINK_AVD_IMAGE` (default
`system-images;android-35;google_apis;x86_64`), `AGENTINK_MOBILE_OUT` (default `.bin/mobile`).

## IDEs on this workstation (checked 2026-12-27)

Both JetBrains Toolbox installs can open `mobile/` as a Gradle project; the command-line cycle above does not
depend on either.

- **Android Studio** (`AI-262.10968`, the `studio` launcher): has the Android, Kotlin, Compose and Gradle plugins
  bundled, so it is the IDE for running on a device or emulator, the layout and device tools, and *Apply Changes*.
  Its bundled JBR is JDK 25, which is what `android-dev.sh` uses to start Gradle. Studio may offer to upgrade
  the Android Gradle Plugin (the project pins AGP 9.5.2 in `mobile/gradle/libs.versions.toml`); do not accept an
  upgrade prompt without a spec, and check Studio's AGP compatibility note if it refuses the project.
- **IntelliJ IDEA Ultimate** (`2026.3.2`): has Kotlin, Gradle and Compose support and the Android Gradle DSL
  plugins, so it edits and unit-tests the Kotlin sources well. It does not ship the full *Android* plugin (device
  manager, run on device, layout tools); install it from the marketplace if you want them there, otherwise use
  Studio for those. Both IDEs share `mobile/.gradle` and `~/.gradle`, so avoid building in both at once.
- Not verified here: opening the project in either IDE (no GUI was started for this check). The Gradle build,
  the unit tests, the emulator and the install were run from the command line.

## iPad and iPhone on this workstation

Short answer: **not possible on Pop!_OS.** Apple's iOS simulator, `xcodebuild`, the iOS SDK and code signing run
only on macOS. The evidence is in the build log: on Linux Gradle disables the Apple targets
(`iosSimulatorArm64Test` and `macosArm64Test` "cannot run on the current host (linux-x86_64)"), and neither
`swift` nor `xcodebuild` is installed. What this means for the project:

- **iPad only, no iPhone.** The iOS project is iPad-only (`TARGETED_DEVICE_FAMILY: "2"`, iOS 18.0) by ADR 0060's
  tablet rule. No iPhone is 7 inches or larger (the largest is about 6.9"), so the "iPhone above 7 inches" case
  does not exist; the smallest iPad (mini, 8.3") is covered.
- **What runs on Linux:** the KMP core (`:core` tests on the JVM) and everything Android. That is also the part
  that carries the hub client and the BOOX bridge.
- **What needs a Mac:** `Shared.xcframework`, `swift test` for the SwiftPM modules, `xcodegen`, the iPad simulator
  build (`just mobile-ios-test`, `just mobile-ios-build`), signing and TestFlight.
- **Ways to get a Mac without owning one at the desk:**
  1. A Mac on the network (a Mac mini or a laptop) driven over SSH: `just mobile-ios-test` and
     `just mobile-ios-build` run there unchanged; Xcode.app is needed only for the simulator build.
  2. A hosted Mac runner in CI (GitLab SaaS macOS runners, a hosted Mac provider, or Xcode Cloud) running
     `just mobile-check`; needs a job definition and a Mac image with Xcode, JDK 25 and XcodeGen.
  3. A real iPad plugged into a Mac for device runs; Linux can only talk to a signed build
     (`libimobiledevice`), it cannot produce one.
- **Not recommended:** a macOS virtual machine on Linux. Apple's licence allows macOS in a VM only on Apple
  hardware, so it is not a supported route for this project.
- **With the shared web UI (ADR 0061)** the iPad app is a thin wrapper, so the Mac-only part shrinks to building
  and signing that wrapper; the UI itself is developed and tested on Linux in a browser engine.

## Layering and generated files (INK-64)

`just mobile-check` also runs `:core:checkCoreLayering` (no platform imports in `commonMain`, no UI dependency in `:core`) and
`just mobile-tokens-check` (the generated `AgentInkTokens.kt/.swift` must equal `contracts/tokens/`). To change a colour, edit
`desktop/ui/assets/styles/00-tokens.css` and run `just tokens` in the main repository; do not edit the generated files.
Apple-only code (`appleMain`, `appleTest`, `SwiftFacade`) cannot be compiled on Linux: it is checked on macOS only.
