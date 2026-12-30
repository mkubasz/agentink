#!/usr/bin/env bash
# INK-75: a tablet's browser through a tunnel, checked against a real hub and a real agentink-web that
# are built here and removed at the end.
#   qa.sh rehearse   free: the ready definitions and a third one with stand-ins, curl is the tablet
#   qa.sh <id>       the owner's definition <id>; the owner starts it and is the tablet
# Evidence is in .data/qa/INK-75/, without the token. Exit 1 when a clause fails or was not reached.
set -euo pipefail
trap 'echo "qa-tablet: line $LINENO failed: $BASH_COMMAND" >&2' ERR
trap 'exit 130' INT TERM
cd "$(dirname "$0")/../.."

MODE=${1:-}
python3 -c 'import sys; sys.exit(sys.version_info < (3, 11))' 2>/dev/null || { echo "qa-tablet: needs python3 3.11 or newer" >&2; exit 2; }
[[ "$MODE" =~ ^[a-z0-9][a-z0-9_-]{0,63}$ ]] || { echo "usage: just qa-tablet rehearse|<id>" >&2; exit 2; }
if [ -n "${AGENTINK_DATA:-}" ]; then OWNER_DATA=$AGENTINK_DATA
elif [ -n "${XDG_DATA_HOME:-}" ]; then OWNER_DATA=$XDG_DATA_HOME/agentink
elif [ "$(uname)" = Darwin ]; then OWNER_DATA=$HOME/.agentink
else OWNER_DATA=$HOME/.local/share/agentink; fi
# Nothing of the owner's own hub reaches the programs started here.
for name in $(compgen -v AGENTINK_ || true); do unset "$name"; done
unset XDG_DATA_HOME XDG_RUNTIME_DIR

READY=contracts/examples/tunnel
STANDINS=$PWD/desktop/shell/tunnel/testdata/bin
CLAUSES="header sign-in answer live-answer sign-out stream-end"
QA=.data/qa/INK-75
mkdir -p "$QA"
OUT=$QA/tablet-$MODE.txt
[ "$MODE" != rehearse ] || OUT=$QA/rehearsal.txt
TMP=$(cd "$(mktemp -d /private/tmp/ink-tablet.XXXXXX 2>/dev/null || mktemp -d)" && pwd -P)
mkdir -p "$TMP/bin" "$TMP/home/.standin" "$TMP/data/instance/tunnels" "$TMP/project"
FAILED=0 DONE=""
stop() { kill "$1" 2>/dev/null || true; wait "$1" 2>/dev/null || true; }
cleanup() {
  trap - ERR
  local p started=""
  for p in $(jobs -pr); do started="$p $started"; done # what is still running of what was started here
  for p in $started; do stop "$p"; done                # the hub was first, so it is stopped last
  rm -rf "$TMP"
  [ -n "$DONE" ] || echo "RESULT stopped before the end" >>"$OUT"
}
trap cleanup EXIT

note() { printf '%s %s\n' "$(date +%T)" "$*" | tee -a "$OUT"; }
verdict() { if [ "$2" = ok ]; then note "PASS $1: $3"; else FAILED=$((FAILED + 1)); note "FAIL $1: $3"; fi; }
now() { python3 -c 'import time; print(time.time())'; }
# within SECONDS COMMAND...: tries until it succeeds.
within() {
  local end=$((SECONDS + $1))
  shift
  until "$@"; do [ "$SECONDS" -lt "$end" ] || return 1; sleep 0.1; done
}

# --- the definitions

# prepare ID: the ready definition as an owner fills it in, with a stand-in as the program.
prepare() {
  sed -e "s|\"program\": \"|&$STANDINS/|" -e 's/<your tunnel>/not-for-evidence/' -e 's/<your host name>/panel.example.com/' "$READY/$1.json"
}
# compare READY OWN ID: only the program and the blanks may differ, and for tailscale the port with its host.
compare() {
  python3 - "$@" <<'PY'
import json, re, sys
ready, own = (json.load(open(p)) for p in sys.argv[1:3])
if sys.argv[3] == "tailscale" and isinstance(own.get("host"), str):
    port = (own["host"].split(":") + ["443"])[1]
    if f"--https={port}" not in own["args"]:
        sys.exit(f"the host says port {port}, the arguments do not")
    own["args"] = ["--https=443" if a == f"--https={port}" else a for a in own["args"]]
    own["host"] = ready["host"]
def differ(a, b, at):
    if isinstance(a, str) and re.fullmatch("<.*>", a) and isinstance(b, str):
        return []
    if isinstance(a, dict) and isinstance(b, dict) and a.keys() == b.keys():
        return [d for k in a if (at, k) != ("", "program") for d in differ(a[k], b[k], f"{at}.{k}" if at else k)]
    if isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        return [d for i, (x, y) in enumerate(zip(a, b)) for d in differ(x, y, f"{at}[{i}]")]
    return [] if a == b else [at or "the fields"]
if found := differ(ready, own, ""):
    sys.exit("differs in " + ", ".join(found))
PY
}

# served DEFINITION HOME: what `tailscale serve` publishes now, by the definition's own program.
served() {
  HOME=$2 python3 - "$1" <<'PY'
import json, subprocess, sys
program = json.load(open(sys.argv[1]))["program"]
out = subprocess.run([program, "serve", "status", "--json"], capture_output=True, timeout=20, check=True).stdout
# A node that never served answers null, one whose last session ended answers {}: both publish nothing.
print(json.dumps(json.loads(out) or {}, sort_keys=True))
PY
}
served_is() { [ "$(served "$1" "$2" 2>/dev/null)" = "$3" ]; }

# --- the hub

free_port() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
hub() { curl -fsS --max-time 20 --unix-socket "$TMP/s" -H 'Content-Type: application/json' "http://hub$1" "${@:2}"; }
ink() { HOME="$TMP/home" "$TMP/bin/agentink-cli" --socket "$TMP/s" "$@"; }
start_hub() {
  REMOTE=127.0.0.1:$(free_port)
  HOME="$TMP/home" "$TMP/bin/agentinkd" --data "$TMP/data" --socket "$TMP/s" --http-listen off --remote-listen "$REMOTE" \
    --webdav-listen off --render off --obsidian-backup off --rex-bin off --steward-offline >"$TMP/hub.log" 2>&1 &
  within 30 ink status >/dev/null 2>&1 || { tail -5 "$TMP/hub.log" >&2; echo "the hub did not start" >&2; exit 1; }
  ink project add "$TMP/project" --slug demo >/dev/null
  TOKEN=$(ink --json device add tablet --kind client | python3 -c 'import json, sys; print(json.load(sys.stdin)["token"])')
  (umask 077; printf %s "$TOKEN" >"$TMP/token")
}
# ask TITLE: prints the question's id.
ask() {
  printf '{"kind":"decision","title":"%s","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}' "$1" >"$TMP/question.json"
  ink --json ask "$TMP/question.json" --project demo | python3 -c 'import json, sys; print(json.load(sys.stdin)["question_id"])'
}
# answered ID: whether the device "tablet" has answered it.
answered() {
  hub "/v1/questions/$1" | python3 -c '
import json, sys
answer = json.load(sys.stdin).get("answer") or {}
sys.exit(answer.get("source", {}).get("device") != "tablet")'
}

# --- the gateway, as its log tells

# logged FACT [TIME]: signed-in | signed-out | stream-end (a stream open from before TIME until the sign-out).
logged() {
  python3 - "$WEBLOG" "$@" <<'PY'
import datetime, json, sys
path, fact, *rest = sys.argv[1:]
lines = []
for raw in open(path):
    try:
        line = json.loads(raw)
    except ValueError:  # the last line while it is written
        continue
    line["end"] = datetime.datetime.fromisoformat(line["time"]).timestamp()
    lines.append(line)
def signs(outcome):
    return [l for l in lines if l["msg"] == "gateway: sign-in" and l["outcome"] == outcome and l["visitor"]]
if fact == "stream-end":
    out = [l["end"] - l["response"]["duration_ms"] / 1000 for l in lines if l["msg"] == "access" and l["request"]["path"] == "/logout"]
    streams = [l for l in lines if l["msg"] == "access_stream"]
    ok = out and any(s["end"] - s["response"]["stream_duration_ms"] / 1000 < float(rest[0]) and s["end"] >= out[-1] - 0.002 for s in streams)
else:
    ok = signs({"signed-in": "accepted", "signed-out": "signed out"}[fact])
sys.exit(not ok)
PY
}

# --- the tablet: curl in the rehearsal, a person with <id>

tablet() { curl -sS --max-time 20 -H "Host: $ADDRESS" -H "Origin: https://$ADDRESS" -H "$HEADER: qa" -H 'X-Forwarded-For: 203.0.113.7' -H "@$TMP/cookie" "$@"; }
code() { tablet -o /dev/null -w '%{http_code}' "$@"; }
person() { [ "$MODE" = rehearse ] || printf '\n>>> On the tablet: %s\n' "$*"; }
act() {
  [ "$MODE" = rehearse ] || return 0
  case "$1" in
    sign-in)
      : >"$TMP/cookie"
      tablet -D - -o /dev/null --data-urlencode "token@$TMP/token" "$GATE/login" |
        tr -d '\r' | sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\);.*/Cookie: \1/p' >"$TMP/cookie.new"
      mv "$TMP/cookie.new" "$TMP/cookie" ;;
    answer)
      code -H 'Content-Type: application/json' -d '{"question_rev":1,"fields":{},"words":"yes"}' "$GATE/v1/questions/$2/answer" >/dev/null ;;
    open-stream)
      tablet -N --max-time 600 "$GATE/v1/events" >"$TMP/events" 2>/dev/null &
      within "$STEP" test -s "$TMP/events" ;;
    see) within "$STEP" grep -q "$2" "$TMP/events" ;;
    sign-out) code -X POST "$GATE/logout" >/dev/null ;;
  esac
}

# clause NAME ok|bad DETAIL
clause() {
  echo "$1 $2" >>"$TMP/clauses"
  if [ -n "$LEFT_OUT" ]; then note "  without the $LEFT_OUT, $1: $2"; else verdict "$ID $1" "$2" "$3"; fi
}
check() { # NAME DETAIL COMMAND...
  local name=$1 detail=$2
  shift 2
  if within "$STEP" settled "$@" && "$@"; then clause "$name" ok "$detail"; else clause "$name" bad "not seen: $detail$(running || echo "; agentink-web ended: $(why)")"; return 1; fi
}
# why: the last line of the gateway's log. With the owner's definition it may quote an argument, so only the terminal gets it.
why() { if [ "$MODE" = rehearse ]; then tail -1 "$WEBLOG"; else tail -1 "$WEBLOG" >&2; echo "the terminal says why"; fi; }
running() { kill -0 "$WEB" 2>/dev/null; }
# settled COMMAND...: it succeeds, or agentink-web has ended and it never will.
settled() { "$@" || ! running; }

# steps: what the tablet does and what must be seen of it. It stops at the first clause that later ones need.
steps() {
  local got first second asked
  got=$(curl -sS --max-time 20 -o /dev/null -w '%{http_code}' "$GATE/login" || true)
  if [ "$got" = 403 ]; then clause header ok "a local request without $HEADER gets 403"; else clause header bad "a local request without $HEADER gets $got"; fi

  first=$(ask "Is this the first question?")
  person "open https://$ADDRESS/ , sign in with this token, and leave the panel open: $TOKEN"
  act sign-in || true
  check sign-in "a sign-in with a visitor address" logged signed-in || return 0
  if [ "$MODE" = rehearse ]; then
    got=$(code -H 'Content-Type: application/json' -d '{}' "$GATE/v1/missions" || true)
    if [ "$got" = 403 ]; then clause launch ok "a launch gets 403"; else clause launch bad "a launch gets $got"; fi
  fi
  [ "$LEFT_OUT" = "event stream" ] || act open-stream || true
  person "answer the first question in the Inbox."
  act answer "$first" || true
  check answer "the first question is answered by the device tablet" answered "$first" || return 0

  asked=$(now)
  second=$(ask "Is this the second question, without a reload?")
  person "the second question shows up by itself; answer it without a reload."
  if ! act see "$second"; then
    clause live-answer bad "the open event stream never told of the second question"
    return 0
  fi
  act answer "$second" || true
  check live-answer "a question asked only then is answered by the device tablet" answered "$second" || return 0

  person "keep the panel open, open https://$ADDRESS/login in a second tab and sign out there."
  [ "$LEFT_OUT" = sign-out ] || act sign-out || true
  check sign-out "a sign-out" logged signed-out || true
  STEP=$SOON check stream-end "one event stream, open since before the second question, ended with the sign-out" logged stream-end "$asked" || true
}

# session ID [LEFT_OUT]: agentink-web with one definition, and every clause of it.
session() {
  ID=$1 LEFT_OUT=${2:-}
  local file=$TMP/data/instance/tunnels/$ID.json home=$TMP/home out=$TMP/web.out name before=""
  [ "$MODE" = rehearse ] || home=$HOME # the vendor's program is signed in there
  WEBLOG=$TMP/web.log
  HEADER=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["require_header"])' "$file")
  : >"$TMP/clauses" >"$out" >"$TMP/events"
  [ "$ID" != tailscale ] || before=$(served "$file" "$home" 2>/dev/null) || true
  HOME=$home AGENTINK_DATA="$TMP/data" AGENTINK_LOG_LEVEL=debug AGENTINK_LOG_FORMAT=json \
    "$TMP/bin/agentink-web" --tunnel "$ID" --tunnel-listen 127.0.0.1:0 --tunnel-hub "http://$REMOTE" >"$out" 2>"$WEBLOG" &
  WEB=$!
  if [ "$MODE" != rehearse ]; then tail -n +1 -f "$out" & fi
  within 30 settled grep -q '(gateway ' "$out" || true
  if ! grep -q '(gateway ' "$out"; then
    clause start bad "$(why)"
  else
    ADDRESS=$(sed -n 's|.* at https://\([^/]*\)/ once .*|\1|p' "$out")
    GATE=$(sed -n 's|.*(gateway \([^,]*\),.*|\1|p' "$out")
    steps
  fi
  for name in $CLAUSES; do grep -q "^$name " "$TMP/clauses" || clause "$name" bad "not reached"; done
  stop "$WEB"
  if [ "$ID" = tailscale ]; then
    if [ -z "$before" ]; then clause serve-status bad "\`serve status --json\` gave no answer before the session"
    elif within 10 served_is "$file" "$home" "$before"; then clause serve-status ok "\`serve status --json\` is the same before and after"
    else clause serve-status bad "\`serve status --json\` is not the same before and after; compare it by hand"; fi
  fi
}
# misses WHAT CLAUSES: the same session without WHAT has to fail in exactly these clauses.
misses() {
  local bad
  STEP=3 SOON=1
  session third "$1"
  bad=$(sed -n 's/ bad$//p' "$TMP/clauses" | xargs)
  if [ "$bad" = "$2" ]; then verdict "left-out $1" ok "is noticed, and nothing else fails"; else verdict "left-out $1" bad "failed clauses: ${bad:-none}"; fi
}

# --- the two ways to run

# take ID: copies the owner's definition and holds it against the ready one with the same id.
take() {
  local own=$OWNER_DATA/instance/tunnels/$1.json copy=$TMP/data/instance/tunnels/$1.json bad
  [ -f "$own" ] || { echo "$own does not exist; docs/architecture/remote-access.md says how to copy a ready one" >&2; exit 1; }
  cp "$own" "$copy"
  if [ -f "$READY/$1.json" ]; then
    if bad=$(compare "$READY/$1.json" "$copy" "$1" 2>&1); then verdict "$1 definition" ok "differs only where it may"; else verdict "$1 definition" bad "$bad"; fi
  else
    note "no ready definition has the id $1, so nothing to compare with"
  fi
}

rehearse() {
  local tunnels id bad
  STEP=20 SOON=20
  OWNER_DATA=$TMP/owner tunnels=$TMP/owner/instance/tunnels
  mkdir -p "$tunnels"
  prepare tailscale >"$tunnels/tailscale.json"
  prepare cloudflare >"$tunnels/cloudflare.json"
  printf '{"program":"%s","args":["--to=127.0.0.1:{port}","--name={host}"],"host":"panel.example.com:8443","require_header":"X-Checked-By"}' \
    "$STANDINS/third" >"$tunnels/third.json"

  python3 - "$tunnels/tailscale.json" "$TMP" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
json.dump(d | {"args": ["serve", "--https=8443", "{target}"], "host": "mac.example.ts.net:8443"}, open(sys.argv[2] + "/port.json", "w"))
json.dump(d | {"args": ["funnel", "--https=443", "{target}"]}, open(sys.argv[2] + "/changed.json", "w"))
PY
  if compare "$READY/tailscale.json" "$TMP/port.json" tailscale; then verdict "another port" ok "is allowed with its host"; else verdict "another port" bad "is refused"; fi
  if bad=$(compare "$READY/tailscale.json" "$TMP/changed.json" tailscale 2>&1); then verdict "a changed argument" bad "was not noticed"; else verdict "a changed argument" ok "is noticed: $bad"; fi

  for id in tailscale cloudflare third; do
    take "$id"
    session "$id"
  done

  if grep -q not-for-evidence "$OUT"; then verdict "the definitions' arguments" bad "are in this file"; else verdict "the definitions' arguments" ok "are not in this file"; fi

  misses sign-out "sign-out stream-end"
  misses "event stream" "live-answer sign-out stream-end"
}

with_owner() {
  STEP=900 SOON=20
  take "$MODE"
  session "$MODE"
}

echo "qa-tablet $MODE, $(date '+%F %T'), $(git describe --always --dirty 2>/dev/null || echo unknown), $(uname -sm)" >"$OUT"
for program in agentinkd agentink-cli agentink-web; do "${GO:-go}" build -o "$TMP/bin/$program" "./cmd/$program"; done
start_hub
if [ "$MODE" = rehearse ]; then rehearse; else with_owner; fi
if grep -qF "$TOKEN" "$OUT"; then verdict "the token" bad "is in this file"; fi
DONE=1
if [ "$FAILED" = 0 ]; then note "RESULT all clauses passed"; else note "RESULT $FAILED failed"; exit 1; fi
