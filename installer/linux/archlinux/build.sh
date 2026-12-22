#!/usr/bin/env bash
# Arch Linux package from the tarball built by installer/linux/build.sh (`just packages`).
set -euo pipefail
cd "$(dirname "$0")/../../.."
here=installer/linux/archlinux
out=.artifacts/packages/linux/archlinux
mkdir -p "$out" .artifacts/install/linux/archlinux .artifacts/release/linux/archlinux
trap 'rm -f -- "$here"/*.tar.gz' EXIT
cp .artifacts/packages/linux/ubuntu/agentink-tauri-*-linux-amd64.tar.gz "$here/"
(cd "$here" && makepkg -f --nodeps && mv ./*.pkg.tar.* "../../../$out/")
install -m755 installer/common/install-release.sh .artifacts/install/linux/archlinux/
cp .artifacts/release/linux/ubuntu/* .artifacts/release/linux/archlinux/
