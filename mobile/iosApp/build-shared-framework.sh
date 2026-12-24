#!/bin/bash
set -euo pipefail
configuration=${1:-Debug}
platform=${2:-macosx}
gradle_root="$(cd "$(dirname "$0")/.." && pwd)"
case "$configuration" in
  Release) variant=Release ;;
  *) variant=Debug ;;
esac
case "$platform" in
  iphoneos) target=IosArm64 ;;
  iphonesimulator) target=IosSimulatorArm64 ;;
  macosx) target=MacosArm64 ;;
  *) echo "error: Shared has no framework for $platform" >&2; exit 1 ;;
esac

if [ -z "${JAVA_HOME:-}" ]; then
  if [ -d "/Applications/Android Studio.app/Contents/jbr/Contents/Home" ]; then
    JAVA_HOME="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
  else
    JAVA_HOME="$(/usr/libexec/java_home 2>/dev/null || true)"
  fi
fi

clean_env=(
  "HOME=$HOME"
  "PATH=/usr/bin:/bin:/usr/sbin:/sbin"
  "JAVA_HOME=$JAVA_HOME"
)
if [ -n "${DEVELOPER_DIR:-}" ]; then
  clean_env+=("DEVELOPER_DIR=$DEVELOPER_DIR")
fi
if [ -n "${ANDROID_HOME:-}" ]; then
  clean_env+=("ANDROID_HOME=$ANDROID_HOME")
fi
if [ -n "${ANDROID_SDK_ROOT:-}" ]; then
  clean_env+=("ANDROID_SDK_ROOT=$ANDROID_SDK_ROOT")
fi

env -i "${clean_env[@]}" "$gradle_root/gradlew" -p "$gradle_root" ":shared:install${variant}Framework$target" --console=plain --quiet
