#!/usr/bin/env bash
# Opt-in: downloads one pinned model (about 0.5 GB for the default) and runs it on CPU.
#   ENCODER_SMOKE=1 scripts/smoke.sh [model-id]
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ENCODER_SMOKE:?set ENCODER_SMOKE=1 to allow the download}"
venv="${ENCODER_SMOKE_VENV:-/tmp/encoder-smoke-venv}"
if [ ! -x "$venv/bin/python" ]; then
  uv venv --python 3.12 "$venv"
  VIRTUAL_ENV="$venv" uv pip install --extra-index-url https://download.pytorch.org/whl/cpu \
    --index-strategy unsafe-best-match "torch==2.16.0+cpu" -r requirements.txt
fi
exec "$venv/bin/python" -I scripts/smoke.py "$@"
