# Self-check of flow.sh's guarded vault writers, the level and the snapshot, over a
# directory standing in for the vault: `bash flow.test.sh` and `zsh flow.test.sh`, or both at once with
# `just flow-test`. Needs no Obsidian.

here=$(cd "$(dirname "$0")" && pwd); tmp=$(mktemp -d); FAKE="$tmp/vault"
mkdir -p "$tmp/specs" "$FAKE/Boards"
# A stand-in for agentink-cli (INK-8 R16): $tmp/agentink-cli.mode says how the hub answers — none (no
# project registered here, the default), ok, late (writes the spec, then times out),
# 1, 2, 3 (exit codes) or hang. Each call's arguments land in $tmp/agentink-cli.args.
# On a host (INK-19): `host where` prints $tmp/where.out and exits with $tmp/where.rc (1, not
# a host, by default); `host notes` and `spec new --title` run $tmp/notes.sh and $tmp/new.sh,
# which answer as the contract's §5, §6 and §9 say, and are exit 3 (no daemon) without them.
# `check ready` (INK-2) exits with $tmp/ready.rc and says $tmp/ready.err; the folder it was
# called in goes to $tmp/ready.cwd.
cat > "$tmp/agentink-cli" <<'INK'
#!/bin/sh
d=$(dirname "$0"); m=$(cat "$d/agentink-cli.mode" 2>/dev/null || echo none); echo "$*" >> "$d/agentink-cli.args"
case "$*" in *"host where"*) [ ! -f "$d/where.out" ] || cat "$d/where.out"; exit "$(cat "$d/where.rc" 2>/dev/null || echo 1)";; esac
case "$*" in *"check ready"*) pwd -P > "$d/ready.cwd"; [ ! -f "$d/ready.err" ] || cat "$d/ready.err" >&2; exit "$(cat "$d/ready.rc" 2>/dev/null || echo 0)";; esac
case "$*" in *"host notes"*) [ ! -f "$d/notes.sh" ] || . "$d/notes.sh"; exit 3;; esac
case "$*" in *"spec new --title"*) [ ! -f "$d/new.sh" ] || . "$d/new.sh"; exit 3;; esac
case "$*" in *"project list"*) [ "$m" = none ] || printf 'zz               rex        %s\n' "$(cat "$d/agentink-cli.repo")"; exit 0;; esac
case $m in
  ok) exit 0;;
  late) f=$(cat "$d/agentink-cli.spec"); n=''; for a in "$@"; do [ "$p" = --note ] && n=$a; p=$a; done
    case "$*" in *"spec level "*) l=$6; awk -v l="$l" '/^level: /{$0="level: " l} {print}' "$f" > "$f.t" && mv "$f.t" "$f"; n="level $l — $n";;
      *"spec move "*) awk -v s="$6" -v st="$8" '/^step: /{$0="step: " s} /^status: /{$0="status: " st} {print}' "$f" > "$f.t" && mv "$f.t" "$f";; esac
    printf -- '- 2000-01-01 00:00 — %s\n' "$n" >> "$f"; exit 3;;
  hang) exec sleep 30;;
  *) [ "$m" = 1 ] && echo "agentink-cli: 409 conflict" >&2; exit "$m";;
esac
INK
chmod +x "$tmp/agentink-cli"; AGENTINK_BIN="$tmp/agentink-cli"; FLOW_INK_ALARM=2; export FLOW_VAULT_PAUSE=0.01   # the pause between two reads, 1.5 s
FLOW="${FLOW_UNDER_TEST:-$here/flow.sh}"        # a mutated copy, to see a check go red
SPEC_FLOW_ROOT="$tmp/specs"; SPEC_VAULT_DIR="$tmp/no-vault-on-disk"; . "$FLOW"

# read, create and append over $FAKE. A number in $FAKE/.empty is how many of the
# next reads come back empty, as the CLI's do under load; a number in $FAKE/.mangle is
# how many of the next creates turn the first "ł" into U+FFFD, as the CLI's do at
# some byte offsets (TE-1, AW-29, AW-33, TE-2). A create or append over the bytes in
# $FAKE/.limit (9932 unless a check sets it) is always damaged so, as the CLI's were on
# UB-1's 218 KB architect note at every offset and on UB-2's analyst note at 9932.
vault_fake() {
  local cmd=$1 p='' content='' a n long=0; shift
  for a in "$@"; do case $a in path=*) p=${a#path=};; content=*) content=${a#content=};; esac; done
  [ "$(( $(printf '%s' "$content" | LC_ALL=C wc -c) ))" -gt "$(cat "$FAKE/.limit" 2>/dev/null || echo 9932)" ] && long=1
  [ "$long" = 1 ] && [ "$cmd" = create ] && [ "$(cat "$FAKE/.mangle" 2>/dev/null || echo 0)" = 0 ] && echo 1 > "$FAKE/.mangle"
  case $cmd in
    delete) rm "$FAKE/$p" && echo "Deleted: $p" ;;
    read) n=$(cat "$FAKE/.empty" 2>/dev/null || echo 0)
      if [ "$n" -gt 0 ]; then echo $((n-1)) > "$FAKE/.empty"; return 0; fi
      if [ -f "$FAKE/$p" ]; then cat "$FAKE/$p"; else echo "Error: File \"$p\" not found."; fi ;;
    create) mkdir -p "$(dirname "$FAKE/$p")"; n=$(cat "$FAKE/.mangle" 2>/dev/null || echo 0)
      if [ "$n" -gt 0 ]; then echo $((n-1)) > "$FAKE/.mangle"
        printf '%s\n' "$content" | perl -CSD -Mutf8 -pe 'if (!$d && s/ł/\x{FFFD}/) { $d = 1 }' > "$FAKE/$p"
      else printf '%s\n' "$content" > "$FAKE/$p"; fi
      echo "Created: $p" ;;
    append) if [ "$long" = 1 ]; then printf '%s\n' "$content" | perl -CSD -Mutf8 -pe 'if (!$d && s/ł/\x{FFFD}/) { $d = 1 }' >> "$FAKE/$p"
      else printf '%s\n' "$content" >> "$FAKE/$p"; fi ;;
  esac
}
obs_cli() { vault_fake "$@"; }                    # flow.sh's obs dispatches here in the vault mode
empty_reads() { echo "$1" > "$FAKE/.empty"; }
fails=0; check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; fails=$((fails+1)); fi; }

printf -- '---\nkanban-plugin: basic\n---\n\n## Backlog\n\n## Developer\n\n## QA\n\n## Done\n' > "$FAKE/$BOARD"
SPEC="$tmp/specs/ZZ-1-a-test.md"
printf -- '---\nid: ZZ-1\ntitle: A test\nstep: developer\nstatus: doing\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$SPEC"

resolve_spec ZZ-1 2>/dev/null
check "a spec that names no folder gets one, and then names it" \
  '[ -f "$FAKE/$IDX" ] && grep -q "^vault: $TDIR\$" "$SPEC"'
rm "$FAKE/$IDX"; empty_reads 0; resolve_spec ZZ-1 2>/dev/null
check "a spec that names its folder never gets a second index" '[ ! -f "$FAKE/$IDX" ]'
sed '/^vault: /d' "$SPEC" > "$SPEC.t" && mv "$SPEC.t" "$SPEC"; resolve_spec ZZ-1 2>/dev/null   # the folder back, for the rest
open_note qa none "QA"; N=$(note qa); body="$tmp/body"; echo "the result" > "$body"

empty_reads 3; set_section "$N" Work "$body"
check "a section is written through three empty reads" \
  'grep -qx "the result" "$FAKE/$N" && grep -qx "## Feedback" "$FAKE/$N" && grep -q "^- .* — opened\$" "$FAKE/$N"'

cp "$FAKE/$N" "$tmp/before"; echo "another" > "$body"; empty_reads 99; set_section "$N" Work "$body" 2>/dev/null
check "a read that never recovers writes nothing and says so" '[ $? -ne 0 ] && empty_reads 0 && cmp -s "$FAKE/$N" "$tmp/before"'

: > "$body"; empty_reads 1; set_section "$N" Work "$body" 2>/dev/null
check "an empty body is refused before the note is read" '[ $? -ne 0 ] && [ "$(cat "$FAKE/.empty")" = 1 ] && cmp -s "$FAKE/$N" "$tmp/before"'
empty_reads 0; set_section "$N" Work "$tmp/missing" 2>/dev/null
check "a missing body is refused and writes nothing" '[ $? -ne 0 ] && cmp -s "$FAKE/$N" "$tmp/before"'

printf '\n  \n' > "$body"; empty_reads 0; set_section "$N" Work "$body" 2>/dev/null
check "a body of blank lines is refused and writes nothing" '[ $? -ne 0 ] && cmp -s "$FAKE/$N" "$tmp/before"'

had=$TDIR; TDIR=''; open_note qa none "QA" 2>/dev/null
check "no ticket folder opens no note at the vault's root" '[ $? -ne 0 ] && [ ! -f "$FAKE/05-qa.md" ]'
empty_reads 1; note_log "$(note qa 2>/dev/null)" "work written" 2>/dev/null
check "no ticket folder logs to no note, before anything is read" '[ $? -ne 0 ] && [ "$(cat "$FAKE/.empty")" = 1 ] && [ ! -f "$FAKE/05-qa.md" ]'
empty_reads 0; TDIR=$had

open_note developer balanced "Developer"; D=$(note developer)
empty_reads 2; section_line "$D" Critique "round 1: one should"; section_line "$D" Critique "round 2: green"
check "a section line lands at the end of its section, dated by the clock" \
  'awk "/^## Critique\$/{c=1;next} /^## /{c=0} c" "$FAKE/$D" | grep -v "^\$" | tr "\n" "|" | grep -qE "^- [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2} — round 1: one should\|- [^|]* — round 2: green\|\$" && grep -qx "## Feedback" "$FAKE/$D"'

VAULT_DIR="$FAKE"; empty_reads 99; c=$(vault_read "$N" '^## Log$' 2>/dev/null)
check "a note the CLI reads as nothing is read from the vault's folder on disk" '[ -n "$c" ] && printf "%s\n" "$c" | grep -qx "the result"'
empty_reads 0; VAULT_DIR="$tmp/no-vault-on-disk"
empty_reads 1; vault_read 05-qa.md '^## Log$' >/dev/null 2>&1
check "a note's short name is refused before anything is read" '[ $? -ne 0 ] && [ "$(cat "$FAKE/.empty")" = 1 ]'
empty_reads 0

printf -- '- 2000-01-01 00:00 — %s\n' "work written" "feedback written" >> "$FAKE/$D"; empty_reads 2
check "a single cycle is finished, through empty reads" 'finished developer'

open_note architect hard "Architect"; for l in "work written" "feedback written" "work written"; do note_log "$(note architect)" "$l"; done
check "a cycle reopened after its feedback is not finished" '! finished architect'
for l in "work started: qa 1" "work written: qa 1" "feedback written: qa 1 red" "work started: qa 2" "work written: qa 2" "feedback written: qa 2 green"; do note_log "$N" "$l"; done
check "a second qa round whose feedback comes last is finished" 'finished qa'

cp "$SPEC" "$tmp/spec-before"; empty_reads 99; bump qa doing "gate started" 2>/dev/null
check "a refused bump leaves the spec as it was" '[ $? -ne 0 ] && empty_reads 0 && cmp -s "$SPEC" "$tmp/spec-before"'

bump qa doing "gate started"
check "a bump writes the spec, the index and where it stands" \
  'grep -qx "step: qa" "$SPEC" && grep -qx "step: qa" "$FAKE/$IDX" && grep -q " — gate started\$" "$FAKE/$IDX" && grep -q "^qa · doing — gate started" "$FAKE/$TDIR/summary.md" && grep -qx "## Decisions" "$FAKE/$TDIR/summary.md"'

rm "$FAKE/$TDIR/summary.md"; bump done done "closed"
check "a bump after the summary is deleted still closes" '[ $? -eq 0 ] && grep -qx "status: done" "$SPEC" && grep -q " — closed\$" "$FAKE/$IDX"'

move_card QA; move_card Done x
check "a card moves to one column and the board keeps its columns" \
  '[ "$(grep -c "ZZ-1" "$FAKE/$BOARD")" = 1 ] && grep -q "^- \[x\] .*ZZ-1" "$FAKE/$BOARD" && grep -qx "## Backlog" "$FAKE/$BOARD"'

printf -- '---\nid: ZZ-3\ntitle: Levels\nstep: analyst\nstatus: doing\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$tmp/specs/ZZ-3-levels.md"
resolve_spec ZZ-3 2>/dev/null
check "a spec with no level line runs at high" '[ "$LEVEL" = high ]'
set_level light "spec: one area, known files"
check "a level lands in the frontmatter, logged with who set it and why" \
  'grep -qx "level: light" "$SPEC" && [ "$(grep -c "^level: " "$SPEC")" = 1 ] && grep -q " — level light — spec: one area, known files\$" "$SPEC" && [ "$LEVEL" = light ]'
set_level medium "owner: medium"; set_level light "architect: the plan fits" 2>/dev/null
check "an actor does not lower the level the owner set" '[ $? -ne 0 ] && grep -qx "level: medium" "$SPEC" && [ "$LEVEL" = medium ]'
set_level high "architect: a new route"
check "an actor raises it" '[ $? -eq 0 ] && grep -qx "level: high" "$SPEC"'
set_level medium "architect: back to the owner's" && set_level light "owner: light"
check "an actor comes back down to the owner's level, and the owner lowers it" '[ $? -eq 0 ] && grep -qx "level: light" "$SPEC"'
set_level heavy "owner: x" 2>/dev/null
check "an unknown level is refused" '[ $? -ne 0 ] && grep -qx "level: light" "$SPEC"'
set_level medium 2>/dev/null
check "a level with nobody's name on it is refused" '[ $? -ne 0 ] && grep -qx "level: light" "$SPEC"'
printf -- '---\nid: ZZ-9\nstep: analyst\n---\n\n## Log\n' > "$tmp/nobranch.md"; cp "$tmp/nobranch.md" "$tmp/nobranch.before"
had=$SPEC; SPEC="$tmp/nobranch.md"; set_level light "spec: x" 2>/dev/null
check "a level that could not be written is not logged as set" '[ $? -ne 0 ] && cmp -s "$tmp/nobranch.md" "$tmp/nobranch.before"'
SPEC=''; set_level light "spec: x" 2>/dev/null </dev/null
check "a level with no spec file is refused" '[ $? -ne 0 ]'
SPEC=$had
LEVEL=''; resolve_spec ZZ-3 2>/dev/null
check "resolve reads the level back" '[ "$LEVEL" = light ]'

L="$tmp/specs/ZZ-2-a-light-one.md"
printf -- '---\nid: ZZ-2\ntitle: A light one\nstep: analyst\nstatus: todo\nmode: session\nlevel: light\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$L"
resolve_spec ZZ-2 2>/dev/null; bump architect doing "light: entered at the architect as planner"; next_actor >/dev/null
check "a light spec entered at the architect starts there, and no analyst note is opened" \
  '[ "$LEVEL" = light ] && [ "$NEXT" = architect ] && [ ! -f "$FAKE/$TDIR/01-analyst.md" ]'
open_note architect hard "Architect"; note_log "$(note architect)" "work written"; note_log "$(note architect)" "feedback written"; next_actor >/dev/null
check "its planner's feedback hands it to the developer" '[ "$NEXT" = developer ]'
bump developer doing "architect done"; set_level medium "developer: the diff reached a route"
bump architect doing "raised to medium: the diff reached a route"; next_actor >/dev/null
check "an actor sent back to is passed by while its note ends in feedback" '[ "$NEXT" = developer ]'
reopen architect "raised to medium"; next_actor >/dev/null
check "reopened, it is the next actor" '[ "$NEXT" = architect ]'
reopen analyst "raised" 2>/dev/null
check "reopening an actor with no note writes nothing" '[ $? -eq 0 ] && [ ! -f "$FAKE/$TDIR/01-analyst.md" ]'
bump developer doing "architect done"; set_level light "developer: smaller than planned" 2>/dev/null
check "an actor does not lower the level once the build has started" '[ $? -ne 0 ] && grep -qx "level: medium" "$SPEC"'
resolve_spec ZZ-1 2>/dev/null

# INK-8 R16: bump and set_level go through agentink-cli when this repository is a registered
# project; a hub that is down or silent leaves the write to flow.sh, one that refuses fails it.
echo "$REPO" > "$tmp/agentink-cli.repo"; echo "$SPEC" > "$tmp/agentink-cli.spec"; : > "$tmp/agentink-cli.args"
bump qa doing "no project here"
check "with no registered project a bump writes locally and asks agentink-cli nothing else" \
  '[ $? -eq 0 ] && grep -q " — no project here\$" "$SPEC" && ! grep -q "spec move" "$tmp/agentink-cli.args"'
echo ok > "$tmp/agentink-cli.mode"; cp "$SPEC" "$tmp/spec-before"; bump developer doing "through the hub"
check "the hub writes a bump: agentink-cli spec move with the project and origin flow, and no local spec write" \
  '[ $? -eq 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && grep -q "spec move ZZ-1 developer --status doing --note through the hub --project zz --origin flow" "$tmp/agentink-cli.args" && grep -q " — through the hub\$" "$FAKE/$IDX"'
for m in 2 3; do echo $m > "$tmp/agentink-cli.mode"; bump qa doing "hub exit $m" 2>"$tmp/err"
  check "agentink-cli exit $m writes locally and warns" '[ $? -eq 0 ] && grep -qx "step: qa" "$SPEC" && grep -q " — hub exit $m\$" "$SPEC" && grep -q "writing locally" "$tmp/err"'; done
echo hang > "$tmp/agentink-cli.mode"; bump developer doing "hub hung" 2>"$tmp/err"
check "a hub that hangs is cut off and the bump writes locally" '[ $? -eq 0 ] && grep -q " — hub hung\$" "$SPEC" && grep -q "writing locally" "$tmp/err"'
echo late > "$tmp/agentink-cli.mode"; bump developer doing "written late" 2>/dev/null
check "a hub that wrote and then timed out leaves no second log line" '[ $? -eq 0 ] && [ "$(grep -c " — written late\$" "$SPEC")" = 1 ]'
echo 1 > "$tmp/agentink-cli.mode"; cp "$SPEC" "$tmp/spec-before"; cp "$FAKE/$IDX" "$tmp/idx-before"; bump qa doing "refused" 2>"$tmp/err"
check "a refusal (409) fails the bump and writes nothing" \
  '[ $? -ne 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && cmp -s "$FAKE/$IDX" "$tmp/idx-before" && grep -q "409" "$tmp/err"'
echo ok > "$tmp/agentink-cli.mode"; : > "$tmp/agentink-cli.args"; bump done doing "closing"
check "bump done stays local" '[ $? -eq 0 ] && grep -qx "step: done" "$SPEC" && ! grep -q "spec move" "$tmp/agentink-cli.args"'
cp "$SPEC" "$tmp/spec-before"; set_level high "architect: through the hub"
check "the hub writes a level: agentink-cli spec level with the note" \
  '[ $? -eq 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && grep -q "spec level ZZ-1 high --note architect: through the hub --project zz --origin flow" "$tmp/agentink-cli.args" && [ "$LEVEL" = high ]'
echo 3 > "$tmp/agentink-cli.mode"; set_level high "architect: hub down" 2>/dev/null
check "a level with the hub down is written locally" '[ $? -eq 0 ] && grep -q " — level high — architect: hub down\$" "$SPEC"'
echo late > "$tmp/agentink-cli.mode"; set_level high "architect: level written late" 2>/dev/null
check "a level the hub wrote and then timed out on leaves no second log line" \
  '[ $? -eq 0 ] && [ "$(grep -c " — level high — architect: level written late\$" "$SPEC")" = 1 ] && grep -q "^- 2000-01-01 00:00 — level high — architect: level written late" "$SPEC" && [ "$LEVEL" = high ]'
echo 1 > "$tmp/agentink-cli.mode"; cp "$SPEC" "$tmp/spec-before"; set_level medium "owner: refused" 2>/dev/null
check "a level the hub refuses is not written" '[ $? -ne 0 ] && cmp -s "$SPEC" "$tmp/spec-before"'
echo ok > "$tmp/agentink-cli.mode"; : > "$tmp/agentink-cli.args"; register_spec
check "register_spec asks the hub to read the spec file" '[ $? -eq 0 ] && grep -q "spec new $SPEC --project zz --origin flow" "$tmp/agentink-cli.args"'
echo none > "$tmp/agentink-cli.mode"

# INK-2: in a project whose workflow guards its moves, a bump to Developer, QA or Done asks
# `agentink-cli check ready` first, in the checkout that holds the spec, and a no stops it whole.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
shop="$tmp/shop"; mkdir -p "$shop/docs/specs" "$shop/.agentink"; git -C "$shop" init -q
printf '{"transitions": [{"from": "*", "to": "qa", "guards": ["require_current_checks"]}]}\n' > "$shop/.agentink/workflow.json"
G="$shop/docs/specs/ZZ-40-guarded.md"
printf -- '---\nid: ZZ-40\ntitle: Guarded\nstep: developer\nstatus: doing\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Plan\n\nthe table\n\n## Log\n' > "$G"
in_shop() { SPEC_ROOT="$shop/docs/specs"; resolve_spec ZZ-40 2>/dev/null; }
all_of() { cat "$G" "$FAKE/$IDX" "$FAKE/$TDIR/summary.md" "$FAKE/$BOARD"; }
in_shop; move_card Developer; all_of > "$tmp/shop-before"
kept() { all_of | cmp -s - "$tmp/shop-before"; }

had=$REPO; REPO=$shop; echo "$shop" > "$tmp/agentink-cli.repo"; echo ok > "$tmp/agentink-cli.mode"   # a project the hub would write to
for r in "1 refused: ZZ-40 -> QA needs 1 more result" "4 G5 waits for the owner" "3 agentink-cli: no answer from the hub" "142 "; do
  echo "${r%% *}" > "$tmp/ready.rc"; printf '%s\n' "${r#* }" > "$tmp/ready.err"; : > "$tmp/agentink-cli.args"
  bump qa doing "not yet" 2>"$tmp/err" && move_card QA
  check "a guarded move stops at agentink-cli check ready's exit ${r%% *}, in its words, with nothing written" \
    'kept && grep -qF -- "${r#* }" "$tmp/err" && grep -q "bump qa stopped" "$tmp/err" && ! grep -q "spec move" "$tmp/agentink-cli.args"'
done
echo 0 > "$tmp/ready.rc"; echo 4 > "$tmp/agentink-cli.mode"; bump qa doing "not yet" 2>/dev/null
check "a hub that waits for the owner's answer at the move itself stops it too" '[ $? -ne 0 ] && kept'
REPO=$had; echo none > "$tmp/agentink-cli.mode"
echo 2 > "$tmp/ready.rc"; printf 'agentink-cli: unknown command "check"\n\nUsage: a page of it\n' > "$tmp/ready.err"
bump qa doing "not yet" 2>"$tmp/err"
check "an agentink-cli that knows no check stops a guarded move and names the build" '[ $? -ne 0 ] && kept && grep -q "Fix: just build" "$tmp/err" && ! grep -q "a page of it" "$tmp/err"'
( ink_bin() { :; }; bump qa doing "not yet" 2>"$tmp/err" )
check "so does no agentink-cli at all" '[ $? -ne 0 ] && kept && grep -q "Fix: just build" "$tmp/err"'

echo 1 > "$tmp/ready.rc"; : > "$tmp/agentink-cli.args"; bump architect doing "back to the plan"
check "a move that is never guarded asks nothing" '[ $? -eq 0 ] && ! grep -q "check ready" "$tmp/agentink-cli.args" && grep -qx "step: architect" "$G"'
echo '{"guards": ["require_accepted_plan"]}' > "$tmp/plan-only"; cp "$shop/.agentink/workflow.json" "$tmp/checks-only"; cp "$tmp/plan-only" "$shop/.agentink/workflow.json"
all_of > "$tmp/shop-before"; bump developer doing "no plan" 2>/dev/null
check "the guard on the accepted plan stops the way into Developer" '[ $? -ne 0 ] && kept'
mv "$shop/.agentink" "$shop/agentink-off"; mkdir "$tmp/.agentink"; cp "$tmp/plan-only" "$tmp/.agentink/workflow.json"; : > "$tmp/agentink-cli.args"; bump developer doing "nobody guards"
check "a workflow above the checkout guards nothing in it" '[ $? -eq 0 ] && ! grep -q "check ready" "$tmp/agentink-cli.args"'
rm -r "$tmp/.agentink"; mv "$shop/agentink-off" "$shop/.agentink"; cp "$tmp/checks-only" "$shop/.agentink/workflow.json"
echo 0 > "$tmp/ready.rc"; rm "$tmp/ready.err"; : > "$tmp/agentink-cli.args"; bump qa blocked "a row waits" && move_card QA
check "a yes lets the bump write: asked with the step, the status and 15 s, in the spec's checkout" \
  '[ $? -eq 0 ] && grep -qx "step: qa" "$G" && grep -q "ZZ-40" "$FAKE/$BOARD" && grep -qx -- "--timeout 15s check ready ZZ-40 --for qa --status blocked" "$tmp/agentink-cli.args" && [ "$(git -C "$(cat "$tmp/ready.cwd")" rev-parse --show-toplevel)" = "$(cd "$shop" && pwd -P)" ]'
empty_reads 99; : > "$tmp/agentink-cli.args"; bump developer doing "vault away" 2>/dev/null
check "a vault that does not read stops the bump before the hub stores anything" '[ $? -ne 0 ] && empty_reads 0 && ! grep -q "check ready" "$tmp/agentink-cli.args"'

git -C "$shop" add -A; git -C "$shop" -c user.name=t -c user.email=t@example.com -c core.hooksPath=/dev/null -c commit.gpgsign=false commit -qm one
git -C "$shop" worktree add -q "$tmp/shop-tree" -b tree; SPEC_ROOT="$tmp/shop-tree/docs/specs"; resolve_spec ZZ-40 2>/dev/null
bump qa doing "from a worktree"
check "from a worktree the question is asked there" '[ $? -eq 0 ] && [ "$(git -C "$(cat "$tmp/ready.cwd")" rev-parse --show-toplevel)" = "$(cd "$shop-tree" && pwd -P)" ] && ! grep -q "from a worktree" "$G"'
echo 3 > "$tmp/ready.rc"; bump qa doing "hub away" 2>/dev/null
check "and a silent hub stops it there too" '[ $? -ne 0 ] && ! grep -q "hub away" "$SPEC"'

# The close as the brief has it: qa's yes, the plan cut, then the brief's own line.
in_shop; last=$(sed -n 's/^ *\(bump done done .*\)$/\1/p' "$here/../commands/spec-close.md")
echo 0 > "$tmp/ready.rc"; bump done doing "qa done: gate green"; sed '/^the table$/d; s/^## Plan$/## Shipped/' "$G" > "$tmp/t" && cp "$tmp/t" "$G"
all_of > "$tmp/shop-before"; echo 1 > "$tmp/ready.rc"; ( eval "$last" ) 2>/dev/null
check "a refused close leaves the spec, the card and the summary as they were" '[ -n "$last" ] && kept'
echo 0 > "$tmp/ready.rc"; : > "$tmp/agentink-cli.args"; eval "$last" >/dev/null
check "a close in its real order passes: asked again after the plan is cut, then the summary goes and the card moves" \
  '[ $? -eq 0 ] && grep -q "check ready ZZ-40 --for done --status done" "$tmp/agentink-cli.args" && grep -qx "status: done" "$G" && [ ! -f "$FAKE/$TDIR/summary.md" ] && grep -q "^- \[x\] .*ZZ-40" "$FAKE/$BOARD"'
late=$(perl -0777 -ne 'while (/move_card (\w+)\b.{0,160}?\bbump \1\b/gis) { print "$ARGV: $1\n" }' "$here"/../commands/*.md "$here/../SKILL.md")
check "no brief moves the card before its bump" '[ -z "$late" ] || { echo "$late"; false; }'
SPEC_ROOT="$tmp/specs"; resolve_spec ZZ-1 2>/dev/null; rm -f "$tmp/ready.rc"

had=$REPO; REPO="$tmp/repo"; mkdir -p "$REPO"
git -C "$REPO" init -q; echo one > "$REPO/a"; echo skip > "$REPO/.gitignore"; git -C "$REPO" add a .gitignore
git -C "$REPO" -c user.name=t -c user.email=t@example.com -c core.hooksPath=/dev/null -c commit.gpgsign=false commit -qm one
echo two > "$REPO/b"; echo no > "$REPO/skip"; A=$(snap); echo three >> "$REPO/a"; B=$(snap)
check "a snap holds the untracked file and not the ignored one, and leaves the index alone" \
  '[ -n "$A" ] && git -C "$REPO" ls-tree --name-only "$A" | grep -qx b && ! git -C "$REPO" ls-tree --name-only "$A" | grep -qx skip && [ -z "$(git -C "$REPO" diff --cached --name-only)" ] && git -C "$REPO" status --porcelain | grep -q "^?? b"'
check "two snaps are a round's delta" '[ "$(git -C "$REPO" diff --name-only "$A" "$B")" = a ]'
mkdir "$REPO/nested"; git -C "$REPO/nested" init -q; C=$(snap 2>/dev/null)
check "a snap whose add fails prints no tree" '[ $? -ne 0 ] && [ -z "$C" ]'
rm -rf "$REPO/nested"
REPO=$had

Q="$tmp/plan.md"
printf -- '---\nid: ZZ-7\nstep: done\nstatus: done\n---\n' > "$tmp/specs/ZZ-7-closed.md"
printf -- '---\nid: ZZ-8\nstep: analyst\nstatus: todo\n---\n' > "$tmp/specs/ZZ-8-open.md"
printf '# A plan\n\n1. not the queue\n\n<!-- spec-queue -->\n1. ZZ-7 — closed already\n2. ZZ-8 — the open one\n   carried onto a second line\n3. A title nobody opened — its note — and more\n\n4. past the list\n' > "$Q"
queue_next "$Q"
check "a queue passes a closed spec by and gives the first open one" '[ $? -eq 0 ] && [ "$QN" = 2 ] && [ "$QID" = ZZ-8 ] && [ -z "$QTITLE" ]'
sed 's/^status: todo$/status: done/' "$tmp/specs/ZZ-8-open.md" > "$tmp/t" && mv "$tmp/t" "$tmp/specs/ZZ-8-open.md"; queue_next "$Q"
check "an entry nobody opened is a brief, titled up to its first dash" '[ $? -eq 0 ] && [ "$QN" = 3 ] && [ -z "$QID" ] && [ "$QTITLE" = "A title nobody opened" ]'
queue_claim "$Q" 3 ZZ-9
check "a claimed entry names its spec and keeps its title and note" 'grep -qx "3. ZZ-9 — A title nobody opened — its note — and more" "$Q" && grep -qx "1. not the queue" "$Q"'
queue_claim "$Q" 3 ZZ-10 2>/dev/null
check "an entry is claimed once" '[ $? -ne 0 ] && grep -q "^3\. ZZ-9 — " "$Q"'
queue_next "$Q" 2>/dev/null
check "an entry whose spec has no file stops the queue" '[ $? -eq 2 ]'
printf -- '---\nid: ZZ-9\nstep: done\nstatus: done\n---\n' > "$tmp/specs/ZZ-9-claimed.md"; queue_next "$Q"
check "a queue of closed specs is finished, and the list ends at its first blank line" '[ $? -eq 1 ] && [ -z "$QID$QTITLE" ]'
queue_next "$tmp/before" 2>/dev/null
check "a file with no queue is refused" '[ $? -eq 2 ]'

W="$TDIR/written.md"; bad=$(printf '\357\277\275')
printf -- '---\nid: x\n---\n# Tytuł\n\nzażółć gęślą\n' > "$tmp/new"
vault_write "$W" "$tmp/new" '^# Tytu'
check "an undamaged write lands as it was given, without a pad" '[ $? -eq 0 ] && cmp -s "$FAKE/$W" "$tmp/new"'
echo 1 > "$FAKE/.mangle"; vault_write "$W" "$tmp/new" '^# Tytu'
check "a write the CLI damages is written once more, one byte later, and lands whole" \
  '[ $? -eq 0 ] && ! grep -q "$bad" "$FAKE/$W" && [ "$(sed -n 4p "$FAKE/$W")" = "# Tytuł " ] && [ "$(sed -n 6p "$FAKE/$W")" = "zażółć gęślą" ] && [ "$(sed -n 1p "$FAKE/$W")" = "---" ]'
echo 3 > "$FAKE/.mangle"; vault_write "$W" "$tmp/new" '^# Tytu'
check "a write damaged three times lands whole on the fourth offset, three bytes later" \
  '[ $? -eq 0 ] && ! grep -q "$bad" "$FAKE/$W" && [ "$(sed -n 4p "$FAKE/$W")" = "# Tytuł   " ] && [ "$(sed -n 6p "$FAKE/$W")" = "zażółć gęślą" ]'
echo 4 > "$FAKE/.mangle"; vault_write "$W" "$tmp/new" '^# Tytu' 2>"$tmp/err"
check "a write damaged four times is refused and names the damage" '[ $? -ne 0 ] && grep -q "four times, 1 line(s) with U+FFFD" "$tmp/err"'
echo 0 > "$FAKE/.mangle"

{ printf -- '---\nid: x\n---\n# Tytuł\n'
  i=0; while [ $i -lt 1500 ]; do
    printf '\n## Sekcja %d\n\nzażółć gęślą jaźń, akapit %d w jednej linii\n\n- pozycja %d\n- druga pozycja %d\n' $i $i $i $i; i=$((i+1)); done
} > "$tmp/big"
vault_write "$W" "$tmp/big" '^# Tytu' 2>"$tmp/err"
check "a note over 100 KB lands whole, blank lines kept, in pieces the CLI does not damage" \
  '[ $? -eq 0 ] && [ "$(wc -c < "$tmp/big")" -gt 102400 ] && cmp -s "$FAKE/$W" "$tmp/big"'
echo 0 > "$FAKE/.mangle"
echo 6800 > "$FAKE/.limit"; vault_write "$W" "$tmp/big" '^# Tytu' 2>"$tmp/err"
check "a note in pieces the CLI damages is written again in smaller pieces, and lands as it was given" \
  '[ $? -eq 0 ] && cmp -s "$FAKE/$W" "$tmp/big"'
echo 0 > "$FAKE/.mangle"
{ cat "$tmp/big"; i=0; while [ $i -lt 20 ]; do
    printf '\n'; j=0; while [ $j -lt 40 ]; do printf 'zażółć gęślą '; j=$((j+1)); done; printf 'akapit %d\n' $i; i=$((i+1)); done
} > "$tmp/paragraphs"
vault_write "$W" "$tmp/paragraphs" '^# Tytu' 2>"$tmp/err"
check "paragraphs parted by blank lines are cut before a blank line, and the note lands as it was given" \
  '[ $? -eq 0 ] && cmp -s "$FAKE/$W" "$tmp/paragraphs"'
echo 0 > "$FAKE/.mangle"
echo 5000 > "$FAKE/.limit"; vault_write "$W" "$tmp/big" '^# Tytu' 2>"$tmp/err"
check "a note damaged at all four piece sizes is refused and names the damage" '[ $? -ne 0 ] && grep -q "four times" "$tmp/err"'
rm -f "$FAKE/.limit"; echo 0 > "$FAKE/.mangle"

cp "$SPEC" "$tmp/spec-before"; empty_reads 99; set_mode subagents 2>/dev/null
check "a mode whose index cannot be read leaves the spec as it was" '[ $? -ne 0 ] && empty_reads 0 && cmp -s "$SPEC" "$tmp/spec-before"'
set_mode subagents
check "a mode lands in the spec and in the index" \
  '[ $? -eq 0 ] && grep -qx "mode: subagents" "$SPEC" && grep -qx "mode: subagents" "$FAKE/$IDX" && [ "$(grep -c "^mode: " "$FAKE/$IDX")" = 1 ] && [ "$MODE" = subagents ]'

printf '| Behaviour | Where | Command | Result |\n|---|---|---|---|\n| G1. Seen | qa | `x` | ✅ shown |\n| G2. Unrun | qa | `x` |  |\n| G3 | vps | `x` | ⏭ not run — owner, 2000-01-01 |\n| G14. Red | qa | `x` | ❌ red |\n' > "$tmp/gate.md"
check "open rows are the gate rows neither green nor skipped" '[ "$(open_rows "$tmp/gate.md" | tr "\n" " ")" = "G2 G14 " ]'

# INK-19, folder mode: in a host mission's directory `agentink-cli host where` says host, and the
# notes are files the daemon carries to the hub. The fake agentink-cli answers as the contract does.
vault_sum() { find "$FAKE" -type f ! -name '.*' -exec cksum {} + | sort; }
in_zone() { [ "$1" = "$Z1" ] || [ "$1" = "$Z2" ]; }   # the minute may turn between two reads of the clock
HN="$tmp/hostnotes"; MIS="$tmp/mission"; ZONE=Pacific/Kiritimati; mkdir -p "$HN" "$MIS"; git -C "$MIS" init -q
printf 'host: vps-1\nproject: vpsproj\nrepo: owner/x\ndir: %s\nspec: ZZ-20\nnotes_dir: %s\nzone: %s\nconnected: yes\nlast_contact: 2026-12-21T10:00:00Z\n' "$MIS" "$HN" "$ZONE" > "$tmp/where.out"
F="$tmp/specs/ZZ-20-on-a-host.md"
printf -- '---\nid: ZZ-20\ntitle: On a host\nstep: analyst\nstatus: doing\nlevel: medium\nbranch: main\nrepo: x\nvault: Tickets/ZZ-20-on-a-host\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$F"
V0=$(vault_sum); here_was=$(pwd); cd "$MIS" || exit 1
echo 0 > "$tmp/where.rc"; echo ok > "$tmp/agentink-cli.mode"; echo "$F" > "$tmp/agentink-cli.spec"; : > "$tmp/agentink-cli.args"
Z1=$(TZ=$ZONE date '+%Y-%m-%d %H:%M'); . "$FLOW"; Z2=$(TZ=$ZONE date '+%Y-%m-%d %H:%M'); obs_cli() { vault_fake "$@"; }
check "in a host mission's directory flow.sh takes folder mode, its clock in the hub's zone" \
  '[ "$FLOW_MODE" = folder ] && [ "$HOST_PROJECT" = vpsproj ] && in_zone "$NOW" && [ "$(date +%H)" != "$(TZ=$ZONE date +%H)" ]'
resolve_spec "" 2>/dev/null
check "/spec with no number on a host takes this directory's spec, its folder under notes_dir" \
  '[ "$ID" = ZZ-20 ] && [ "$SPEC" = "$F" ] && [ "$TDIR" = "$HN/ZZ-20" ] && grep -qx "id: ZZ-20" "$HN/ZZ-20/_index.md" && [ -f "$HN/ZZ-20/summary.md" ] && grep -qx "vault: Tickets/ZZ-20-on-a-host" "$F" && [ "$(vault_sum)" = "$V0" ]'
bad=0; for p in "$HN/../x.md" "$HN/ZZ-20/../x.md" "$HN/./x.md" "$HN/ZZ-20/a b.md" "$HN/ZZ-20/-x.md" "$HN/ZZ-20/x.txt" "$HN/ZZ-20/sub/x.md" "$HN/x.md" "$MIS/x.md" "$HN/ZZ-20/.x.md" "$HN/ZZ-20/../../x.md
ok.md" "$HN/ZZ-20/../../x.md$(printf '\r')ok.md"; do
  obs create path="$p" content=x 2>/dev/null && bad=$((bad+1)); done
obs create path="$HN/ZZ-20/_ok-1.2.md" content=fine >/dev/null; okw=$?
check "a host writes a note only as notes_dir/<ID>/<name> with a name the hub takes (§6)" \
  '[ $bad -eq 0 ] && [ $okw -eq 0 ] && grep -qx fine "$HN/ZZ-20/_ok-1.2.md" && [ -z "$(find "$tmp" -name x.md -o -name "a b.md" -o -name -x.md -o -name x.txt -o -name .x.md -o -name "x.md*")" ]'
rm "$HN/ZZ-20/_ok-1.2.md"
printf -- '---\nid: ZZ-21\ntitle: Hub notes\nstep: architect\nstatus: doing\nlevel: medium\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$tmp/specs/ZZ-21-hub-notes.md"
printf 'mkdir -p "%s/ZZ-21"; printf -- "---\\nid: ZZ-21\\nfrom: hub\\n---\\n" > "%s/ZZ-21/_index.md"; printf "fresh: yes\\n"; exit 0\n' "$HN" "$HN" > "$tmp/notes.sh"
resolve_spec ZZ-21 2>/dev/null
check "a spec whose folder is not here yet takes the hub's notes, never a second index" \
  '[ "$TDIR" = "$HN/ZZ-21" ] && grep -qx "from: hub" "$HN/ZZ-21/_index.md" && [ ! -f "$HN/ZZ-21/summary.md" ]'
rm "$tmp/notes.sh"; resolve_spec ZZ-20 2>/dev/null
cat > "$tmp/notes.sh" <<'NOTES'
mkdir -p "$(cat "$d/hn")/ZZ-20"; printf -- '---\nticket: ZZ-20\nactor: analyst\n---\n## Work\n\nfrom the hub\n\n## Log\n- 2026-12-21 10:00 — feedback written\n' > "$(cat "$d/hn")/ZZ-20/01-analyst.md"
printf 'fresh: no\nsource: hub\nas_of: 2026-12-21T10:00:00Z\n'; exit 0
NOTES
echo "$HN" > "$tmp/hn"; open_note researcher hard "Researcher"; R=$(note researcher)
check "an actor on a host starts from the hub's notes, and its log says they are not fresh" \
  'grep -qx "from the hub" "$HN/ZZ-20/01-analyst.md" && grep -qx "actor: researcher" "$R" && grep -q " — notes not fresh: source hub, as of 2026-12-21T10:00:00Z\$" "$R" && ! grep -q "no note of" "$R"'
open_note researcher hard "Researcher"; open_note researcher hard "Researcher"
check "an actor opened again on the same stale notes adds no second line" '[ "$(grep -c " — notes not fresh" "$R")" = 1 ] && ! grep -q " — notes fresh" "$R"'
printf 'printf "fresh: yes\\nsource: hub\\nas_of: x\\n"; exit 0\n' > "$tmp/notes.sh"; open_note qa none "QA"
check "an actor whose predecessors left no note on the hub says so in its log" \
  'grep -q " — no note of architect, developer here: none came from the hub" "$(note qa)" && ! grep -q "not fresh" "$(note qa)"'
cp "$F" "$tmp/spec-before"; : > "$tmp/agentink-cli.args"; bump researcher doing "on the host"
check "a bump from a mission directory reaches the hub by the host's project, with 8 s to answer" \
  '[ $? -eq 0 ] && grep -qx -- "--timeout 8s spec move ZZ-20 researcher --status doing --note on the host --project vpsproj --origin flow" "$tmp/agentink-cli.args" && ! grep -q "project list" "$tmp/agentink-cli.args" && cmp -s "$F" "$tmp/spec-before" && grep -qx "step: researcher" "$IDX" && grep -q "^researcher · doing — on the host" "$TDIR/summary.md" && [ "$(vault_sum)" = "$V0" ]'
mkdir -p "$tmp/.agentink"; echo '{"guards": ["require_current_checks"]}' > "$tmp/.agentink/workflow.json"; git -C "$tmp" init -q; : > "$tmp/agentink-cli.args"
bump researcher doing "back" 2>"$tmp/err"; q0=$(cat "$tmp/err"); bump developer doing "guarded on the host" 2>"$tmp/err"
check "a guarded move on a host asks for no checks and says so" \
  '[ $? -eq 0 ] && [ -z "$q0" ] && ! grep -q "check ready" "$tmp/agentink-cli.args" && grep -q "not checked: a host has no spec routes" "$tmp/err"'
rm -r "$tmp/.agentink" "$tmp/.git"
echo late > "$tmp/agentink-cli.mode"; bump researcher doing "written late on the host" 2>/dev/null
check "a move the hub answered too late leaves one log line" '[ $? -eq 0 ] && [ "$(grep -c " — written late on the host\$" "$F")" = 1 ]'
echo 3 > "$tmp/agentink-cli.mode"; Z1=$(TZ=$ZONE date '+%Y-%m-%d %H:%M'); bump architect doing "no answer on the host" 2>"$tmp/err"; Z2=$(TZ=$ZONE date '+%Y-%m-%d %H:%M')
line=$(grep " — no answer on the host\$" "$F" | sed -E 's/^- ([0-9-]+ [0-9:]+) — .*/\1/')
check "a move with no answer is written here, its log line at the hub's zone time" \
  '[ $? -eq 0 ] && grep -qx "step: architect" "$F" && in_zone "$line" && grep -q "the daemon sends it later" "$tmp/err"'
echo 1 > "$tmp/agentink-cli.mode"; cp "$F" "$tmp/spec-before"; cp "$IDX" "$tmp/idx-before"; cp "$TDIR/summary.md" "$tmp/sum-before"; bump qa doing "refused on the host" 2>/dev/null
check "a move the hub refuses on a host fails and writes nothing here" \
  '[ $? -ne 0 ] && cmp -s "$F" "$tmp/spec-before" && cmp -s "$IDX" "$tmp/idx-before" && cmp -s "$TDIR/summary.md" "$tmp/sum-before"'
echo ok > "$tmp/agentink-cli.mode"; cp "$F" "$tmp/spec-before"; cp "$IDX" "$tmp/idx-before"; : > "$tmp/agentink-cli.args"; bump done done "closed" 2>"$tmp/err"
check "step done from a host is refused, writes nothing and asks the hub nothing" \
  '[ $? -ne 0 ] && cmp -s "$F" "$tmp/spec-before" && cmp -s "$IDX" "$tmp/idx-before" && [ ! -s "$tmp/agentink-cli.args" ] && grep -q "closes on the Mac" "$tmp/err"'
move_card Developer; mc=$?; obs create path="$BOARD" content="x" overwrite 2>/dev/null; oc=$?; board_sync >/dev/null
check "a host has no board: move_card does nothing, and a write outside the notes folder is refused" \
  '[ $? -ne 0 ] && [ $mc -eq 0 ] && [ $oc -ne 0 ] && [ ! -e "$MIS/$BOARD" ] && [ "$(vault_sum)" = "$V0" ]'
: > "$tmp/agentink-cli.args"; set_level high "architect: on the host"
check "a level on a host goes to the hub by the host's project" \
  '[ $? -eq 0 ] && grep -qx -- "--timeout 8s spec level ZZ-20 high --note architect: on the host --project vpsproj --origin flow" "$tmp/agentink-cli.args"'
# A caller under `set -eu`, agentink-cli found on PATH: the hub's notes not coming (exit 3) must not end it.
rm -f "$tmp/notes.sh"; echo 3 > "$tmp/agentink-cli.mode"; mkdir -p "$tmp/bin"; printf '#!/bin/sh\nexec "%s" "$@"\n' "$tmp/agentink-cli" > "$tmp/bin/agentink-cli"; chmod +x "$tmp/bin/agentink-cli"; seu=''
for sh in bash zsh; do
  seu="$seu$(env -u AGENTINK_BIN PATH="$tmp/bin:$PATH" FLOW="$FLOW" SPEC_FLOW_ROOT="$tmp/specs" SPEC_VAULT_DIR="$tmp/none" FLOW_INK_ALARM=2 \
    "$sh" -c 'set -eu; . "$FLOW"; resolve_spec ZZ-20; open_note developer balanced "Developer"; bump developer doing "no answer under set -eu"; set_level high "architect: no answer under set -eu"; echo "$FLOW_MODE"' 2>/dev/null | tail -1) "; done
check "a caller under set -e and set -u in bash and zsh sources flow.sh on a host and opens a note" \
  '[ "$seu" = "folder folder " ] && grep -q " — notes not brought from the hub (agentink-cli host notes exit 3)" "$(note developer)" && [ "$(grep -c " — no answer under set -eu\$" "$F")" = 2 ] && [ "$(grep -c " — level high — architect: no answer under set -eu\$" "$F")" = 2 ] && grep -qx "level: high" "$F"'
echo ok > "$tmp/agentink-cli.mode"
cat > "$tmp/new.sh" <<'NEW'
f="$PWD/docs/specs/ZZ-30-a-new-one.md"; mkdir -p "$PWD/docs/specs"
printf -- '---\nid: ZZ-30\ntitle: A new one\nstep: analyst\nstatus: todo\nlevel: light\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$f"; printf 'id: ZZ-30\npath: %s\n' "$f"; exit 0
NEW
: > "$tmp/agentink-cli.args"; SPEC_ROOT="$MIS/docs/specs"; spec_new_title "A new one" session light; register_spec
check "a new spec on a host is opened by agentink-cli spec new --title in this worktree, resolved there, and register_spec asks nothing more" \
  '[ "$ID" = ZZ-30 ] && [ "$SPEC" = "$MIS/docs/specs/ZZ-30-a-new-one.md" ] && [ "$TDIR" = "$HN/ZZ-30" ] && [ "$LEVEL" = light ] && grep -qx -- "--timeout 8s spec new --title A new one --mode session --level light --project vpsproj --origin flow" "$tmp/agentink-cli.args" && [ "$(grep -c "spec new" "$tmp/agentink-cli.args")" = 1 ]'
printf 'printf "id: ZZ-31\\npath: %s/docs/specs/ZZ-31-gone.md\\n"; exit 0\n' "$MIS" > "$tmp/new.sh"; ID=''; SPEC=''; spec_new_title "Gone" 2>"$tmp/err"
check "a new spec whose file is not where the hub says stops, and says so" '[ $? -ne 0 ] && [ -z "$ID" ] && grep -q "ZZ-31-gone.md is not here" "$tmp/err"'
printf 'printf "id: ZZ-32\\npath: %s\\n"; exit 0\n' "$MIS/docs/specs/ZZ-30-a-new-one.md" > "$tmp/new.sh"; ID=''; SPEC=''; spec_new_title "Other" 2>"$tmp/err"
check "a new spec whose file holds another id stops" '[ $? -ne 0 ] && [ -z "$ID" ] && grep -q "is not here with that id" "$tmp/err"'
mkdir -p "$tmp/clone/docs/specs"; git -C "$tmp/clone" init -q; printf -- '---\nid: ZZ-33\n---\n' > "$tmp/clone/docs/specs/ZZ-33-in-the-clone.md"
printf 'printf "id: ZZ-33\\npath: %s\\n"; exit 0\n' "$tmp/clone/docs/specs/ZZ-33-in-the-clone.md" > "$tmp/new.sh"; ID=''; SPEC=''; spec_new_title "Clone" 2>"$tmp/err"
check "a new spec the hub wrote into another worktree is refused, naming it, and the specs root stays" \
  '[ $? -ne 0 ] && [ -z "$ID$SPEC" ] && [ "$SPEC_ROOT" = "$MIS/docs/specs" ] && grep -q "ZZ-33-in-the-clone.md, in .*clone, not in this worktree" "$tmp/err"'
vars() { printf '%s|' "$ID" "$TITLE" "$NAME" "$SPEC" "$EXTRA" "$TDIR" "$IDX" "$MODE" "$LEVEL"; }
sed 's/ZZ-30/ZZ-34/' "$MIS/docs/specs/ZZ-30-a-new-one.md" > "$MIS/docs/specs/ZZ-34-real.md"; ln -s ZZ-34-real.md "$MIS/docs/specs/ZZ-34-link.md"
printf 'printf "id: ZZ-34\\npath: %s\\n"; exit 0\n' "$MIS/docs/specs/ZZ-34-link.md" > "$tmp/new.sh"; resolve_spec ZZ-30 >/dev/null 2>&1; v0=$(vars); spec_new_title "Two files" 2>"$tmp/err"
check "a new spec that resolves to another file than the hub's stops, changes no variable and opens no folder" \
  '[ $? -ne 0 ] && [ "$(vars)" = "$v0" ] && [ "$ID" = ZZ-30 ] && [ ! -e "$HN/ZZ-34" ] && grep -q "resolves here to .*ZZ-34-real.md, not to the hub" "$tmp/err"'
sed 's/ZZ-30/ZZ-35/' "$MIS/docs/specs/ZZ-30-a-new-one.md" > "$MIS/docs/specs/ZZ-35-through-a-link.md"; ln -s "$MIS/docs/specs" "$tmp/logi"
printf 'printf "id: ZZ-35\\npath: %s\\n"; exit 0\n' "$tmp/logi/ZZ-35-through-a-link.md" > "$tmp/new.sh"; spec_new_title "Through a link" 2>"$tmp/err"
check "a new spec the hub names through a symlinked directory is this worktree's, and opens" \
  '[ $? -eq 0 ] && [ "$ID" = ZZ-35 ] && [ "$SPEC" = "$MIS/docs/specs/ZZ-35-through-a-link.md" ] && [ -f "$HN/ZZ-35/_index.md" ]'
printf 'f="$PWD/docs/specs/ZZ-30-a-new-one.md"; printf "id: ZZ-30\\npath: %%s\\n" "$f"; exit 0\n' > "$tmp/new.sh"; nr=''
for sh in bash zsh; do
  nr="$nr$(env FLOW="$FLOW" AGENTINK_BIN="$tmp/agentink-cli" SPEC_FLOW_ROOT="$tmp/no-specs-here" SPEC_VAULT_DIR="$tmp/none" FLOW_INK_ALARM=2 \
    "$sh" -c 'set -eu; . "$FLOW"; spec_new_title "No specs dir"; echo opened' 2>&1 \
    | awk '/not in this worktree.s .*no-specs-here: work on ZZ-30 there/ {m++} /^opened$/ {o++} END {printf "%d-%d", m, o}') "; done
check "a worktree with no specs directory refuses with its message under set -e and set -u in bash and zsh, and goes no further" '[ "$nr" = "1-0 1-0 " ]'
rm "$tmp/new.sh"; ID=''; SPEC=''; spec_new_title "Offline one" 2>"$tmp/err"
check "a new spec with no connection opens nothing, and a retry is safe" '[ $? -ne 0 ] && [ -z "$ID" ] && grep -q "no spec opened" "$tmp/err" && grep -q "the same title returns the same spec" "$tmp/err"'
SPEC_ROOT="$tmp/specs"
echo 3 > "$tmp/where.rc"; cp "$F" "$tmp/spec-before"; : > "$tmp/agentink-cli.args"
. "$FLOW" 2>"$tmp/err"; src=$?; obs_cli() { vault_fake "$@"; }
out=$(resolve_spec ZZ-20); rr=$?; bump qa doing "stopped" 2>/dev/null; br=$?; set_level high "owner: stopped" 2>/dev/null; sl=$?
check "on a host whose daemon does not answer, flow.sh stops, says what to start and writes nothing" \
  '[ $src -eq 3 ] && [ $rr -ne 0 ] && [ $br -ne 0 ] && [ $sl -ne 0 ] && grep -q "agentink-cli host run" "$tmp/err" && printf "%s" "$out" | grep -q "agentink-cli host run" && cmp -s "$F" "$tmp/spec-before" && [ "$(grep -c "spec \(move\|level\)" "$tmp/agentink-cli.args")" = 0 ] && [ "$(vault_sum)" = "$V0" ]'
cp "$tmp/where.out" "$tmp/where.host"; grep -v '^host:' "$tmp/where.host" > "$tmp/where.out"; . "$FLOW" 2>/dev/null; src=$?
check "exit 3 with no host: line is no host: the vault, as before (§9)" '[ $src -eq 0 ] && [ "$FLOW_MODE" = vault ]'
cp "$tmp/where.host" "$tmp/where.out"; echo 142 > "$tmp/where.rc"; . "$FLOW" 2>/dev/null; src=$?
check "a where the alarm cut after its host: line stops, never the vault" '[ $src -eq 3 ] && [ "$FLOW_MODE" = stopped ]'
grep -v '^host:' "$tmp/where.host" > "$tmp/where.out"; . "$FLOW" 2>/dev/null; src=$?
check "a where the alarm cut before any host: line is the vault" '[ $src -eq 0 ] && [ "$FLOW_MODE" = vault ]'
grep -v '^notes_dir:' "$tmp/where.host" > "$tmp/where.out"; echo 0 > "$tmp/where.rc"; . "$FLOW" 2>"$tmp/err"; src=$?
check "a where that names no notes_dir stops (an agentink-cli older than the daemon)" '[ $src -eq 3 ] && [ "$FLOW_MODE" = stopped ] && grep -q "no notes_dir" "$tmp/err"'
cp "$tmp/where.host" "$tmp/where.out"; obs_cli() { vault_fake "$@"; }
cd "$here_was" || exit 1; echo 1 > "$tmp/where.rc"; echo none > "$tmp/agentink-cli.mode"; rm -f "$tmp/notes.sh"

# The Mac path: one run of the vault's writers over today's flow.sh (FLOW_BASELINE, the
# commit before folder mode) and over this one, `agentink-cli host where` answering 1 (not a host)
# or 2 (an agentink-cli without `host`): the vault, the spec, what was printed and what agentink-cli was
# asked must be the same bytes, but for the one `host where` call. The baseline moves when
# the vault path changes on purpose: FLOW_BASELINE=<that commit> bash flow.test.sh, then
# the default below to it in the same commit.
mac_run() {                                      # $1 = flow.sh, $2 = where.rc, $3 = where the result goes: each run in a folder of its own, its path in the result cut to MAC
  local m="$3.run/mac"; mkdir -p "$m/vault/Boards" "$m/specs" "$3"
  ( o="$m"; cd "$o" || exit 1; cp "$tmp/agentink-cli" "$o/agentink-cli"; echo "$2" > "$o/where.rc"
    AGENTINK_BIN="$o/agentink-cli"; FLOW_INK_ALARM=2; SPEC_FLOW_ROOT="$o/specs"; SPEC_VAULT_DIR="$o/none"; FAKE="$o/vault"
    printf -- '---\nkanban-plugin: basic\n---\n\n## Backlog\n\n## Analyst\n\n## Researcher\n\n## Architect\n\n## Developer\n\n## QA\n\n## Done\n' > "$FAKE/Boards/Pipeline.md"
    S="$o/specs/ZZ-1-mac.md"; echo "$S" > "$o/agentink-cli.spec"; echo "$o" > "$o/agentink-cli.repo"
    printf -- '---\nid: ZZ-1\ntitle: Mac\nstep: analyst\nstatus: todo\nlevel: medium\nbranch: main\nrepo: x\nupdated: 2000-01-01\ntags: []\n---\n<!-- spec-card -->\n\n## Log\n' > "$S"
    { . "$1"; echo "sourced $?"
      if grep -q '^obs_cli()' "$1"; then obs_cli() { vault_fake "$@"; }; else obs() { vault_fake "$@"; }; fi
      NOW='2001-02-03 04:05'; TODAY=2001-02-03; echo "the work" > "$o/body"
      spec_check; echo "check $?"; resolve_spec ZZ-1; echo "resolve $? $ID $TDIR $IDX"
      open_note analyst hard "Analyst"; echo "open $?"; set_section "$(note analyst)" Work "$o/body"; echo "section $?"
      note_log "$(note analyst)" "work written"; note_log "$(note analyst)" "feedback written"; finished analyst; echo "finished $?"
      bump researcher doing "no project"; echo "bump $?"
      echo ok > "$o/agentink-cli.mode"; bump architect doing "through the hub"; echo "bump $?"
      echo 3 > "$o/agentink-cli.mode"; bump architect doing "hub down"; echo "bump $?"
      echo late > "$o/agentink-cli.mode"; bump developer doing "late"; echo "bump $?"
      echo 1 > "$o/agentink-cli.mode"; bump qa doing "refused"; echo "bump $?"
      echo ok > "$o/agentink-cli.mode"; set_level high "owner: up"; echo "level $? $LEVEL"; set_mode subagents; echo "mode $? $MODE"
      register_spec; echo "register $?"; move_card Developer; echo "card $?"; next_actor; board_sync; echo "sync $?"
      rm "$FAKE/$TDIR/summary.md"; bump done done "closed"; echo "done $?"; move_card Done x; echo "card $?"
    } > "$o/out" 2>&1 )
  grep -c ' host where$' "$m/agentink-cli.args" > "$3.where"; grep -v ' host where$' "$m/agentink-cli.args" > "$m/asked"
  rm -f "$m/agentink-cli.args" "$m/agentink-cli" "$m/where.rc"
  find "$m" -type f -exec perl -pi -e 'BEGIN { $m = shift } s/\Q$m\E/MAC/g' "$m" {} +
  cp -R "$m/." "$3"
}
if git -C "$here" show "${FLOW_BASELINE:-28bedd4}:./flow.sh" > "$tmp/flow.baseline.sh" 2>/dev/null; then
  # That commit predates the rename to agentinkd and agentink-cli (ADR 0044, 0045): compare behaviour, not names.
  perl -pi -e 's/inkd did not answer \(ink exit/agentinkd did not answer (agentink-cli exit/' "$tmp/flow.baseline.sh"
  mac_run "$tmp/flow.baseline.sh" 1 "$tmp/mac-today" & mac_run "$FLOW" 1 "$tmp/mac-1" & mac_run "$FLOW" 2 "$tmp/mac-2" & wait
  check "the Mac path, not a host or an agentink-cli without host, is byte for byte today's" \
    'grep -q "^bump 0" "$tmp/mac-today/out" && diff -r "$tmp/mac-today" "$tmp/mac-1" >&2 && diff -r "$tmp/mac-today" "$tmp/mac-2" >&2 && [ "$(cat "$tmp/mac-today.where")" = 0 ] && [ "$(cat "$tmp/mac-1.where")" = 1 ] && [ "$(cat "$tmp/mac-2.where")" = 1 ]'
else
  echo "skip the Mac path against today's flow.sh: no commit ${FLOW_BASELINE:-28bedd4} here (an installed copy)"
fi

rm -rf "$tmp"; [ "$fails" = 0 ] && echo "flow.sh: all checks passed" || { echo "flow.sh: $fails failed"; exit 1; }
