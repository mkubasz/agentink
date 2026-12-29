#!/usr/bin/env bash
# Starts an isolated hub whose claude and pi are stand-ins, with a shop and the owner's
# decisions in it. No model is called. Then runs the command given after the port, or
# waits for Ctrl-C. Everything it made is removed at the end.
set -euo pipefail
cd "$(dirname "$0")/.."
unset AGENTINK_MISSION_ID AGENTINK_PROJECT AGENTINK_SOCKET AGENTINK_DATA
port=$1 url="http://127.0.0.1:$1"
shift
dir=$(mktemp -d /private/tmp/ink-qa.XXXXXX)
hub=""
trap '[ -z "$hub" ] || { kill "$hub" 2>/dev/null || true; wait "$hub" 2>/dev/null || true; }; rm -rf "$dir"' EXIT
shop="$dir/shop" fixtures="$PWD/e2e/testdata/improve"
ink=("$PWD/.bin/cli/agentink-cli" --socket "$dir/s")
hubpath="$fixtures/bin:/usr/bin:/bin"
for name in claude pi; do
  found=$(PATH="$hubpath"; command -v "$name" || true)
  [ "$found" = "$fixtures/bin/$name" ] || { echo "$name would be ${found:-missing}, not the stand-in" >&2; exit 1; }
done
cp -R e2e/testdata/evidence "$shop"
cp -R "$fixtures/shop/" "$shop/"
git -C "$shop" init -q -b main
git -C "$shop" add .
git -C "$shop" -c user.name=qa -c user.email=qa@example.com -c commit.gpgsign=false -c maintenance.auto=false commit -qm "a shop"
mkdir "$dir/home"
env PATH="$hubpath" HOME="$dir/home" STANDIN_SECONDS="${STANDIN_SECONDS:-0}" ./.bin/daemon/agentinkd --data "$dir/data" --socket "$dir/s" \
  --http-listen "127.0.0.1:$port" --webdav-listen off --render off --obsidian-backup off --rex-bin off \
  >"$dir/agentinkd.log" 2>&1 &
hub=$!
for _ in $(seq 100); do "${ink[@]}" status >/dev/null 2>&1 && break; sleep 0.1; done
kill -0 "$hub" 2>/dev/null || { echo "the hub did not start:" >&2; tail -5 "$dir/agentinkd.log" >&2; exit 1; }
"${ink[@]}" project add "$shop" --slug shop
(cd "$shop" && "${ink[@]}" spec move SHP-21 Architect)
for f in "$fixtures"/decisions/*.json; do
  choice=${f%.json} choice=${choice##*-}
  id=$("${ink[@]}" --json ask "$f" --project shop | python3 -c 'import json,sys; print(json.load(sys.stdin)["question_id"])')
  curl -fsS -o /dev/null -H 'Content-Type: application/json' "$url/v1/questions/$id/answer" \
    -d "{\"question_rev\":1,\"words\":\"$choice\",\"fields\":{\"choice\":{\"kind\":\"choice\",\"value\":\"$choice\",\"confidence\":1,\"confirmed\":true}}}"
done
if [ $# -gt 0 ]; then
  "$@"
else
  echo "SHP-22 is at $url/ ; its file is $shop/docs/specs/SHP-22-tea-by-the-window.md ; Ctrl-C ends and removes it"
  wait "$hub"
fi
