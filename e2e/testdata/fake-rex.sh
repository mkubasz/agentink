#!/bin/sh
D="$(dirname "$0")/rex"
mkdir -p "$D"
field() { sed -n 's/.*"'"$1"'":"\([^"]*\)".*/\1/p' "$2" | head -n 1; }
case "$*" in
*session.list_blocks*)
  printf '{"blocks":['
  sep=
  for f in "$D"/b*.pane; do
    [ -f "$f" ] || continue
    B=$(basename "$f" .pane)
    [ -f "$D/$B.closed" ] && continue
    printf '%s%s' "$sep" "$(cat "$f")"
    sep=,
  done
  echo ']}' ;;
*session.list*)
  if [ -f "$D/session" ]; then echo "{\"sessions\":[{\"session_id\":\"session:s\",\"label\":\"$(cat "$D/session")\"}]}"; else echo '{"sessions":[]}'; fi ;;
*session.create*|*session.new_window*)
  N=$(ls "$D" | grep -c '^launch')
  cat >"$D/launch.$N.part"
  touch "$D/asked.$N"
  while [ -f "$D/hold" ]; do sleep 0.1; done
  sed -n 's/.*"label":"\(agentink[^"]*\)".*/\1/p' "$D/launch.$N.part" | head -n 1 >"$D/session.new"
  [ -s "$D/session.new" ] && mv "$D/session.new" "$D/session"
  field cwd "$D/launch.$N.part" >"$D/b$N.cwd"
  echo "{\"block_id\":\"block:b$N\",\"label\":\"$(field window_label "$D/launch.$N.part")\",\"window_id\":\"window:w$N\"}" >"$D/b$N.pane"
  mv "$D/launch.$N.part" "$D/launch.$N.json"
  case "$*" in
  *session.create*) echo "{\"session_id\":\"session:s\",\"initial_windows\":[{\"window_id\":\"window:w$N\",\"block_ids\":[\"block:b$N\"],\"revision\":1}]}" ;;
  *) echo "{\"window_id\":\"window:w$N\",\"block_ids\":[\"block:b$N\"],\"revision\":1}" ;;
  esac ;;
*block.method*)
  B=$(sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  if [ -f "$D/$B.closed" ]; then echo 'Error: stream response "control-2" failed: block not found: block:'$B' (status=404 code=not_found)' >&2; exit 3; fi
  if [ -f "$D/$B.process" ]; then cat "$D/$B.process"; else echo '{"last_exit":null,"foreground":{"name":"claude"},"child":{"pid":'"${REX_CHILD:-$PPID}"',"name":"claude","cwd":"'"$(cat "$D/$B.cwd" 2>/dev/null)"'"}}'; fi ;;
*block.event*)
  IN=$(cat)
  B=$(echo "$IN" | sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  echo "$IN" >>"$D/$B.typed" ;;
*block.close*)
  B=$(sed 's/.*"block_id":"block:\([a-z0-9]*\)".*/\1/')
  touch "$D/$B.closed"
  echo '{"revision":4}' ;;
esac
