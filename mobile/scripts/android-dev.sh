#!/usr/bin/env bash
# The Android tablet development cycle (develop, build, test, run) for Linux (Pop!_OS) and macOS.
# Runbook: docs/development/android-tablet-cycle/README.md. Called by the `just mobile-*` recipes.
#
# It finds the JDK and the Android SDK, starts a tablet emulator, installs and launches the app and
# collects logs and screenshots. It never accepts a Google licence for you and never downloads anything
# except through `sdk-install`, which you run yourself.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
app_id="dev.agentink.mobile"
activity="${app_id}/.MainActivity"
avd="${AGENTINK_AVD:-agentink_tablet}"
avd_device="${AGENTINK_AVD_DEVICE:-pixel_tablet}"
avd_image="${AGENTINK_AVD_IMAGE:-system-images;android-35;google_apis;x86_64}"
compile_platform="platforms;android-37.2" # mobile/build-logic: compileSdk 37 minor 2
out="${AGENTINK_MOBILE_OUT:-$root/.bin/mobile}"

die() { printf 'mobile: %s\n' "$*" >&2; exit 1; }

first_dir() { # first existing directory among the arguments
  local d
  for d in "$@"; do [ -n "$d" ] && [ -d "$d" ] && { printf '%s' "$d"; return 0; }; done
  return 1
}

resolve_java() {
  if [ -n "${JAVA_HOME:-}" ] && [ -x "$JAVA_HOME/bin/java" ]; then printf '%s' "$JAVA_HOME"; return 0; fi
  first_dir \
    "$HOME/.local/share/JetBrains/Toolbox/apps/android-studio/jbr" \
    /opt/android-studio/jbr /usr/local/android-studio/jbr \
    "/Applications/Android Studio.app/Contents/jbr/Contents/Home" || true
}

resolve_sdk() {
  first_dir "${ANDROID_HOME:-}" "${ANDROID_SDK_ROOT:-}" "$HOME/Android/Sdk" "$HOME/Library/Android/sdk" || true
}

setup_env() {
  JAVA_HOME="$(resolve_java)"; ANDROID_HOME="$(resolve_sdk)"
  export JAVA_HOME ANDROID_HOME ANDROID_SDK_ROOT="$ANDROID_HOME"
  [ -x "$JAVA_HOME/bin/java" ] || die "no JDK: install Android Studio (its bundled JBR is used) or set JAVA_HOME"
  [ -n "$ANDROID_HOME" ] || die "no Android SDK: open Android Studio > Settings > SDK Manager once, or set ANDROID_HOME"
  export PATH="$JAVA_HOME/bin:$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
}

need_sdk_tool() { command -v "$1" >/dev/null 2>&1 || die "$1 not found in the SDK ($2)"; }

gradle() { (cd "$root" && ./mobile/gradlew -p mobile "$@" --console=plain); }

kvm_ok() { [ "$(uname -s)" != "Linux" ] || { [ -r /dev/kvm ] && [ -w /dev/kvm ]; }; }

booted() { [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = "1" ]; }

cmd_env() {
  setup_env
  printf 'export JAVA_HOME=%q\nexport ANDROID_HOME=%q\nexport ANDROID_SDK_ROOT=%q\n' "$JAVA_HOME" "$ANDROID_HOME" "$ANDROID_HOME"
}

cmd_doctor() {
  local bad=0 ok="  ok " no="  MISSING "
  local j s; j="$(resolve_java)"; s="$(resolve_sdk)"
  if [ -n "$j" ]; then echo "${ok}JDK for Gradle's launcher: $j ($("$j/bin/java" -version 2>&1 | head -1))"
  else echo "${no}JDK: install Android Studio (JBR) or set JAVA_HOME"; bad=1; fi
  echo "  info the Gradle daemon itself uses JDK 25, fetched by the Foojay resolver on the first build (needs network)"
  if [ -n "$s" ]; then echo "${ok}Android SDK: $s"
  else echo "${no}Android SDK: Android Studio > Settings > Languages & Frameworks > Android SDK (installs it)"; bad=1; fi
  if [ -n "$s" ]; then
    local t
    for t in "cmdline-tools/latest/bin/sdkmanager|SDK Manager > SDK Tools > Android SDK Command-line Tools" \
             "platform-tools/adb|SDK Tools > Android SDK Platform-Tools" \
             "emulator/emulator|SDK Tools > Android Emulator" \
             "platforms/android-37.2|SDK Platforms > Android 37.2 (AGP can also download it on the first build)" \
             "$(echo "$avd_image" | tr ';' '/')|just mobile-sdk-install"; do
      if [ -e "$s/${t%%|*}" ]; then echo "${ok}${t%%|*}"; else echo "${no}${t%%|*}  -> ${t#*|}"; fi
    done
  fi
  if kvm_ok; then echo "${ok}KVM (/dev/kvm is usable, the x86_64 emulator is fast)"
  else echo "${no}KVM: sudo apt install qemu-kvm; sudo adduser \$USER kvm; log in again"; fi
  if command -v adb >/dev/null 2>&1 || [ -x "${s:-/nonexistent}/platform-tools/adb" ]; then
    local adbbin; adbbin="$(command -v adb || true)"; [ -x "${s:-/nonexistent}/platform-tools/adb" ] && adbbin="$s/platform-tools/adb"
    echo "${ok}adb: $adbbin"
    "$adbbin" devices 2>/dev/null | sed -n '2,$p' | sed '/^$/d;s/^/  info device: /' || true
  else echo "${no}adb"; fi
  if [ -n "$s" ] && [ -x "$s/emulator/emulator" ]; then
    "$s/emulator/emulator" -list-avds 2>/dev/null | sed 's/^/  info AVD: /' || true
  fi
  [ "$bad" = 0 ] || { echo "doctor: blocking items above"; return 1; }
  echo "doctor: ready to build"
}

cmd_sdk_install() {
  setup_env
  need_sdk_tool sdkmanager "open Android Studio > SDK Manager > SDK Tools > Android SDK Command-line Tools"
  echo "Accept the Google licences yourself when asked (this script never does)."
  sdkmanager --licenses
  sdkmanager "platform-tools" "emulator" "$compile_platform" "$avd_image"
}

# Without avdmanager (no cmdline-tools) the AVD is written by hand from an installed x86_64 image: it is
# the same two small files avdmanager writes. A 2560x1600 panel at 320 dpi is 1280x800 dp, the "Large" class.
avd_manual() {
  local sysdir="" d
  for d in "$ANDROID_HOME"/system-images/*/google_apis/x86_64 "$ANDROID_HOME"/system-images/*/google_apis_playstore/x86_64 \
           "$ANDROID_HOME"/system-images/*/google_apis_playstore_tablet/x86_64; do
    [ -d "$d" ] && { sysdir="$d"; break; }
  done
  [ -n "$sysdir" ] || die "no x86_64 system image under $ANDROID_HOME/system-images: install one in Android Studio > Device Manager"
  local rel="${sysdir#"$ANDROID_HOME"/}/" tag target api
  tag="$(basename "$(dirname "$sysdir")")"; target="$(basename "$(dirname "$(dirname "$sysdir")")")"
  api="${target#android-}"
  local home="${ANDROID_AVD_HOME:-$HOME/.android/avd}"; mkdir -p "$home/$avd.avd"
  printf 'avd.ini.encoding=UTF-8\npath=%s\npath.rel=avd/%s.avd\ntarget=%s\n' "$home/$avd.avd" "$avd" "$target" >"$home/$avd.ini"
  cat >"$home/$avd.avd/config.ini" <<EOF2
AvdId=$avd
PlayStore.enabled=$([ "$tag" = google_apis_playstore ] && echo true || echo false)
abi.type=x86_64
avd.ini.displayname=AgentInk tablet (API $api)
avd.ini.encoding=UTF-8
disk.dataPartition.size=6G
fastboot.forceColdBoot=no
fastboot.forceFastBoot=yes
hw.accelerometer=yes
hw.audioInput=no
hw.battery=yes
hw.camera.back=none
hw.camera.front=none
hw.cpu.arch=x86_64
hw.cpu.ncore=4
hw.device.manufacturer=Google
hw.device.name=$avd_device
hw.gps=no
hw.gpu.enabled=yes
hw.gpu.mode=auto
hw.initialOrientation=landscape
hw.keyboard=yes
hw.lcd.density=320
hw.lcd.height=1600
hw.lcd.width=2560
hw.mainKeys=no
hw.ramSize=4096
hw.sdCard=no
hw.trackBall=no
image.sysdir.1=$rel
runtime.network.latency=none
runtime.network.speed=full
showDeviceFrame=no
skin.dynamic=yes
tag.display=$tag
tag.id=$tag
target=$target
vm.heapSize=512
EOF2
  echo "AVD $avd written from $rel (2560x1600 at 320 dpi, 1280x800 dp)"
}

cmd_avd_create() {
  setup_env
  need_sdk_tool emulator "install the Android Emulator"
  if emulator -list-avds | grep -qx "$avd"; then echo "AVD $avd exists"; return 0; fi
  if command -v avdmanager >/dev/null 2>&1 && [ -d "$ANDROID_HOME/$(echo "$avd_image" | tr ';' '/')" ]; then
    echo no | avdmanager create avd --name "$avd" --package "$avd_image" --device "$avd_device"
  else
    avd_manual
  fi
}

cmd_emulator() {
  setup_env; need_sdk_tool emulator "install the Android Emulator"
  kvm_ok || die "no usable /dev/kvm: run 'just mobile-doctor'"
  emulator -list-avds | grep -qx "$avd" || die "AVD $avd missing: run 'just mobile-avd-create'"
  if adb devices | grep -q '^emulator-.*device$'; then echo "an emulator is already running"; return 0; fi
  mkdir -p "$out"
  # shellcheck disable=SC2086
  nohup emulator -avd "$avd" -no-snapshot-save -gpu auto -netdelay none -netspeed full ${AGENTINK_EMULATOR_ARGS:-} >"$out/emulator.log" 2>&1 &
  echo "$!" >"$out/emulator.pid"
  echo "emulator started (pid $(cat "$out/emulator.pid"), log $out/emulator.log); waiting for boot"
  adb wait-for-device
  local i; for i in $(seq 1 120); do booted && { echo "booted"; return 0; }; sleep 2; done
  die "the emulator did not finish booting in 4 minutes; see $out/emulator.log"
}

cmd_emulator_stop() {
  setup_env
  adb -e emu kill 2>/dev/null || true
  rm -f "$out/emulator.pid"
}

cmd_install() { setup_env; gradle :android:app:installDebug; }

cmd_run() {
  setup_env
  adb get-state >/dev/null 2>&1 || die "no device: plug in a tablet with USB debugging or run 'just mobile-emulator'"
  cmd_install
  adb shell am start -n "$activity" >/dev/null
  echo "started $activity"
}

cmd_watch() { setup_env; gradle -t :android:app:installDebug; }

cmd_logcat() {
  setup_env
  local pid; pid="$(adb shell pidof -s "$app_id" 2>/dev/null | tr -d '\r' || true)"
  if [ -n "$pid" ]; then adb logcat --pid="$pid" "$@"; else adb logcat "$@"; fi
}

cmd_screenshot() {
  setup_env; mkdir -p "$out"
  local f="$out/screen-$(date +%Y%m%d-%H%M%S).png"
  adb exec-out screencap -p >"$f"
  echo "$f"
}

cmd_reverse() { # let the tablet reach a hub listening on the workstation's loopback
  setup_env
  local port="${1:?usage: reverse <port>}"
  adb reverse "tcp:$port" "tcp:$port"
  echo "on the tablet, http://127.0.0.1:$port reaches the workstation's port $port (the emulator also sees it as http://10.0.2.2:$port)"
}

cmd_test() {
  setup_env
  gradle :android:providers:core:testDebugUnitTest :android:providers:tablet:testDebugUnitTest :android:providers:onyx:testDebugUnitTest \
    :android:ui:components:testDebugUnitTest :android:app:testDebugUnitTest :android:app:assembleDebug
}

cmd_shared_test() {
  setup_env
  if [ "$(uname -s)" = "Darwin" ]; then
    gradle :core:checkSwiftErrors :core:testAndroidHostTest :core:macosArm64Test
  else
    gradle :core:checkSwiftErrors :core:testAndroidHostTest
  fi
}

cmd_instrumented() { setup_env; adb get-state >/dev/null 2>&1 || die "no device or emulator"; gradle :android:app:connectedDebugAndroidTest; }

sub="${1:-help}"; shift || true
case "$sub" in
  env) cmd_env ;; doctor) cmd_doctor ;; sdk-install) cmd_sdk_install ;; avd-create) cmd_avd_create ;;
  emulator) cmd_emulator ;; emulator-stop) cmd_emulator_stop ;; install) cmd_install ;; run) cmd_run ;;
  watch) cmd_watch ;; logcat) cmd_logcat "$@" ;; screenshot) cmd_screenshot ;; reverse) cmd_reverse "$@" ;;
  test) cmd_test ;; shared-test) cmd_shared_test ;; instrumented) cmd_instrumented ;;
  *) sed -n '2,8p' "${BASH_SOURCE[0]}"
     echo "subcommands: env doctor sdk-install avd-create emulator emulator-stop install run watch logcat screenshot reverse <port> test shared-test instrumented" ;;
esac
