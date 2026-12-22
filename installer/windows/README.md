# Windows

`just release-windows` (run from Git Bash) builds `agentink-cli.exe`, `agentink-service.exe` and the
Tauri shell into `.artifacts/release/windows`; `just install-release` copies
them through `installer/common/install-release.sh`. A signed MSI or NSIS
installer is not built yet (INK-14); add its scripts and metadata here.
