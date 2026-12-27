#!/usr/bin/env bash
# Arch Linux package from the tarball built by installer/linux/build.sh (`just packages`).
set -euo pipefail
cd "$(dirname "$0")/../../.."
here=installer/linux/archlinux
source installer/common/layout.sh
out=$ART_RELEASE/linux/archlinux
art_dirs
trap 'rm -f -- "$here"/*.tar.gz' EXIT
shopt -s nullglob
tarballs=("$ART_RELEASE"/linux/ubuntu/agentink-[0-9]*-linux-amd64.tar.gz)
(( ${#tarballs[@]} == 1 )) || { printf 'Expected one agentink tarball from just packages, found %d\n' "${#tarballs[@]}" >&2; exit 1; }
tarball=${tarballs[0]##*/}
version=${tarball#agentink-}
export AGENTINK_VERSION=${version%-linux-amd64.tar.gz}
cp "${tarballs[0]}" "$here/"
(cd "$here" && makepkg -f --nodeps && mv ./*.pkg.tar.* "../../../$out/")
install -m755 installer/common/install-release.sh "$out/"
cp "$ART_BIN"/linux/ubuntu/* "$ART_BIN/linux/archlinux/"
