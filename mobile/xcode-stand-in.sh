#!/bin/bash
set -euo pipefail
app="${1:?usage: xcode-stand-in.sh <new directory>}/Xcode.app"
tools=/Library/Developer/CommandLineTools
developer="$app/Contents/Developer"
mkdir -p "$developer/usr/bin" "$developer/Toolchains/XcodeDefault.xctoolchain" "$developer/Platforms/MacOSX.platform/Developer"
ln -sfn "$tools/usr" "$developer/Toolchains/XcodeDefault.xctoolchain/usr"
ln -sfn "$tools/SDKs" "$developer/Platforms/MacOSX.platform/Developer/SDKs"
cat > "$developer/usr/bin/xcodebuild" <<'XCODEBUILD'
#!/bin/sh
echo "Xcode 26.4"
echo "Build version 17E192"
XCODEBUILD
cat > "$developer/usr/bin/xcrun" <<'XCRUN'
#!/bin/bash
if [ "$*" = "xcodebuild -version" ]; then exec "$(dirname "$0")/xcodebuild"; fi
exec env DEVELOPER_DIR=/Library/Developer/CommandLineTools /usr/bin/xcrun "$@"
XCRUN
chmod +x "$developer/usr/bin/"*
echo "$developer"
