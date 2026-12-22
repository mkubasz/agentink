#!/usr/bin/env bash
# INK-19 task 1: what the plan assumes about Linux, measured on an OrbStack machine.
# `rehearse` is free: it starts programs on the Mac's own loopback only and writes
# nothing in the repository but .bin/agentink-cli-linux-*. The other steps create the machine or
# need the owner's Claude login, so the owner starts them: create, login, run, delete.
set -Eeuo pipefail
trap 'echo "qa-host-probe: line $LINENO failed: $BASH_COMMAND" >&2' ERR
trap 'exit 130' INT TERM
export PATH="$PATH:$HOME/go/bin"
cd "$(dirname "$0")/../.."
VM=ink19-vps # fixed on purpose: create runs as root in it and delete removes it
ACCOUNT=vps
QA=$PWD/.data/qa/INK-19
KEY=$QA/probe-key
OUT=$QA/linux-$(date +%F).txt
HUB_PORT=18099  # the stand-in hub, on the Mac's loopback
VM_PORT=8099    # where the tunnel puts it on the machine
CUT=90          # seconds without a single packet
mkdir -p "$QA"
TMP=$(mktemp -d /private/tmp/ink-hostprobe.XXXXXX)
PIDS=()
CUT_ON=""
REMOTE=""
FAILED=0
cleanup() {
  trap - ERR
  [ -z "$CUT_ON" ] || restore || true
  # What a run left on the machine, when it did not get to its own end.
  [ -z "$REMOTE" ] || vm 'pkill -x hostprobe; pkill -f "[f]akehub.py"; pkill -f "[v]m-gate.sh"; pkill -x just; pkill -x go; true' 2>/dev/null || true
  for p in ${PIDS[@]+"${PIDS[@]}"}; do kill -CONT "$p" 2>/dev/null || true; kill "$p" 2>/dev/null || true; wait "$p" 2>/dev/null || true; done
  rm -rf "$TMP"
}
trap cleanup EXIT

note() { printf '%s %s\n' "$(date +%T)" "$*" | tee -a "$OUT"; }
# verdict NAME ok|bad DETAIL: one line for each thing the plan rests on.
verdict() { if [ "$2" = ok ]; then note "PASS $1: $3"; else FAILED=$((FAILED + 1)); note "FAIL $1: $3"; fi; }

SSH_OPTS=(-F /dev/null -p 2222 -i "$KEY" -o IdentitiesOnly=yes -o ForwardAgent=no
  -o "UserKnownHostsFile=$QA/probe-known-hosts" -o StrictHostKeyChecking=accept-new
  -o ConnectTimeout=10 -o LogLevel=ERROR)
TARGET=$ACCOUNT@$VM.orb.local
vm() { ssh "${SSH_OPTS[@]}" "$TARGET" "bash -lc $(printf %q "$1")"; }
root() { orb -m "$VM" -u root bash -c "$1"; }
copy() { COPYFILE_DISABLE=1 tar --no-xattrs -cf - -C "$(dirname "$1")" "$(basename "$1")" | ssh "${SSH_OPTS[@]}" "$TARGET" "tar xf - -C $2"; }
wait_ssh() { for _ in $(seq 1 60); do vm true 2>/dev/null && return 0; sleep 1; done; return 1; }

# Both families: the machine has an IPv6 address too, and ssh falls back to it.
cut_net() {
  CUT_ON=1
  root "for t in iptables ip6tables; do \$t -I INPUT -p tcp --dport 2222 -j DROP; \$t -I OUTPUT -p tcp --sport 2222 -j DROP; done"
}
restore() {
  root "for t in iptables ip6tables; do \$t -D INPUT -p tcp --dport 2222 -j DROP; \$t -D OUTPUT -p tcp --sport 2222 -j DROP; done"
  CUT_ON=""
}
# client_alive off | on: what `agentink-cli host install` will ask the owner to set. A knock
# on the forwarded port puts sshd's check off, so the interval has to be shorter
# than the longest pause between two reconnects (10 s less a fifth).
client_alive() {
  if [ "$1" = on ]; then
    root "printf 'ClientAliveInterval 5\nClientAliveCountMax 3\n' >/etc/ssh/sshd_config.d/20-alive.conf; systemctl restart ssh"
  else
    root "rm -f /etc/ssh/sshd_config.d/20-alive.conf; systemctl restart ssh"
  fi
  wait_ssh
  local want=0 got
  [ "$1" = off ] || want=5
  got=$(root "sshd -T | sed -n 's/^clientaliveinterval //p'")
  [ "$got" = "$want" ] || { echo "sshd runs with ClientAliveInterval $got, not $want" >&2; return 1; }
}
# tunnel LOG: what launchd will do, start ssh again whenever it ends.
tunnel() {
  while :; do
    echo "$(date +%s) ssh starts" >>"$1"
    ssh "${SSH_OPTS[@]}" -N -o ExitOnForwardFailure=yes -o ServerAliveInterval=15 -o ServerAliveCountMax=3 \
      -R "127.0.0.1:$VM_PORT:127.0.0.1:$HUB_PORT" "$TARGET" >>"$1" 2>&1 &
    child=$!
    trap 'kill "$child" 2>/dev/null; exit 0' TERM
    wait "$child" || true
    echo "$(date +%s) ssh ended" >>"$1"
    sleep 5
  done
}
# after LOG TIME PATTERN LIMIT: seconds from TIME to the first later line with PATTERN.
after() {
  local i at
  for ((i = 0; i < $4; i++)); do
    at=$(awk -v t="$2" -v p="$3" '$1 >= t && index($0, p) { print $1; exit }' "$1")
    [ -z "$at" ] || { echo $((at - $2)); return 0; }
    sleep 1
  done
  return 1
}

build() {
  just build-linux >/dev/null
  (cd e2e/hostprobe && go build -o "$TMP/hostprobe" . &&
    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o "$TMP/hostprobe-linux" .)
}
serve() {
  [ -x "$TMP/hostprobe" ] || (cd e2e/hostprobe && go build -o "$TMP/hostprobe" .)
  "$TMP/hostprobe" serve "127.0.0.1:$HUB_PORT" >"$TMP/serve.log" & SERVE=$!
  PIDS+=("$SERVE")
}

rehearse() {
  echo "rehearsal: the Mac only, no machine, no Claude"
  for f in e2e/hostprobe/*.sh; do bash -n "$f"; done
  build
  serve
  "$TMP/hostprobe" watch "127.0.0.1:$HUB_PORT" >"$TMP/watch.log" & PIDS+=("$!")
  after "$TMP/watch.log" 0 "got SERVING" 10 >/dev/null
  t=$(date +%s); kill -USR1 "$SERVE"
  after "$TMP/watch.log" "$t" "got NOT_SERVING" 5 >/dev/null
  echo "stream: opens, carries a later message"
  t=$(date +%s); kill -STOP "$SERVE"
  gone=$(after "$TMP/watch.log" "$t" "broken" 45)
  t=$(date +%s); kill -CONT "$SERVE"
  back=$(after "$TMP/watch.log" "$t" "open" 30)
  echo "stream: a silent peer is noticed after $gone s, the stream is back after $back s"
  python3 e2e/hostprobe/fakehub.py "$TMP/h.sock" "$TMP/h.jsonl" & PIDS+=("$!")
  for _ in $(seq 1 50); do [ -S "$TMP/h.sock" ] && break; sleep 0.1; done
  go build -o "$TMP/agentink-cli" ./cmd/agentink-cli # not `just build`: the agentink-cli in the owner's PATH is bin/agentink-cli
  REX_BLOCK=block:rehearsal AGENTINK_SOCKET="$TMP/h.sock" "$TMP/agentink-cli" hook claude \
    <cmd/agentink-cli/testdata/hooks/claude/"$(ls cmd/agentink-cli/testdata/hooks/claude | head -1)" >/dev/null
  grep -q 'block:rehearsal' "$TMP/h.jsonl"
  echo "hook: an event and its block reach the stand-in hub"
  orb create --help | grep -q -- --isolated
  echo "rehearsal: ok"
}

create() {
  if orb list 2>/dev/null | grep -q "^$VM "; then echo "$VM exists already"; else
    note "creating $VM: Ubuntu 24.04, isolated, 4 GB, 4 processors"
    orb create --isolated --memory 4G --cpus 4 -u "$ACCOUNT" ubuntu:24.04 "$VM"
  fi
  [ -f "$KEY" ] || ssh-keygen -q -t ed25519 -N '' -C ink19-probe -f "$KEY"
  orb -m "$VM" -u root bash -c "$(cat e2e/hostprobe/vm-setup.sh)" vm-setup "$ACCOUNT" <"$KEY.pub"
  rm -f "$QA/probe-known-hosts"
  wait_ssh || { echo "no ssh to $TARGET:2222" >&2; exit 1; }
  build
  vm 'mkdir -p ~/.local/bin'
  ssh "${SSH_OPTS[@]}" "$TARGET" 'cat >~/.local/bin/agentink-cli && chmod +x ~/.local/bin/agentink-cli' <.bin/agentink-cli-linux-arm64
  ssh "${SSH_OPTS[@]}" "$TARGET" 'cat >~/.local/bin/hostprobe && chmod +x ~/.local/bin/hostprobe' <"$TMP/hostprobe-linux"
  copy e2e/hostprobe/vm-tools.sh /tmp; copy e2e/hostprobe/vm-gate.sh /tmp; copy e2e/hostprobe/fakehub.py /tmp
  vm 'bash /tmp/vm-tools.sh' | tail -3 | tee -a "$OUT"
  vm 'AGENTINK_BIN=$HOME/.local/bin/agentink-cli agentink-cli hook install --claude' | tail -3
  note "$VM is ready; next: just qa-host-probe login"
}

login() {
  echo "Log in to Claude Code, accept the folder, then type /exit. Send no prompt."
  ssh -t "${SSH_OPTS[@]}" "$TARGET" 'cd ~/probe && exec ~/.local/bin/claude'
}

check_rex() {
  note "rex: $(vm 'rex version' | head -1); rex.socket $(vm 'systemctl --user is-enabled rex.socket' || true), linger $(root "loginctl show-user $ACCOUNT -p Linger --value")"
  # A session made over ssh keeps running after every ssh connection is gone.
  vm 'rex kill tick >/dev/null 2>&1; rm -f ~/probe/tick; rex new tick -- bash -c "while :; do date +%s >>~/probe/tick; sleep 1; done" >/dev/null'
  sleep 60
  local age
  age=$(root "echo \$((\$(date +%s) - \$(tail -1 /home/$ACCOUNT/probe/tick)))")
  if [ "$age" -le 3 ]; then verdict rex-after-logout ok "the program still writes 60 s after ssh ended"
  else verdict rex-after-logout bad "the program stopped $age s ago"; fi
  # Input from a process outside the pane, which is how the daemon wakes an agent.
  local ids b s got
  ids=$(vm 'rex new cat --json -- cat')
  s=$(printf '%s' "$ids" | python3 -c 'import json,sys; print(json.load(sys.stdin)["session_id"])')
  b=$(printf '%s' "$ids" | python3 -c 'import json,sys; print(json.load(sys.stdin)["initial_windows"][0]["block_ids"][0])')
  vm "rex --autostart=false send --session $b --block $b probe-text && rex --autostart=false send-key --session $b --block $b enter && sleep 1" || true
  got=$(vm "rex capture --session $b --block $b --trim" | grep -c probe-text || true)
  if [ "$got" = 2 ]; then verdict rex-send ok "text and Enter reached the pane by --session <block> --block <block>"
  else verdict rex-send bad "expected the text twice (typed and echoed), got $got"; fi
  vm "rex kill $s" >/dev/null 2>&1 || true
}

check_reboot() {
  orb restart "$VM"
  sleep 20
  # Nobody has logged in yet: the service has to be there by itself.
  local up
  up=$(root "sudo -u $ACCOUNT XDG_RUNTIME_DIR=/run/user/\$(id -u $ACCOUNT) systemctl --user is-active rex.socket" || true)
  if [ "$up" = active ]; then verdict rex-after-reboot ok "rex.socket is active before any login"
  else verdict rex-after-reboot bad "rex.socket is '$up' before any login"; fi
  wait_ssh
  note "INFO sessions after the reboot: $(vm 'rex ls' 2>&1 | tr '\n' ';')"
  root "test -s /home/$ACCOUNT/probe/tick" || { note "INFO no program from before the reboot: run rex first"; return 0; }
  local age
  age=$(root "echo \$((\$(date +%s) - \$(tail -1 /home/$ACCOUNT/probe/tick)))")
  note "INFO the program from before the reboot wrote last $age s ago (over 10: it did not come back)"
  vm 'rex kill tick' >/dev/null 2>&1 || true
}

# ends NAME: the events the stand-in hub got for one Claude session.
ends() { vm "cat ~/probe/$1.jsonl 2>/dev/null" | python3 -c '
import json, sys
rows = [json.loads(l) for l in sys.stdin if l.strip()]
acts = [r for r in rows if r["path"].endswith("/activity")]
blocks = {r["rex_block"] for r in rows if r["rex_block"]}
print(" ".join(r["kind"] or "-" for r in acts) or "nothing", "| block", " ".join(blocks) or "none")'; }
hub_for() { # a fresh stand-in hub for NAME, on its own socket
  vm "rm -f ~/probe/$1.jsonl ~/probe/$1.sock; touch ~/probe/$1.jsonl; nohup python3 /tmp/fakehub.py ~/probe/$1.sock ~/probe/$1.jsonl >/dev/null 2>&1 & sleep 1"
}
started() { for _ in $(seq 1 30); do vm "grep -q session_start ~/probe/$1.jsonl" && return 0; sleep 1; done; return 1; }

check_claude() {
  local how r b r_before
  for how in close ssh kill9; do
    hub_for "$how"
    if [ "$how" = ssh ]; then
      ssh -tt "${SSH_OPTS[@]}" "$TARGET" "stty cols 120 rows 40; cd ~/probe && AGENTINK_SOCKET=\$HOME/probe/ssh.sock ~/.local/bin/claude" < <(sleep 120) >/dev/null 2>&1 & r=$!
      PIDS+=("$r")
    else
      b=$(vm "cd ~/probe && rex new claude-$how --json --env AGENTINK_SOCKET=\$HOME/probe/$how.sock -- \$HOME/.local/bin/claude" |
        python3 -c 'import json,sys; print(json.load(sys.stdin)["initial_windows"][0]["block_ids"][0])')
    fi
    started "$how" || { verdict "claude-$how" bad "no session_start in 30 s: is Claude logged in and ~/probe trusted?"; continue; }
    sleep 3
    # Claude has to be alive until the action, or its own exit would count.
    r_before=$(ends "$how")
    if [[ $r_before == *session_end* ]] || ! vm 'pgrep -x claude >/dev/null'; then
      verdict "claude-$how" bad "Claude had ended before the action: $r_before"; continue
    fi
    case $how in
      close) vm "rex block close --session $b $b" ;;
      ssh) kill -9 "$r" ;;
      kill9) vm 'pkill -9 -x claude; sleep 1; ! pgrep -x claude >/dev/null' || { verdict claude-kill9 bad "Claude survived kill -9"; continue; } ;;
    esac
    sleep 10
    r=$(ends "$how")
    case $how in
      close) if [[ $r == *session_end* && $r == *"$b"* ]]; then verdict claude-close ok "closing the pane: $r"
        else verdict claude-close bad "closing the pane: $r, the pane was $b"; fi ;;
      ssh) if [[ $r == *session_end* ]]; then verdict claude-ssh ok "the ssh client is killed, which closes the connection (a silent loss is another case): $r"; else verdict claude-ssh bad "the ssh client is killed: $r"; fi ;;
      kill9) note "INFO claude-kill9: $r (no session_end is expected; the daemon asks Rex)" ;;
    esac
  done
  vm 'rex kill claude-close; rex kill claude-kill9; pkill -f "[f]akehub.py"' >/dev/null 2>&1 || true
}

check_tunnel() {
  serve
  # OrbStack's own SSH port first: does it carry -R into an isolated machine?
  ssh -N -o ForwardAgent=no -o ExitOnForwardFailure=yes -R "127.0.0.1:8098:127.0.0.1:$HUB_PORT" "$ACCOUNT@$VM@orb" >"$TMP/orb-ssh.log" 2>&1 & local o=$!
  PIDS+=("$o")
  sleep 5
  vm 'timeout 10 hostprobe watch 127.0.0.1:8098' >"$TMP/orb-watch.log" 2>/dev/null || true # watch ends only by the timeout
  if grep -q open "$TMP/orb-watch.log"; then note "INFO ssh -R through OrbStack's port: works"
  else note "INFO ssh -R through OrbStack's port: no ($(tail -1 "$TMP/orb-ssh.log"))"; fi
  kill "$o" 2>/dev/null || true

  local alive t gone back held free
  for alive in off on; do
    client_alive "$alive"
    tunnel "$TMP/tunnel-$alive.log" & PIDS+=("$!"); local loop=$!
    # The client runs under orb, so cutting ssh does not cut the watcher.
    orb -m "$VM" -u "$ACCOUNT" "/home/$ACCOUNT/.local/bin/hostprobe" watch "127.0.0.1:$VM_PORT" >"$TMP/watch-$alive.log" 2>&1 & PIDS+=("$!"); local w=$!
    after "$TMP/watch-$alive.log" 0 open 60 >/dev/null || { verdict "tunnel-$alive" bad "the stream never opened"; kill "$loop" "$w"; vm 'pkill -x hostprobe' || true; continue; }
    if [ "$alive" = off ]; then
      sleep 300
      t=$(date +%s); kill -USR1 "$SERVE"
      if [ "$(grep -c open "$TMP/watch-off.log")" = 1 ] && after "$TMP/watch-off.log" "$t" got 10 >/dev/null; then
        verdict stream-idle ok "idle for 5 minutes, then a message arrived on the same stream"
      else verdict stream-idle bad "$(tail -3 "$TMP/watch-off.log" | tr '\n' ';')"; fi
    fi
    t=$(date +%s); cut_net
    if vm true 2>/dev/null; then verdict "cut-$alive" bad "a new ssh gets through the cut, so nothing below counts"; restore; kill "$loop" "$w"; vm 'pkill -x hostprobe' || true; continue; fi
    gone="" free=""
    while [ $(($(date +%s) - t)) -lt "$CUT" ]; do
      [ -n "$gone" ] || gone=$(after "$TMP/watch-$alive.log" "$t" broken 1 || true)
      [ -n "$free" ] || { held=$(root "ss -Hltn 'sport = :$VM_PORT' | wc -l"); [ "$held" != 0 ] || free=$(($(date +%s) - t)); }
      sleep 1
    done
    t=$(date +%s); restore
    back=$(after "$TMP/watch-$alive.log" "$t" open 900 || echo none)
    note "INFO tunnel-$alive: the stream broke after ${gone:-more than $CUT} s; the port was seen free ${free:-more than $CUT} s after the cut"
    if [ "$alive" = on ] && [ -z "$free" ]; then verdict tunnel-on bad "ClientAlive did not free the port in $CUT s"
    elif [ "$back" != none ] && [ "$back" -le 120 ]; then verdict "tunnel-$alive" ok "ClientAlive $alive: the stream is back $back s after the network"
    elif [ "$alive" = off ]; then note "INFO tunnel-off: back after $back s (limit 120): ClientAliveInterval is required"
    else verdict tunnel-on bad "back after $back s, the limit is 120"; fi
    kill "$loop" "$w" 2>/dev/null || true
    vm 'pkill -x hostprobe' || true
    sleep 2
  done
  { grep -h 'forwarding failed\|ssh ended' "$TMP"/tunnel-*.log || true; } | tail -5 | while read -r l; do note "INFO tunnel log: $l"; done
}

check_gate() {
  git bundle create -q "$TMP/agentink.bundle" HEAD main
  copy "$TMP/agentink.bundle" /tmp
  copy e2e/hostprobe/vm-gate.sh /tmp
  local go lint node typst uv
  go=$(go env GOVERSION | sed 's/^go//')
  lint=$(golangci-lint version | sed -n 's/.*version \([0-9.]*\).*/\1/p')
  node=$(node --version | tr -d v)
  typst=$(typst --version | awk '{print $2}')
  uv=$(uv --version | awk '{print $2}')
  local since; since=$(root "date '+%F %T'")
  local log rc; log=$QA/linux-gate-$(date +%F).log
  vm "bash /tmp/vm-gate.sh /tmp/agentink.bundle $go $lint $node $typst $uv 2>&1" >"$log" || true
  # An out-of-memory kill may take the account's service manager, and every Rex session with it.
  note "INFO user manager killed for memory: $(root "journalctl -u user@\$(id -u $ACCOUNT).service --since '$since' | grep -c 'Main process exited, code=killed' || true") times"
  rc=$(sed -n 's/^gate: exit //p' "$log")
  if [ "$rc" = 0 ]; then verdict gate-4gb ok "$(grep '^gate: .* s,' "$log")"
  else verdict gate-4gb bad "exit ${rc:-none}; $log"; fi
  rc=$(sed -n 's/^gate with -p=2: exit //p' "$log")
  if [ "$rc" = 0 ]; then verdict gate-4gb-p2 ok "$(grep '^gate with -p=2: .* s,' "$log")"
  elif [ -n "$rc" ]; then verdict gate-4gb-p2 bad "exit $rc; $log"; fi
  note "INFO memory killer, since the machine started: $(root "sed -n 's/^oom_kill //p' /sys/fs/cgroup/memory.events") times"
  rc=$(sed -n 's/^rex rehearsal: exit //p' "$log")
  if [ "$rc" = 0 ]; then verdict rex-runtime ok "just smoke-rex-rehearsal on Linux: start, focus, stop, natural end"
  else verdict rex-runtime bad "exit ${rc:-none}; $log"; fi
}

run() {
  REMOTE=1
  touch "$OUT"
  local from; from=$(wc -l <"$OUT")
  note "=== run on $VM: $(root 'uname -srm')"
  local steps=(rex claude tunnel gate reboot)
  [ $# -eq 0 ] || steps=("$@")
  for s in "${steps[@]}"; do "check_$s"; done
  note "=== end"
  tail -n "+$((from + 1))" "$OUT" | grep -E ' (PASS|FAIL) ' || true
  [ "$FAILED" = 0 ] || { echo "$FAILED failed"; exit 1; }
}

delete() { orb delete "$VM"; rm -f "$KEY" "$KEY.pub" "$QA/probe-known-hosts"; }

step=${1:-rehearse}; [ $# -eq 0 ] || shift
case $step in
  rehearse | create | login | run | delete) "$step" "$@" ;;
  *) echo "qa-host-probe: rehearse, create, login, run [rex|claude|tunnel|gate|reboot] or delete" >&2; exit 2 ;;
esac
