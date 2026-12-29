# spec-flow — the shell contract. Source it at the top of every Bash block that
# touches the flow (shell state does not persist between tool calls):
#
#   FLOW=$(git rev-parse --show-toplevel 2>/dev/null)/.claude/skills/spec-flow/scripts/flow.sh
#   [ -f "$FLOW" ] || FLOW=~/.claude/skills/spec-flow/scripts/flow.sh; . "$FLOW"
#
# Sourcing runs the preamble; the functions are the contract. bash and zsh.
# zsh traps: `status` is read-only, a `case` inside $( ) does not parse, an
# unmatched glob fails the command — so nothing here globs, and nothing is
# written with `sed -i` (BSD and GNU disagree about its argument).

REPO=$(git rev-parse --show-toplevel 2>/dev/null || pwd); REPO_NAME=$(basename "$REPO")
SPEC_ROOT="${SPEC_FLOW_ROOT:-$REPO/docs/specs}"
VAULT="${SPEC_VAULT:-Manager}"; BOARD=Boards/Pipeline.md
VAULT_DIR="${SPEC_VAULT_DIR:-$HOME/Library/Mobile Documents/com~apple~CloudDocs/$VAULT/$VAULT}"   # the vault's folder on disk, read when the CLI is not
OBS_BIN="$(command -v obsidian || echo /Applications/Obsidian.app/Contents/MacOS/obsidian)"
BRANCH=$(git -C "$REPO" branch --show-current 2>/dev/null || echo '-')
BTAG=$(printf '%s' "$BRANCH" | tr '/' '-')       # feature/x -> feature-x
NOW=$(date '+%Y-%m-%d %H:%M'); TODAY=$(date '+%Y-%m-%d')
FOLD=${FOLD:-0}                                  # 1 in /spec and the actor commands: they may fold a legacy folder
# vault: the notes are in Obsidian (the Mac) · folder: a host mission's directory (INK-19),
# the notes are files the daemon carries to the hub · stopped: a host whose daemon does not
# answer. host_where, at the end of this file, decides; it leaves vault unless agentink-cli says host.
FLOW_MODE=vault; HOST_PROJECT=''; HOST_SPEC=''; HOST_NOTES=''; HOST_ZONE=''; HOST_DIR=''; FLOW_STOP=''

# --- the vault -----------------------------------------------------------------

# The CLI prints a banner on stdout and hangs rather than fails when Obsidian is
# closed, hence the grep and the alarm. It turns a literal \n or \t in content=
# into the character, with no escape: a note never holds code with them.
obs() {
  case $FLOW_MODE in
    folder) folder_obs "$@";;
    stopped) echo "spec-flow: $FLOW_STOP" >&2; return 1;;
    *) obs_cli "$@";;
  esac
}
obs_cli() { perl -e 'alarm 15; exec @ARGV' -- "$OBS_BIN" vault="$VAULT" "$@" 2>/dev/null \
  | grep -vaE 'Loading updated app package|Your Obsidian installer is out of date'; }

# Folder mode's stand-in for the CLI, with its words: a note is a file in the spec's folder
# under notes_dir, which the daemon carries to the hub (and the hub to Obsidian when it is
# on). A path outside that folder is refused: there is no board and no vault root on a host.
# A write goes through a file beside it and a rename, so the daemon never reads half a note.
# The folder is a spec id with no dot in it and the name one the hub takes (contract §6),
# so no `..`, `.`, blank or leading dash gets through.
folder_obs() {
  local cmd=$1 p='' content='' a over=0 rel f; shift
  for a in "$@"; do case $a in path=*) p=${a#path=};; content=*) content=${a#content=};; overwrite) over=1;; esac; done
  rel=${p#"$HOST_NOTES"/}
  case $p in *$'\n'*|*$'\r'*) echo "spec-flow: $cmd of a path with a line break refused" >&2; return 1;; esac   # grep -x matches a line, not the path
  if [ "$rel" = "$p" ] || ! printf '%s\n' "${rel%%/*}" | grep -qxE '[A-Za-z0-9][A-Za-z0-9_-]{0,63}' \
     || ! printf '%s\n' "${rel#*/}" | grep -qxE '[A-Za-z0-9_][A-Za-z0-9._-]{0,100}\.md'; then
    echo "spec-flow: $cmd of '$p' refused: in folder mode a note is $HOST_NOTES/<ID>/<name>" >&2; return 1
  fi
  case $cmd in
    read) if [ -f "$p" ]; then cat "$p"; else echo "Error: File \"$p\" not found."; fi ;;
    create) if [ -f "$p" ] && [ "$over" = 0 ]; then echo "Error: File \"$p\" already exists."; return 0; fi
      mkdir -p "$(dirname "$p")" || return 1; f="$p.flow.$$"
      printf '%s\n' "$content" > "$f" && mv "$f" "$p" || { rm -f "$f"; return 1; }
      echo "Created: $p" ;;
    append) [ -f "$p" ] || { echo "Error: File \"$p\" not found."; return 0; }
      f="$p.flow.$$"; { cat "$p"; printf '%s\n' "$content"; } > "$f" && mv "$f" "$p" || { rm -f "$f"; return 1; } ;;
    *) echo "spec-flow: obs $cmd is not there in folder mode" >&2; return 1 ;;
  esac
}

# A read sometimes comes back empty for a minute (the vault is in iCloud Drive, and
# the CLI answers nothing under load), and a writer that overwrites with what it
# read would empty the note. So a read is tried until it holds its marker, and a
# write is refused without the marker and read back. A note the CLI keeps reading as
# nothing (AW-33's 87 KB architect note) is read from the file on disk; writes stay the CLI's.
vault_read() {                                   # $1 = vault path, $2 = marker (ERE) the content must hold -> the content
  # An empty path is a `"$(note …)"` without a ticket folder: every writer reads first, so none reaches the vault's root.
  [ -n "$1" ] || { echo "vault read of an empty path refused" >&2; return 1; }
  case $1 in */*) ;; *) echo "vault read of $1 refused: give the vault path, \"\$(note <actor>)\"" >&2; return 1 ;; esac
  local c n=0 tries=5
  [ "$FLOW_MODE" != folder ] || tries=1          # a file read empty is empty: no CLI to wait for
  while :; do
    c=$(obs read path="$1"); printf '%s\n' "$c" | grep -qE -- "$2" && break
    n=$((n+1))
    if [ "$n" -ge "$tries" ]; then
      [ -f "$VAULT_DIR/$1" ] && grep -qE -- "$2" "$VAULT_DIR/$1" && { cat "$VAULT_DIR/$1"; return 0; }
      echo "vault read of $1 lacks '$2' after $n tries" >&2; return 1
    fi
    perl -e 'select(undef,undef,undef,shift)' "${FLOW_VAULT_PAUSE:-1.5}"
  done
  printf '%s\n' "$c"
}

# A long create is damaged at several offsets at once, so no pad below saves it: UB-1's
# 218 KB architect note was refused eight times. A note over 100 KB goes in pieces of at
# most 7000 bytes, each cut after a line that holds text: `"$(cat …)"` drops a piece's
# trailing blank lines and `obs append` puts one line break between pieces. A cut between two
# lines that hold text comes first; paragraphs parted by blank lines have none, so the cut
# falls before the blank line, and the next piece starts with it: `obs append` keeps a
# leading blank line (checked on the CLI, 2026-11-23). UB-3's architect note had a 37 KB
# stretch with no cut between two text lines, and one piece of it came back with U+FFFD.
# 7000 is a margin, not a measured limit: pieces of up to 9932 bytes were damaged in seven
# specs, and UB-2's 126 KB analyst note was refused twice at that size.
vault_put() {                                    # $1 = vault path, $2 = file with the content, $3 = a piece's most bytes (7000)
  local d p first=1
  if [ "$FLOW_MODE" = folder ] || [ "$(( $(LC_ALL=C wc -c < "$2") ))" -le 102400 ]; then obs create path="$1" content="$(cat "$2")" overwrite >/dev/null; return; fi
  d=$(mktemp -d)
  LC_ALL=C awk -v d="$d" -v max="${3:-7000}" '
    function flush(upto,   i, f) { f = sprintf("%s/%05d", d, ++n); for (i = 1; i <= upto; i++) print buf[i] > f; close(f)
      for (i = upto + 1; i <= k; i++) buf[i - upto] = buf[i]; k -= upto; size = 0; cut = 0; soft = 0
      for (i = 1; i <= k; i++) { size += length(buf[i]) + 1
        if (i > 1 && buf[i - 1] != "") { if (buf[i] != "") cut = i - 1; else soft = i - 1 } } }
    { if (k && buf[k] != "") { if ($0 != "") cut = k; else soft = k }
      at = cut ? cut : soft
      if (k && at && size + length($0) + 1 > max) flush(at)
      buf[++k] = $0; size += length($0) + 1 }
    END { if (k) flush(k) }' "$2"
  for p in "$d"/*; do
    if [ "$first" = 1 ]; then obs create path="$1" content="$(cat "$p")" overwrite >/dev/null; first=0
    else obs append path="$1" content="$(cat "$p")" >/dev/null; fi
  done
  rm -rf "$d"
}

vault_write() {                                  # $1 = vault path, $2 = file with the new content, $3 = marker (ERE) it must hold
  [ -s "$2" ] && grep -qE -- "$3" "$2" || { echo "new content for $1 lacks '$3': nothing written" >&2; return 1; }
  # The CLI can split a multibyte character at some byte offsets into U+FFFD (TE-1, AW-29,
  # AW-33, TE-2), so the note is read back whole and compared. A damaged write goes again with
  # one, two, then three spaces at the end of the first line after the frontmatter, which moves
  # every later byte; a UTF-8 character is at most four bytes, so one of the four offsets falls
  # between characters. Damaged all four times, it is refused, and the note needs a hand.
  # A note that goes in pieces is damaged where a piece ends, and the pad moves the end of
  # the first piece alone (UB-2's analyst note came back the same four times), so its retry
  # cuts the pieces 500 bytes smaller instead: every cut moves and the content stays as given.
  local f="$2" t='' got n a b bad big=0
  [ "$(( $(LC_ALL=C wc -c < "$2") ))" -le 102400 ] || big=1
  for n in 0 1 2 3; do
    if [ "$n" != 0 ] && [ "$big" = 0 ]; then [ -z "$t" ] || rm -f "$t"; t=$(mktemp); f=$t
      awk -v k="$n" 'NR==1 && $0=="---" {fm=1; print; next} fm==1 {print; if ($0=="---") fm=2; next}
           !p {s=$0; for (i=0; i<k; i++) s=s " "; print s; p=1; next} {print}' "$2" > "$t"
    fi
    vault_put "$1" "$f" $((7000 - 500 * n))
    got=$(vault_read "$1" "$3") || { [ -z "$t" ] || rm -f "$t"; return 1; }
    [ "$got" = "$(cat "$f")" ] && { [ -z "$t" ] || rm -f "$t"; return 0; }
  done
  bad=$(printf '\357\277\275'); a=$(printf '%s\n' "$got" | grep -c "$bad"); b=$(grep -c "$bad" "$2")
  rm -f "$t"
  echo "vault write of $1 came back different four times, $((a-b)) line(s) with U+FFFD the content did not have: repair the note by hand" >&2
  return 1
}

spec_check() {                                   # Obsidian open, vault there, board scaffolded; on a host, its daemon answering
  case $FLOW_MODE in
    folder) return 0;;
    stopped) echo "spec-flow: $FLOW_STOP"; return 1;;
  esac
  obs read path=$BOARD | grep -q '^## Backlog' && return 0
  echo "Obsidian is not running, or vault $VAULT has no board: open Obsidian, then /spec-board init"; return 1
}

hook() { sed -n '/^## Project hook/,$p' "$SPEC_ROOT/README.md"; }

note() {                                         # $1 = actor -> the note's vault path; none without a ticket folder
  [ -n "$TDIR" ] || { echo "no ticket folder: TDIR is empty, so no note path for $1 (resolve_spec first)" >&2; return 1; }
  local n; case $1 in analyst) n=01-analyst;; researcher) n=02-researcher;; architect) n=03-architect;;
    developer) n=04-developer;; qa) n=05-qa;; esac; printf '%s/%s.md' "$TDIR" "$n"; }

note_log() {                                     # $1 = note, $2 = work written | clarify answered | critique settled | feedback written
  vault_read "$1" '^## Log$' >/dev/null || return 1
  obs append path="$1" content="- $NOW — $2" >/dev/null
}

set_section() {                                  # $1 = note path, $2 = section, $3 = file holding the new body
  grep -q '[^[:space:]]' "$3" 2>/dev/null || { echo "body for $1 › $2 is missing or blank: nothing written" >&2; return 1; }
  grep -q '^## ' "$3" && { echo "body for $1 › $2 holds a '## ' heading, which set_section would keep twice: use '### '" >&2; return 1; }
  local t c rc; c=$(vault_read "$1" "^## $2\$") || return 1; t=$(mktemp)
  printf '%s\n' "$c" | awk -v h="## $2" -v f="$3" '
    $0==h {print; print ""; while ((getline l < f) > 0) print l; print ""; skip=1; next}
    /^## / {skip=0}  !skip' > "$t"
  vault_write "$1" "$t" "^## $2\$"; rc=$?; rm -f "$t"; return $rc
}

# A dated line at the end of one section — a build round under `## Critique`. The time
# is the clock's when it is written, never typed: AW-33's rounds were logged from memory.
section_line() {                                 # $1 = note path, $2 = section, $3 = the line's text
  local t c rc; c=$(vault_read "$1" "^## $2\$") || return 1; t=$(mktemp)
  printf '%s\n' "$c" | H="## $2" L="- $(clock '+%Y-%m-%d %H:%M') — $3" awk '
    function add() { if (!items) print ""; print ENVIRON["L"] }
    $0 == ENVIRON["H"] { print; ins = 1; items = 0; blanks = 0; next }
    ins && /^## / { add(); print ""; ins = 0; print; next }
    ins && /^$/ { blanks++; next }
    ins { while (blanks > 0) { print ""; blanks-- } print; items++; next }
    { print }
    END { if (ins) add() }' > "$t"
  vault_write "$1" "$t" "^## $2\$"; rc=$?; rm -f "$t"; return $rc
}

open_note() {                                    # $1 = actor, $2 = hard|balanced|none, $3 = title
  local p c; p=$(note "$1") || return 1
  [ "$FLOW_MODE" != folder ] || { open_note_folder "$@"; return; }
  obs read path="$p" | grep -q '^actor: ' && return 0
  c='## Critique\n\n'; [ "$2" = none ] && c=''  # qa has no critic
  obs create path="$p" content="$(printf -- '---\nticket: %s\nactor: %s\ncritic: %s\n---\n`#spec/%s` · `#actor/%s`\n\n# %s\n\n## Work\n\n## Clarify\n\n'"$c"'## Feedback\n\n## Log\n- %s — opened' "$ID" "$1" "$2" "$ID" "$1" "$3" "$NOW")" >/dev/null
}

# An actor on a host starts from the hub's notes (D18): `agentink-cli host notes` brings them into
# the folder, never over a note changed here. The note's log says when they are not fresh,
# and which earlier actors left no note here (a spec led on the Mac keeps them in the vault).
open_note_folder() {                             # open_note's folder mode; same arguments
  local p c rc=0 a gone='' had=1 msg last; p=$(note "$1") || return 1
  host_notes "$ID" || rc=$?
  [ -f "$p" ] || had=0
  [ "$had" = 1 ] || { c='## Critique\n\n'; [ "$2" = none ] && c=''
    obs create path="$p" content="$(printf -- '---\nticket: %s\nactor: %s\ncritic: %s\n---\n`#spec/%s` · `#actor/%s`\n\n# %s\n\n## Work\n\n## Clarify\n\n'"$c"'## Feedback\n\n## Log\n- %s — opened' "$ID" "$1" "$2" "$ID" "$1" "$3" "$NOW")" >/dev/null || return 1; }
  # One line a change of state: an actor opened again with the same stale copy adds none.
  if [ "$rc" -ne 0 ]; then msg="notes not brought from the hub (agentink-cli host notes exit $rc): the copies on this machine"
  elif [ "$NOTES_FRESH" != yes ]; then msg="notes not fresh: source ${NOTES_SOURCE:-?}, as of ${NOTES_AS_OF:-?}"
  else msg="notes fresh: source ${NOTES_SOURCE:-?}, as of ${NOTES_AS_OF:-?}"; fi
  last=$(sed -nE 's/^- [0-9-]+ [0-9:]+ — (notes (not )?(fresh|brought).*)/\1/p' "$p" | tail -1)
  case $msg in
    "notes fresh"*) case $last in ''|"notes fresh"*) ;; *) note_log "$p" "$msg";; esac ;;
    *) [ "$msg" = "$last" ] || note_log "$p" "$msg" ;;
  esac
  for a in analyst researcher architect developer qa; do
    [ "$a" != "$1" ] || break
    [ -f "$(note "$a")" ] || gone="$gone${gone:+, }$a"
  done
  [ -z "$gone" ] || [ "$had" = 1 ] || note_log "$p" "no note of $gone here: none came from the hub (a spec led on the Mac keeps its notes in the vault)"
}

vault_open() {                                   # the ticket folder for a spec that has none
  local step st; step=$(sed -n 's/^step: *//p' "$SPEC" | head -1); st=$(sed -n 's/^status: *//p' "$SPEC" | head -1)
  obs create path="$IDX" content="$(cat <<EOF2
---
id: $ID
title: $TITLE
step: $step
status: $st
mode: $MODE
branch: $BRANCH
repo: $REPO_NAME
spec: ${SPEC#"$REPO"/}
created: $TODAY
updated: $TODAY
tags: [spec/$ID, step/$step, branch/$BTAG, status/$st]
---
<!-- spec-card -->
\`#spec/$ID\` · \`#step/$step\` · \`#branch/$BTAG\` · repo \`$REPO_NAME\`

# $ID — $TITLE

- [[summary]] · [[01-analyst]] · [[02-researcher]] · [[03-architect]] · [[04-developer]] · [[05-qa]] · [[postmortem]]
- spec: \`${SPEC#"$REPO"/}\`

## Log
- $NOW — ticket folder opened for the spec
EOF2
)" | grep -q '^Created: ' || { echo "could not create $IDX in vault $VAULT"; return 1; }
  obs read path="$TDIR/summary.md" | grep -q '^# ' || obs create path="$TDIR/summary.md" content="$(printf -- '# %s — %s\n\n## Where it stands\n\n%s · %s — ticket folder opened (%s)\n\n## Why\n\n## What\n\n## How\n\n## Decisions\n' "$ID" "$TITLE" "$step" "$st" "$NOW")" >/dev/null
  [ "$FLOW_MODE" != folder ] || return 0         # the hub names the vault folder from the spec's id, never from a host
  grep -q '^vault: ' "$SPEC" || { awk -v v="vault: $TDIR" '/^---$/{fm++} fm==1 && /^repo: /{print; print v; next} {print}' "$SPEC" > "$SPEC.tmp" && mv "$SPEC.tmp" "$SPEC"; }
}

# --- the board and the frontmatter -------------------------------------------

squeeze() { awk '/^$/{blank=1; next} {if (NR>1 && (blank || /^## /)) print ""; blank=0; print}'; }

move_card() {                                    # $1 = column, $2 = " " or "x"
  [ "$FLOW_MODE" != folder ] || return 0         # no board on a host: the panel's shows the step
  local card="- [${2:- }] [[$TDIR/_index|$ID · $TITLE]]" t c rc
  c=$(vault_read "$BOARD" '^## Backlog$') || return 1; t=$(mktemp)
  printf '%s\n' "$c" | grep -vF "[[$TDIR/_index" \
    | awk -v c="$card" -v h="## $1" '$0==h{print; print ""; print c; next} {print}' | squeeze > "$t"
  vault_write "$BOARD" "$t" '^## Done$'; rc=$?; rm -f "$t"; return $rc
}

# --- the hub (INK-8 R16) -----------------------------------------------------------

# The spec file is written through agentink-cli when this repository is a project agentinkd knows,
# so the board moves at once; the vault stays flow.sh's (the hub skips origin flow).
ink_bin() {
  if [ -n "${AGENTINK_BIN:-}" ]; then echo "$AGENTINK_BIN"
  elif [ -x "$REPO/.bin/cli/agentink-cli" ]; then echo "$REPO/.bin/cli/agentink-cli"
  else command -v agentink-cli; fi
}

ink_call() { perl -e 'alarm shift; exec @ARGV' -- "${FLOW_INK_ALARM:-10}" "$(ink_bin)" --timeout "${FLOW_INK_TIMEOUT:-3s}" "$@"; }

# hub_write <agentink-cli args…>: 0 = the hub wrote it; 1 = the hub refused (it said why on
# stderr: write nothing); 2 = write locally (no agentink-cli, no project, or no answer).
hub_write() {
  local out slug rc
  case $FLOW_MODE in
    folder) hub_write_host "$@"; return;;
    stopped) echo "spec-flow: $FLOW_STOP" >&2; return 1;;
  esac
  [ -n "$(ink_bin)" ] || return 2
  out=$(ink_call project list 2>/dev/null); rc=$?
  [ $rc -eq 0 ] || { echo "spec-flow: agentinkd did not answer (agentink-cli exit $rc): writing locally" >&2; return 2; }
  slug=$(printf '%s\n' "$out" | awk -v r="$REPO" '{i=index($0, " " r); if (i > 0 && substr($0, i+1) == r) {print $1; exit}}')
  [ -n "$slug" ] || return 2
  ink_call "$@" --project "$slug" --origin flow >/dev/null; rc=$?
  case $rc in
    0) return 0;;
    1|4) return 1;;                              # 4: what is missing waits for the owner's answer
    *) echo "spec-flow: agentinkd did not answer (agentink-cli exit $rc): writing locally" >&2; return 2;;
  esac
}

# On a host the project is the one `agentink-cli host where` named for this directory: a mission's
# worktree is no path `agentink-cli project list` holds. The daemon waits for the hub up to 7 s, so
# agentink-cli gets 8. Exit 3 is no answer in time: written here, the daemon sends the file later.
hub_write_host() {
  local rc=0
  [ -n "$HOST_PROJECT" ] || { echo "spec-flow: this directory is in no project of the host: writing locally" >&2; return 2; }
  FLOW_INK_TIMEOUT=${FLOW_INK_TIMEOUT:-8s} ink_call "$@" --project "$HOST_PROJECT" --origin flow >/dev/null || rc=$?
  case $rc in
    0) return 0;;
    1) return 1;;
    *) echo "spec-flow: the hub did not answer in time (agentink-cli exit $rc): written here, the daemon sends it later" >&2; return 2;;
  esac
}

# move_ready <step> <status> (INK-2): in a project whose workflow guards its moves, a spec
# enters Developer, QA or Done only when `agentink-cli check ready` says yes; agentink-cli's words
# say what is missing and the command that fixes it. It is asked in the checkout that holds the
# spec, so the plan and the code there are judged, from a worktree too. agentink-cli itself lets a
# move that nobody guards go on with the hub away. A silent hub is a no: a guard that a stopped
# agentinkd opens is no guard.
move_ready() {
  local dir top out rc=0 guarded=0
  case $1 in developer|qa|done) ;; *) return 0;; esac
  dir=$(cd "$(dirname "$SPEC")" && pwd -P) || return 1
  top=$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null) || top=$dir
  out=$dir
  while :; do
    ! grep -qE 'require_(accepted_plan|current_checks)' "$out/.agentink/workflow.json" 2>/dev/null || { guarded=1; break; }
    [ "$out" != "$top" ] && [ "$out" != / ] || break
    out=$(dirname "$out")
  done
  [ "$guarded" = 1 ] || return 0
  [ "$FLOW_MODE" != folder ] || { echo "spec-flow: $ID -> $1 not checked: a host has no spec routes" >&2; return 0; }
  if [ -n "$(ink_bin)" ]; then
    out=$(cd "$dir" && FLOW_INK_TIMEOUT=${FLOW_INK_TIMEOUT:-15s} FLOW_INK_ALARM=${FLOW_INK_ALARM:-20} ink_call check ready "$ID" --for "$1" --status "$2" 2>&1 >/dev/null) || rc=$?
    [ "$rc" != 0 ] || return 0
    case $out in *'unknown command "check"'*) out='this agentink-cli knows no `check`, and the project guards its moves
Fix: just build';; esac
  else
    rc=127; out='no agentink-cli here, and the project guards its moves
Fix: just build'
  fi
  [ -z "$out" ] || printf '%s\n' "$out" >&2
  echo "spec-flow: bump $1 stopped (agentink-cli check ready exit $rc): nothing was written" >&2; return 1
}

# The spec already says it: the hub wrote it and timed out after (step, status, last line).
spec_says() {                                    # $1 = step, $2 = status, $3 = log line
  grep -qx "step: $1" "$SPEC" && grep -qx "status: $2" "$SPEC" \
    && [ "$(grep '^- [0-9]' "$SPEC" | tail -1 | sed 's/^- [0-9-]* [0-9:]* — //')" = "$3" ]
}

# register_spec: /spec-new's file, read by the hub at once. Nothing is lost when it
# cannot: the hub's scan finds the file later.
register_spec() { local rc=0; [ "$FLOW_MODE" != folder ] || return 0; hub_write spec new "$SPEC" || rc=$?; [ $rc -ne 1 ]; }   # on a host the hub wrote it: spec_new_title

# spec_new_title <title> [mode] [level]: a new spec on a host, numbered by the hub, which has
# the daemon write it into this worktree's specs directory before it answers (contract §5);
# then resolve_spec on it. No connection is exit 3 and nothing written.
spec_new_title() {
  local t=${1:-} m=${2:-} l=${3:-} out rc=0 id file here='' there='' found
  [ "$FLOW_MODE" = folder ] || { echo "spec_new_title is for a host (folder mode); on the Mac write the file and register_spec" >&2; return 1; }
  [ -n "$t" ] || { echo "spec_new_title wants a title" >&2; return 1; }
  [ -n "$HOST_PROJECT" ] || { echo "spec-flow: this directory is in no project of the host: no spec opened" >&2; return 1; }
  set -- spec new --title "$t"
  [ -z "$m" ] || set -- "$@" --mode "$m"
  [ -z "$l" ] || set -- "$@" --level "$l"
  out=$(FLOW_INK_TIMEOUT=${FLOW_INK_TIMEOUT:-8s} ink_call "$@" --project "$HOST_PROJECT" --origin flow) || rc=$?
  case $rc in
    0) ;;
    1) return 1;;
    *) echo "spec-flow: the hub did not answer (agentink-cli exit $rc): no spec opened; try again when agentink-cli host where says connected: yes — the same title returns the same spec while it is todo, so a retry opens no second one" >&2; return 1;;
  esac
  id=$(printf '%s\n' "$out" | sed -n 's/^id: *//p' | head -1); file=$(printf '%s\n' "$out" | sed -n 's/^path: *//p' | head -1)
  [ -n "$id" ] && [ -n "$file" ] || { echo "spec-flow: agentink-cli spec new printed no id: and path: lines" >&2; return 1; }
  [ -f "$file" ] && grep -qx "id: $id" "$file" \
    || { echo "spec-flow: the hub opened $id, but $file is not here with that id: run resolve_spec $id once the daemon has written it" >&2; return 1; }
  there=$(cd "$(dirname "$file")" && pwd -P) || :; here=$(cd "$SPEC_ROOT" 2>/dev/null && pwd -P) || :
  [ -n "$there" ] && [ "$there" = "$here" ] || {   # a worktree the daemon does not know: the hub wrote into the clone
    echo "spec-flow: the hub wrote $id to $file, in $(git -C "$(dirname "$file")" rev-parse --show-toplevel 2>/dev/null || dirname "$file"), not in this worktree's $SPEC_ROOT: work on $id there" >&2; return 1; }
  found=$(spec_find "$id")                       # what resolve_spec will take, asked before it sets or opens anything
  [ "$found" = "$SPEC_ROOT/${file##*/}" ] || { echo "spec-flow: $id resolves here to $found, not to the hub's $file" >&2; return 1; }
  resolve_spec "$id"
}

bump() {                                         # $1 = step, $2 = status, $3 = log line — the spec, the index, the summary
  local t i s='' rc                              # both reads first: a refused bump leaves the spec as it was
  if [ "$FLOW_MODE" = folder ] && [ "$1" = done ]; then
    echo "spec-flow: $ID closes on the Mac: step done from a host is refused (run /spec-close $ID there)" >&2; return 1
  fi
  i=$(vault_read "$IDX" '^(id|ticket): ') || return 1
  obs read path="$TDIR/summary.md" | grep -q '^Error: .*not found' \
    || { s=$(vault_read "$TDIR/summary.md" '^## Where it stands$') || return 1; }   # close deletes the summary
  move_ready "$1" "$2" || return 1
  rc=2; [ "$1" = done ] || { rc=0; hub_write spec move "$ID" "$1" --status "$2" --note "$3" || rc=$?; }
  [ $rc -ne 1 ] || return 1
  [ $rc -eq 0 ] || spec_says "$1" "$2" "$3" || bump_local "$1" "$2" "$3"
  t=$(mktemp)
  { printf '%s\n' "$i" \
    | sed -E "s/^step: .*/step: $1/; s/^status: .*/status: $2/; s#^updated: .*#updated: $TODAY#; s#^tags: .*#tags: [spec/$ID, step/$1, branch/$BTAG, status/$2]#; s#^\`\#spec/$ID\` · \`\#step/[a-z]*\`#\`\#spec/$ID\` · \`\#step/$1\`#"
    printf -- '- %s — %s\n' "$NOW" "$3"; } > "$t"
  vault_write "$IDX" "$t" '^(id|ticket): ' || { rm -f "$t"; return 1; }
  [ -z "$s" ] || { printf '%s\n' "$s" | awk -v l="$1 · $2 — $3 ($NOW)" \
      '/^## Where it stands$/{print; print ""; print l; print ""; skip=1; next} /^## /{skip=0} !skip' > "$t"
    vault_write "$TDIR/summary.md" "$t" '^## Where it stands$'; }
  rc=$?; rm -f "$t"; return $rc
}

bump_local() {                                   # bump's own write of the spec file
  awk -v s="$1" -v st="$2" -v d="$TODAY" -v t="[spec/$ID, step/$1, branch/$BTAG, status/$2]" '
    /^---$/ {fm++}
    fm==1 && /^step: /    {$0="step: " s}
    fm==1 && /^status: /  {$0="status: " st}
    fm==1 && /^updated: / {$0="updated: " d}
    fm==1 && /^tags: /    {$0="tags: " t}
    {print}' "$SPEC" > "$SPEC.tmp" && mv "$SPEC.tmp" "$SPEC"
  printf -- '- %s — %s\n' "$NOW" "$3" >> "$SPEC"
}

set_mode() {                                     # $1 = session|subagents — the spec's frontmatter and the index's
  local p i='' t rc                              # the read first: a refused set_mode leaves the spec as it was
  p='/^---$/{fm++} fm==1 && /^mode: /{$0="mode: " m; seen=1} fm==1 && /^branch: / && !seen {print "mode: " m; seen=1} {print}'
  [ -z "$IDX" ] || { i=$(vault_read "$IDX" '^(id|ticket): ') || return 1; }
  awk -v m="$1" "$p" "$SPEC" > "$SPEC.tmp" && mv "$SPEC.tmp" "$SPEC"; MODE=$1
  [ -n "$i" ] || return 0
  t=$(mktemp); printf '%s\n' "$i" | awk -v m="$1" "$p" > "$t"
  [ "$(cat "$t")" = "$i" ] && { rm -f "$t"; return 0; }
  vault_write "$IDX" "$t" '^(id|ticket): '; rc=$?; rm -f "$t"; return $rc
}

# --- the level ------------------------------------------------------------------

level_rank() { case $1 in light) echo 1;; medium) echo 2;; high) echo 3;; *) echo 0;; esac; }

# The level is who set it as much as what it is: the log line carries both, and the
# owner's is the floor. An actor raises it; only the owner lowers what the owner set.
set_level() {                                    # $1 = light|medium|high, $2 = "<who>: <why>" — the spec's frontmatter and one log line
  local r o who cur step rc=0; r=$(level_rank "$1"); who=${2%%:*}
  [ -n "$SPEC" ] && [ -f "$SPEC" ] || { echo "set_level: no spec file (resolve_spec first, or set SPEC)" >&2; return 1; }
  [ "$r" != 0 ] || { echo "no such level: '$1' (light, medium, high)" >&2; return 1; }
  [ -n "$2" ] || { echo "set_level wants who and why: set_level $1 \"architect: <why>\"" >&2; return 1; }
  o=$(sed -nE 's/^- [0-9-]+ [0-9:]+ — level (light|medium|high) — owner.*/\1/p' "$SPEC" | tail -1)
  if [ "$who" != owner ] && [ -n "$o" ] && [ "$r" -lt "$(level_rank "$o")" ]; then
    echo "the owner set level $o: $who may raise it, and only the owner lowers it" >&2; return 1
  fi
  cur=$(sed -n 's/^level: *//p' "$SPEC" | head -1); step=$(sed -n 's/^step: *//p' "$SPEC" | head -1)
  if [ "$who" != owner ] && [ "$r" -lt "$(level_rank "${cur:-high}")" ]; then   # a check withdrawn from code already written is a check nobody ran
    case $step in developer|qa|done) echo "the build has started ($step): only the owner lowers the level now" >&2; return 1;; esac
  fi
  grep -q '^branch: ' "$SPEC" || grep -q '^level: ' "$SPEC" \
    || { echo "set_level: $SPEC has no branch: line in its frontmatter to put level: before; nothing logged" >&2; return 1; }
  hub_write spec level "$ID" "$1" --note "$2" || rc=$?
  case $rc in 0) LEVEL=$1; return 0;; 1) return 1;; esac
  if grep -qx "level: $1" "$SPEC" \
    && [ "$(grep '^- [0-9]' "$SPEC" | tail -1 | sed 's/^- [0-9-]* [0-9:]* — //')" = "level $1 — $2" ]; then
    LEVEL=$1; return 0                           # the hub wrote it and timed out after, as spec_says for a bump
  fi
  awk -v l="$1" '/^---$/{fm++} fm==1 && /^level: /{$0="level: " l; seen=1} fm==1 && /^branch: / && !seen {print "level: " l; seen=1} {print}' "$SPEC" > "$SPEC.tmp" && mv "$SPEC.tmp" "$SPEC"
  grep -qx "level: $1" "$SPEC" || { echo "set_level: $SPEC has no branch: line in its frontmatter to put level: before; nothing logged" >&2; return 1; }
  printf -- '- %s — level %s — %s\n' "$NOW" "$1" "$2" >> "$SPEC"; LEVEL=$1
}

# The working tree as one tree object: tracked and untracked files, ignored ones left
# out, a submodule by its commit only. It is written through a copy of the index, so the
# real index and the files are not touched. Two of them are a build round's delta:
# git diff <before> <after>.
snap() {
  local i t; i=$(mktemp)
  cp "$(git -C "$REPO" rev-parse --path-format=absolute --git-path index)" "$i" 2>/dev/null || rm -f "$i"
  # A failed add leaves the copied index as it was, and its tree would be HEAD's: an empty delta that looks like a clean round.
  GIT_INDEX_FILE="$i" git -C "$REPO" add -A >/dev/null 2>&1 \
    || { rm -f "$i"; echo "snap: git add -A failed in $REPO (a nested repository with no commit, an unreadable file): no tree" >&2; return 1; }
  t=$(GIT_INDEX_FILE="$i" git -C "$REPO" write-tree 2>/dev/null); rm -f "$i"
  [ -n "$t" ] || { echo "snap: no tree written for $REPO" >&2; return 1; }
  printf '%s\n' "$t"
}

# --- resolve ------------------------------------------------------------------

spec_find() { find "$SPEC_ROOT" -maxdepth 2 -type f -name "$1-*.md" ! -name '*.contract.md' ! -name '*.architecture.md' | head -1; }   # $1 = ID: its spec file

resolve_spec() {                                 # $1 = ID, or empty for the open spec on this branch (on a host, this directory's); sets ID TITLE NAME SPEC EXTRA TDIR IDX MODE LEVEL
  spec_check || return 1
  ID="$1"
  if [ -z "$ID" ] && [ "$FLOW_MODE" = folder ]; then   # a host's branch is agentink/…, never the spec's branch: field
    ID=$HOST_SPEC
    [ -n "$ID" ] || { echo "No spec for this directory: agentink-cli host where names none; give the ID"; return 1; }
  fi
  if [ -n "$ID" ]; then
    SPEC=$(spec_find "$ID")
    [ -n "$SPEC" ] || SPEC=$(find "$SPEC_ROOT" -maxdepth 2 -path "*/$ID-*/_index.md" | head -1)
  else
    SPEC=$(grep -rlx '<!-- spec-card -->' --include='*.md' "$SPEC_ROOT" \
             | xargs grep -l "^branch: $BRANCH\$" | xargs grep -L '^status: done$' | head -2)
  fi
  [ -n "$SPEC" ] && [ -f "$SPEC" ] || { echo "No one spec for '${ID:-$BRANCH}': $SPEC"; return 1; }
  case "$SPEC" in */_index.md)                   # a legacy folder of six phase notes
    [ "$FOLD" = 1 ] || { echo "$SPEC is a legacy folder: run /spec $(sed -n 's/^id: *//p' "$SPEC" | head -1) or an actor first, which folds it"; return 1; }
    DIR=$(dirname "$SPEC"); fold_legacy || return 1 ;; esac
  ID=$(sed -n 's/^id: *//p' "$SPEC" | head -1)
  TITLE=$(sed -n 's/^title: *//p' "$SPEC" | head -1)
  NAME=$(basename "$SPEC" .md)
  EXTRA=$(find "$SPEC_ROOT" -maxdepth 2 -type f -name "$NAME.*.md" | head -1)
  TDIR="Tickets/$NAME"; [ "$FLOW_MODE" != folder ] || TDIR="$HOST_NOTES/$ID"; IDX="$TDIR/_index.md"
  MODE=$(sed -n 's/^mode: *//p' "$SPEC" | head -1); MODE=${MODE:-session}
  LEVEL=$(sed -n 's/^level: *//p' "$SPEC" | head -1)   # no line: the spec predates levels and runs high
  [ "$(level_rank "$LEVEL")" != 0 ] || LEVEL=high
  if [ "$FLOW_MODE" = folder ]; then             # the hub's notes first: a folder opened beside them would be a second index
    [ -f "$IDX" ] || host_notes "$ID" || :; [ -f "$IDX" ] || vault_open; return
  fi
  # An empty read is not a missing folder: a spec that names its folder never gets a second index.
  grep -q '^vault: ' "$SPEC" || vault_read "$IDX" '^(id|ticket): ' >/dev/null 2>&1 || vault_open
}

# The last of work started / work written / feedback written decides: AW-29's reopened qa rounds read as finished.
finished() { vault_read "$(note "$1")" '^## Log$' 2>/dev/null \
  | sed -nE 's/^- [0-9-]+ [0-9:]+ — (work started|work written|feedback written).*/\1/p' | tail -1 | grep -qx 'feedback written'; }   # $1 = actor

# An actor sent back to — a red gate, a raise, a fix that is not one — has a note that ends
# in "feedback written", and next_actor would pass it by. This is the line that reopens it.
reopen() {                                       # $1 = actor, $2 = why
  finished "$1" || return 0                      # no note yet, or one still open: nothing to reopen
  note_log "$(note "$1")" "work started: $2"
}

after() { case $1 in analyst) echo researcher;; researcher) echo architect;; architect) echo developer;; developer) echo qa;; qa) echo close;; esac; }

open_rows() {                                    # $1 = spec file -> the gate rows whose Result holds neither ✅ nor ⏭, one ID a line
  awk -F'|' '/^\| G[0-9]+[. |]/ { r = $(NF-1); if (r !~ /✅|⏭/) { id = $2; sub(/^ +/, "", id); sub(/[. ].*/, "", id); print id } }' "${1:-$SPEC}"
}

next_actor() {                                   # sets NEXT from the files, never from memory of the session
  local step st; step=$(sed -n 's/^step: *//p' "$SPEC" | head -1); st=$(sed -n 's/^status: *//p' "$SPEC" | head -1)
  if   [ "$st" = done ];    then NEXT=closed
  elif [ "$st" = blocked ]; then NEXT=$step      # waiting; the last log line says on whom
  elif [ "$st" = todo ];    then NEXT=analyst
  elif [ "$step" = done ];  then NEXT=close
  elif finished "$step";    then NEXT=$(after "$step")   # the note is finished, the bump was not
  else NEXT=$step; fi
  echo "$ID: $step/$st -> $NEXT"; grep '^- [0-9]' "$SPEC" | tail -1
}

# --- a plan's queue -------------------------------------------------------------
# A plan file may hold a queue: the line `<!-- spec-queue -->`, then one numbered list.
# An entry is `<n>. <ID> — <note>` for a spec that exists, or `<n>. <title> — <note>` for
# one nobody opened yet. `/spec <plan file>` takes the first entry whose spec is not closed,
# so the order is the plan's and a closed spec is passed by from the files, not from memory.

queue_entries() {                                # $1 = plan file -> the queue's entries, one a line
  awk '/^<!-- spec-queue -->$/ {q=1; next}
       q && /^[0-9]+\. / {print; seen=1; next}
       q && seen && /^[ \t]+[^ \t]/ {next}        # an entry carried onto a second line
       q && seen {exit}' "$1"
}

queue_next() {                                   # $1 = plan file; sets QN, and QID (an open spec) or QTITLE (a brief). 1 = every entry closed, 2 = no queue or a broken entry
  local line rest id s
  QN=''; QID=''; QTITLE=''
  [ -f "$1" ] && grep -qx -- '<!-- spec-queue -->' "$1" || { echo "$1 holds no <!-- spec-queue --> list" >&2; return 2; }
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    rest=${line#*. }
    id=$(printf '%s\n' "$rest" | sed -nE 's/^([A-Z]{2,5}-[0-9]+)( .*)?$/\1/p')
    if [ -n "$id" ]; then
      s=$(find "$SPEC_ROOT" -maxdepth 2 -type f -name "$id-*.md" ! -name '*.contract.md' ! -name '*.architecture.md' | head -1)
      [ -n "$s" ] || { echo "queue entry ${line%%.*} names $id, which has no spec file" >&2; return 2; }
      grep -qx 'status: done' "$s" && continue
      QN=${line%%.*}; QID=$id; return 0
    fi
    QN=${line%%.*}; QTITLE=${rest%% — *}; return 0
  done <<EOF2
$(queue_entries "$1")
EOF2
  return 1
}

queue_claim() {                                  # $1 = plan file, $2 = the entry's number, $3 = ID: the entry names the spec opened for it
  grep -qE "^$2\. [A-Z]{2,5}-[0-9]+( |\$)" "$1" && { echo "queue entry $2 already names a spec" >&2; return 1; }
  awk -v n="$2" -v id="$3" '/^<!-- spec-queue -->$/ {q=1}
       q && !d && index($0, n ". ") == 1 {$0 = n ". " id " — " substr($0, length(n) + 3); d=1}
       {print}' "$1" > "$1.tmp" && mv "$1.tmp" "$1"
  grep -q "^$2\. $3 — " "$1" || { echo "queue entry $2 not found in $1" >&2; return 1; }
}

# --- legacy folders (specs opened before 2026-10-12) ---------------------------

fold_legacy() {                                  # $DIR = <ID>-<slug>/ ; sets SPEC. Refuses dirty files.
  local name; name=$(basename "$DIR"); local out="$SPEC_ROOT/$name.md" f dirty
  find "$DIR" -type f ! -name '_index.md' ! -name '0?-*.md' | grep -q . \
    && { echo "$name holds files that are not phase notes; fold it by hand."; return 1; }
  dirty=$( { echo "$DIR"; git -C "$REPO" grep --untracked -lF "$name/" | sed "s#^#$REPO/#"; } \
    | xargs git -C "$REPO" status --porcelain -- | grep -v "^?? ${DIR#"$REPO"/}/" )
  [ -z "$dirty" ] || { printf 'fold of %s would touch uncommitted work; commit or stash first:\n%s\n' "$name" "$dirty"; return 1; }
  {
    awk '/^## Log$/{skip=1; next} /^## /{skip=0} /^`#spec\//{next} !skip' "$DIR/_index.md" \
      | sed -E -e 's/^step: (investigation|research)$/step: researcher/' -e 's/^step: (spec|design|critique|plan)$/step: architect/' \
               -e 's/^step: (job|build|review)$/step: developer/' -e 's/^step: (tests|deploy|gate)$/step: qa/' \
               -e '/^tags: /{s#step/(investigation|research)#step/researcher#;s#step/(spec|design|critique|plan)#step/architect#;s#step/(job|build|review)#step/developer#;s#step/(tests|deploy|gate)#step/qa#;}'
    find "$DIR" -maxdepth 1 -name '0?-*.md' | sort | while IFS= read -r f; do
      awk 'NR==1 && /^---$/ {fm=1; next}  fm {if (/^---$/) fm=0; next}
           /^`#spec\// {next}  /^ *```/ {fence=!fence}
           !fence && /^## Log$/ {l=1; next}  !fence && l && /^## / {l=0}  l {next}
           !fence && /^#/ {$0="#" $0}  {print}' "$f"
    done
    printf '\n## Log\n'
    { echo "$DIR/_index.md"; find "$DIR" -maxdepth 1 -name '0?-*.md' | sort; } | while IFS= read -r f; do
      awk '/^ *```/ {fence=!fence}  !fence && /^## Log$/ {l=1; next}  !fence && /^## / {l=0}  l && NF' "$f"
    done
  } | sed -E -e 's#\]\(\.\./\.\./#](../#g' -e 's#\]\(\.\./([A-Z]+-[0-9]+-)#](\1#g' \
             -e 's#\[([^]]*)\]\(0[1-6]-[a-z]+\.md[^)]*\)#\1#g' > "$out"
  [ -s "$out" ] || { echo "fold of $name wrote nothing; the folder is untouched."; return 1; }
  git -C "$REPO" grep --untracked -lF "$name/" | while IFS= read -r f; do
    case "$f" in "${DIR#"$REPO"/}"/*) continue ;; esac
    sed -E "s#($name)/[0-9a-z_-]+\.md#\1.md#g" "$REPO/$f" > "$REPO/$f.tmp" && mv "$REPO/$f.tmp" "$REPO/$f"
  done
  rm -r "$DIR"; SPEC="$out"
}

# --- the board ------------------------------------------------------------------

col_of() { case $1 in investigation|research|researcher) echo Researcher;; spec|design|critique|plan|architect) echo Architect;;
  job|build|review|developer) echo Developer;; tests|deploy|gate|qa) echo QA;; analyst) echo Analyst;; done) echo Done;; *) echo Backlog;; esac; }

board_init() {                                   # the seven columns; never over a board that has cards
  [ "$FLOW_MODE" = vault ] || { echo "no board on a host: the panel's board shows the step"; return 1; }
  obs read path=$BOARD | grep -q '^- \[' && { echo "the board has cards; left as it is"; return 0; }
  obs create path=$BOARD overwrite content="$(printf -- '---\nkanban-plugin: basic\n---\n\n## Backlog\n\n## Analyst\n\n## Researcher\n\n## Architect\n\n## Developer\n\n## QA\n\n## Done\n\n%%%% kanban:settings\n{"kanban-plugin":"basic"}\n%%%%\n')" >/dev/null
  echo "board scaffolded in vault $VAULT"
}

board_sync() {                                   # rebuild this repository's cards from its spec files; other repositories' cards stay
  [ "$FLOW_MODE" = vault ] || { echo "no board on a host: the panel's board shows the step"; return 1; }
  local t f id title step st name col box card; t=$(mktemp)
  vault_read "$BOARD" '^## Backlog$' > "$t" || { rm -f "$t"; return 1; }
  grep -rlx '<!-- spec-card -->' --include='*.md' "$SPEC_ROOT" | sort -V | while IFS= read -r f; do
    id=$(sed -n 's/^id: *//p' "$f" | head -1); title=$(sed -n 's/^title: *//p' "$f" | head -1)
    step=$(sed -n 's/^step: *//p' "$f" | head -1); st=$(sed -n 's/^status: *//p' "$f" | head -1)
    case "$f" in */_index.md) name=$(basename "$(dirname "$f")");; *) name=$(basename "$f" .md);; esac
    case $st in done) col=Done; box=x;; todo) col=Backlog; box=' ';; *) col=$(col_of "$step"); box=' ';; esac
    card="- [$box] [[Tickets/$name/_index|$id · $title]]"
    grep -vF "[[Tickets/$name/_index" "$t" \
      | awk -v c="$card" -v h="## $col" '$0==h{print; print ""; print c; next} {print}' > "$t.n" && mv "$t.n" "$t"
  done
  squeeze < "$t" > "$t.n" && mv "$t.n" "$t"
  vault_write "$BOARD" "$t" '^## Done$' || { rm -f "$t"; return 1; }; rm -f "$t"
  obs read path=$BOARD | awk '/^## /{c=$2} /^- \[/{n[c]++} END{for (k in n) printf "%s %d · ", k, n[k]; print ""}'
}

# --- a host (INK-19) ----------------------------------------------------------------

clock() { if [ -n "$HOST_ZONE" ]; then TZ="$HOST_ZONE" date "$@"; else date "$@"; fi; }   # the hub's zone on a host, so a log reads in one zone

# `agentink-cli host where` decides the mode: 0 this directory is on a host (folder mode, the times
# in the hub's zone) · 3 a host whose daemon does not answer (stopped: nothing is written)
# · 1 not a host, from a local file, and 2 an agentink-cli without `host`: the vault, as before.
# Any other exit (3, or 142 when the alarm cut a hung one) stops only when `host:` came:
# on a host the line is read from the local file even when the daemon is down (§9).
host_where() {
  local out rc=0 line k v host=''
  FLOW_MODE=vault; FLOW_STOP=''; HOST_PROJECT=''; HOST_SPEC=''; HOST_NOTES=''; HOST_ZONE=''; HOST_DIR=''
  [ -n "$(ink_bin)" ] || return 0
  out=$(ink_call host where 2>/dev/null) || rc=$?
  case $rc in 1|2) return 0;; esac
  while IFS= read -r line; do
    k=${line%%:*}; v=${line#*:}; v=${v# }
    case $k in host) host=$v;; project) HOST_PROJECT=$v;; spec) HOST_SPEC=$v;; notes_dir) HOST_NOTES=${v%/};; zone) HOST_ZONE=$v;; dir) HOST_DIR=$v;; esac
  done <<EOF2
$out
EOF2
  if [ "$rc" != 0 ]; then
    [ -n "$host" ] || { HOST_PROJECT=''; HOST_SPEC=''; HOST_NOTES=''; HOST_ZONE=''; HOST_DIR=''; return 0; }
    FLOW_MODE=stopped; FLOW_STOP="this machine is host $host and its daemon does not answer (agentink-cli host where exit $rc): start it with 'agentink-cli host run', then run this again; nothing was written"
    echo "spec-flow: $FLOW_STOP" >&2; return 3
  fi
  if [ -z "$HOST_NOTES" ]; then
    FLOW_MODE=stopped; FLOW_STOP="agentink-cli host where named no notes_dir: this agentink-cli is older than the daemon"
    echo "spec-flow: $FLOW_STOP" >&2; return 3
  fi
  FLOW_MODE=folder; NOW=$(clock '+%Y-%m-%d %H:%M'); TODAY=$(clock '+%Y-%m-%d')
}

# host_notes <ID>: the hub's notes of the spec into notes_dir/<ID>, never over one changed
# here; sets NOTES_FRESH (yes|no), NOTES_SOURCE (vault|hub|local) and NOTES_AS_OF.
host_notes() {
  local out rc=0 line
  NOTES_FRESH=''; NOTES_SOURCE=''; NOTES_AS_OF=''
  out=$(FLOW_INK_TIMEOUT=${FLOW_NOTES_TIMEOUT:-55s} FLOW_INK_ALARM=${FLOW_NOTES_ALARM:-60} ink_call host notes "$1" 2>/dev/null) || rc=$?
  while IFS= read -r line; do
    case $line in "fresh: "*) NOTES_FRESH=${line#fresh: };; "source: "*) NOTES_SOURCE=${line#source: };; "as_of: "*) NOTES_AS_OF=${line#as_of: };; esac
  done <<EOF2
$out
EOF2
  return $rc
}

host_where
