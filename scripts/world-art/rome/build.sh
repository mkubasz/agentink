#!/usr/bin/env bash
# Rebuilds every Rome world-pack asset. Needs: python3 with Pillow, numpy and scipy (e.g. a venv: pip install Pillow numpy scipy).
set -euo pipefail
cd "$(dirname "$0")"
PY="${PYTHON:-python3}"
A="$(cd ../../.. && pwd)/internal/web/assets/worlds/rome"
mkdir -p "$A"/{sprites,tiles,icons,img,characters,explorers,landmarks}
$PY palette.py
$PY buildings.py "$A/sprites"
$PY tiles.py "$A/tiles"
$PY misc.py "$A/sprites" "$A/icons"
$PY characters.py "$A/characters"
$PY explorers.py "$A/explorers"
$PY landmarks.py "$A/landmarks"
$PY empire.py "$A"   # img/empire-map.jpg + empire-cities.json
$PY island.py "$A/img/island-empty.jpg"
$PY map.py "$A/img/world-map.jpg"
$PY verify.py
