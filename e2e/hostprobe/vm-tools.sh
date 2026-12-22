#!/usr/bin/env bash
# Inside the machine, as the probe's account: Rex as a service and Claude Code.
set -euo pipefail
curl -fsSL https://pkgs.superlogical.com/rex/install.sh | sh -s -- --user
"$HOME/.local/bin/rex" server install
curl -fsSL https://claude.ai/install.sh | bash
mkdir -p "$HOME/probe"
"$HOME/.local/bin/rex" version
"$HOME/.local/bin/claude" --version
