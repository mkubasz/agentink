#!/usr/bin/env bash
# The one definition of the release layout (ADR 0056). Every build script sources it and the
# justfile reads ART_DIR from it, so no path is spelled twice.
#
#   .artifacts/bin/<platform>      plain binaries (agentink, agentinkd, agentink-cli; .exe on Windows)
#   .artifacts/release/<platform>  what is distributed: packages, install.sh, SHA256SUMS
#
# <platform> is one of ART_PLATFORMS. Paths are relative to the repository root.
ART_DIR=.artifacts
ART_BIN=$ART_DIR/bin
ART_RELEASE=$ART_DIR/release
ART_PLATFORMS="linux/ubuntu linux/archlinux mac windows"

# art_dirs creates every directory of the layout (idempotent). Run from the repository root.
art_dirs() {
    local p
    for p in $ART_PLATFORMS; do mkdir -p "$ART_BIN/$p" "$ART_RELEASE/$p"; done
}

# art_clean deletes the files of the layout and keeps the directories.
art_clean() {
    [[ -d $ART_DIR ]] && find "$ART_DIR" \( -type f -o -type l \) -delete
    art_dirs
}
