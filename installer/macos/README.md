# macOS

`just release-mac` (run on a Mac) builds `agentink-cli`, `agentink-service` and the Tauri shell into
`.artifacts/release/mac`; `just install-release` copies them to `~/.local/bin`
through `installer/common/install-release.sh`. A signed `.app`/`.dmg` is not
built yet; add its scripts here when INK-14 reaches that step.
