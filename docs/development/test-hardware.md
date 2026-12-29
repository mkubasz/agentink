# Hardware and tools needed for testing

What the open work (INK-55, INK-62, INK-65, INK-66, INK-67, INK-68, INK-69) needs to be tested on real or emulated
devices, what the development host already has, and what is missing. Written 2026-12-29. Items marked **owner to confirm**
are things this repository cannot know; everything else is taken from the specs named in the last column.

A gate that needs hardware stays open until it runs; a unit test on the development host never closes it.

## 1. What the development host has

| Item | State | Source |
|---|---|---|
| Linux host, 8 cores, 62 GB RAM | present; a full `just gate` takes about 10 minutes and several gates at once overload it (load average above 60) | measured 2026-12-29 |
| KVM (`/dev/kvm`) | present, so Android emulators run fast | INK-65 E1 |
| Android emulator `agentink_tablet` (AVD, API 36.1, `google_apis_playstore`, 1280x800 dp) | present | INK-65 E1 |
| `adb` | on the `PATH` | checked 2026-12-29 |
| Go, `just`, Python, `uv`, Node (pinned by `mise.toml`) | present | `docs/development/go-quality.md` |
| Android NDK and `cmdline-tools` | **missing** | INK-62, INK-65 E3 |
| Xcode, an iOS or iPadOS simulator | **impossible on Linux** | INK-65 |
| Windows or macOS machine that runs the desktop shell | none here; `just shell-crosscheck` only cross-compiles | `justfile` |

## 2. What is needed, by purpose

| # | Need | Used for | Spec and gate | State |
|---|---|---|---|---|
| H1 | **Android NDK and `cmdline-tools`** installed on the Linux host | Wails v3 Android build (`wails3 task android:run`), the `libduckdb` build for `android_arm64`, the local core for `android/arm64` | INK-62; INK-66 G5, G5b | missing |
| H2 | **A Mac with Xcode** (Apple Silicon recommended) | iPad simulator runs, the `libduckdb` build for `ios_arm64`, the local core for `ios/arm64`, the Wails iOS build, the KMP iOS framework | INK-62; INK-66 G5, G5b; INK-56 | **owner to confirm** (none known) |
| H3 | **A physical iPad** (iPad Pro class, recent iPadOS) with a developer-signed debug build | touch and Apple Pencil handling, on-device speech recognition in Polish, DuckDB start time and size on the real device, suspend and resume of the channel | INK-67 G1; INK-66 G5; INK-68 | **owner to confirm** |
| H4 | **A physical Android tablet, not e-ink** (current Android, Google speech services, the Polish language pack installed) | the same list as H3 for Android: `SpeechRecognizer` in Polish, DuckDB on `android_arm64`, suspend and resume | INK-67 G1; INK-66 G5; INK-68 | **owner to confirm** |
| H5 | **A BOOX (Onyx) e-ink tablet** | e-ink rendering rules from `DESIGN.md`, the BOOX device bridge, the WebView version that ships on the device, the reader device kind over WebDAV | INK-55 Q5; INK-56; INK-64 | the owner uses a BOOX reader today (INK-55 Q5); **owner to confirm the model** |
| H6 | **A network path between a tablet and the hub**: the same Wi-Fi, or Tailscale on both | remote listener tests with a real `client` token and TLS (`tailscale serve` or the hub's own certificate), the two-device live test | INK-55 (ADR 0068), INK-68, INK-69 | **owner to confirm** (Tailscale mentioned in the INK-55 spec) |
| H7 | **A second machine as a remote host** (Linux, any size) | mission hosts, relay branches, the `hosts/` registry that migration moves to `instance/hosts` | INK-19; INK-69 Q18 | **owner to confirm** |
| H8 | **A Windows machine or VM** and **a Mac** that can run the Wails desktop shell | the desktop shell is cross-compiled for both today but never started there | `just shell-crosscheck`; ADR 0055 | missing |
| H9 | **A microphone** on each test device and a small set of the owner's own Polish dictation samples | measuring Polish recognition quality; audio stays on the device and out of the repository (INK-67: dictation is data, never an instruction) | INK-67 F6, G1 | the samples are the owner's to record |
| H10 | **A real hub data directory, copied**, never the live one | the G11 and G12 migration end-to-end run (`agentink-cli instance migrate --dry-run` and a full run on the copy) | INK-69 | the owner makes the copy; agents only use temporary fixtures |

## 3. Which test needs which item

| Test or gate | What it proves | Items |
|---|---|---|
| INK-65 tier A, `just tablet-android-preview` | the real UI in a tablet-sized Android browser, touch, layout | the emulator in section 1 only |
| INK-65 tier B, WebKit iPad profile (Playwright, dev only) | overflow and layout in iPad Pro portrait and landscape; it is not Safari on a device | none beyond Node |
| INK-65 tier C, native wrapper runs | the Wails wrapper starts on Android and iOS | H1 for Android, H2 for iOS |
| INK-66 G5, DuckDB on mobile (experimental, SQLite fallback pre-approved) | the index builds, opens and rebuilds from `events.jsonl`; start time and size are accepted by the owner | H1 and H4 for Android, H2 and H3 for iOS |
| INK-66 G5b, the local core builds for mobile | no subprocess import, the portable slices' tests pass | H1, H2 |
| INK-67 G1, speech spike | Polish dictation and spoken output on one Android tablet and one iPad, offline where the system allows it | H3, H4, H9 |
| INK-68 two-device test on real hardware | one profile live on a PC and a tablet; reconnect, resume with a cursor, revoked device closed | H6 and H3 or H4 |
| INK-55 remote client over TLS | the bearer token, the TLS gate and the refusing listener from a tablet, not just `httptest` | H6 and H3 or H4 |
| INK-69 G11 and G12, migration end to end | backup, move, same API data before and after, a crash at any step converges | H10 (temporary fixtures run without it) |
| INK-55 e-ink reader path | WebDAV pages, OCR round trip, e-ink rendering | H5 |

## 4. Suggested order of acquiring things

1. **H1** (NDK and `cmdline-tools`): free, unblocks the Android half of INK-62 and INK-66 G5 on the emulator we already have.
2. **H6**: Tailscale or the same Wi-Fi, plus one tablet you already own, unblocks the first real remote run of INK-55 and INK-68.
3. **H4 or H3**: one physical tablet covers speech (INK-67) and DuckDB on a device (INK-66 G5) for that platform.
4. **H2**: a Mac is the longest lead item, because every iOS result (Xcode, the simulator, the DuckDB build for `ios_arm64`) waits for it. A hosted macOS CI runner is an alternative for builds and simulator runs, but not for the physical iPad checks.
5. **H8, H7, H9, H10** as the related work starts.

## 5. Safety rules for these tests

- Agents never touch the owner's live data directory, devices or accounts; migration runs use temporary fixtures or a copy the owner made.
- A device token created for a test is revoked afterwards (`agentink-cli device revoke`); tokens never go into the repository, logs or URLs.
- Audio samples stay on the test device and out of the repository and out of any request to an external service.
- Processes an agent starts (emulators, hubs, servers) are stopped by that agent, by id.
