#!/bin/sh
# Release builder substitutes the filenames and checksums below.
install_agentink() (
    set -eu
    case "${1:-web}" in
        web) edition=web; file=@WEB_FILE@; digest=@WEB_SHA@ ;;
        tauri) edition=tauri; file=@TAURI_FILE@; digest=@TAURI_SHA@ ;;
        *) printf 'Usage: sh -s -- web|tauri BASE_URL\n' >&2; exit 2 ;;
    esac
    base=${2:?Supply the HTTPS release directory or an absolute file:// URL}
    case "$base" in https://*|file:///*|http://127.0.0.1:*|http://localhost:*) ;; *) exit 2 ;; esac
    [ "$(uname -sm)" = 'Linux x86_64' ] || exit 1
    work=$(mktemp -d)
    trap 'rm -rf -- "$work"' EXIT
    curl -fsSL --proto '=https,http,file' --proto-redir '=https' "${base%/}/$file" -o "$work/package.tar.gz"
    cd "$work"
    printf '%s  package.tar.gz\n' "$digest" | sha256sum -c -
    tar -xzf package.tar.gz
    sh ./install-user.sh "$edition"
)
install_agentink "$@"
