# Self-check of flow.sh's guarded vault writers, the level and the snapshot, over a
# directory standing in for the vault: `bash flow.test.sh` and `zsh flow.test.sh`. Needs no Obsidian. About
# fifteen seconds, most of it the two reads that never recover.

here=$(cd "$(dirname "$0")" && pwd); tmp=$(mktemp -d); FAKE="$tmp/vault"
mkdir -p "$tmp/specs" "$FAKE/Boards"
# A stand-in for ink (INK-8 R16): $tmp/ink.mode says how the hub answers — none (no
# project registered here, the default), ok, late (writes the spec, then times out),
# 1, 2, 3 (exit codes) or hang. Each call's arguments land in $tmp/ink.args.
cat > "$tmp/ink" <<'INK'
#!/bin/sh
d=$(dirname "$0"); m=$(cat "$d/ink.mode" 2>/dev/null || echo none); echo "$*" >> "$d/ink.args"
case "$*" in *"project list"*) [ "$m" = none ] || printf 'zz               rex        %s\n' "$(cat "$d/ink.repo")"; exit 0;; esac
case $m in
  ok) exit 0;;
  late) f=$(cat "$d/ink.spec"); n=''; for a in "$@"; do [ "$p" = --note ] && n=$a; p=$a; done
    case "$*" in *"spec level "*) l=$6; awk -v l="$l" '/^level: /{$0="level: " l} {print}' "$f" > "$f.t" && mv "$f.t" "$f"; n="level $l — $n";; esac
    printf -- '- 2000-01-01 00:00 — %s\n' "$n" >> "$f"; exit 3;;
  hang) exec sleep 30;;
  *) [ "$m" = 1 ] && echo "ink: 409 conflict" >&2; exit "$m";;
esac
INK
chmod +x "$tmp/ink"; AGENTINK_BIN="$tmp/ink"; FLOW_INK_ALARM=2
SPEC_FLOW_ROOT="$tmp/specs"; SPEC_VAULT_DIR="$tmp/no-vault-on-disk"; . "$here/flow.sh"

# read, create and append over $FAKE. A number in $FAKE/.empty is how many of the
# next reads come back empty, as the CLI's do under load; a number in $FAKE/.mangle is
# how many of the next creates turn the first "ł" into U+FFFD, as the CLI's do at
# some byte offsets (TE-1, AW-29, AW-33, TE-2). A create or append over the bytes in
# $FAKE/.limit (9932 unless a check sets it) is always damaged so, as the CLI's were on
# UB-1's 218 KB architect note at every offset and on UB-2's analyst note at 9932.
obs() {
  local cmd=$1 p='' content='' a n long=0; shift
  for a in "$@"; do case $a in path=*) p=${a#path=};; content=*) content=${a#content=};; esac; done
  [ "$(( $(printf '%s' "$content" | LC_ALL=C wc -c) ))" -gt "$(cat "$FAKE/.limit" 2>/dev/null || echo 9932)" ] && long=1
  [ "$long" = 1 ] && [ "$cmd" = create ] && [ "$(cat "$FAKE/.mangle" 2>/dev/null || echo 0)" = 0 ] && echo 1 > "$FAKE/.mangle"
  case $cmd in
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

# INK-8 R16: bump and set_level go through ink when this repository is a registered
# project; a hub that is down or silent leaves the write to flow.sh, one that refuses fails it.
echo "$REPO" > "$tmp/ink.repo"; echo "$SPEC" > "$tmp/ink.spec"; : > "$tmp/ink.args"
bump qa doing "no project here"
check "with no registered project a bump writes locally and asks ink nothing else" \
  '[ $? -eq 0 ] && grep -q " — no project here\$" "$SPEC" && ! grep -q "spec move" "$tmp/ink.args"'
echo ok > "$tmp/ink.mode"; cp "$SPEC" "$tmp/spec-before"; bump developer doing "through the hub"
check "the hub writes a bump: ink spec move with the project and origin flow, and no local spec write" \
  '[ $? -eq 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && grep -q "spec move ZZ-1 developer --status doing --note through the hub --project zz --origin flow" "$tmp/ink.args" && grep -q " — through the hub\$" "$FAKE/$IDX"'
for m in 2 3; do echo $m > "$tmp/ink.mode"; bump qa doing "hub exit $m" 2>"$tmp/err"
  check "ink exit $m writes locally and warns" '[ $? -eq 0 ] && grep -qx "step: qa" "$SPEC" && grep -q " — hub exit $m\$" "$SPEC" && grep -q "writing locally" "$tmp/err"'; done
echo hang > "$tmp/ink.mode"; bump developer doing "hub hung" 2>"$tmp/err"
check "a hub that hangs is cut off and the bump writes locally" '[ $? -eq 0 ] && grep -q " — hub hung\$" "$SPEC" && grep -q "writing locally" "$tmp/err"'
echo late > "$tmp/ink.mode"; bump developer doing "written late" 2>/dev/null
check "a hub that wrote and then timed out leaves no second log line" '[ $? -eq 0 ] && [ "$(grep -c " — written late\$" "$SPEC")" = 1 ]'
echo 1 > "$tmp/ink.mode"; cp "$SPEC" "$tmp/spec-before"; cp "$FAKE/$IDX" "$tmp/idx-before"; bump qa doing "refused" 2>"$tmp/err"
check "a refusal (409) fails the bump and writes nothing" \
  '[ $? -ne 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && cmp -s "$FAKE/$IDX" "$tmp/idx-before" && grep -q "409" "$tmp/err"'
echo ok > "$tmp/ink.mode"; : > "$tmp/ink.args"; bump done doing "closing"
check "bump done stays local" '[ $? -eq 0 ] && grep -qx "step: done" "$SPEC" && ! grep -q "spec move" "$tmp/ink.args"'
cp "$SPEC" "$tmp/spec-before"; set_level high "architect: through the hub"
check "the hub writes a level: ink spec level with the note" \
  '[ $? -eq 0 ] && cmp -s "$SPEC" "$tmp/spec-before" && grep -q "spec level ZZ-1 high --note architect: through the hub --project zz --origin flow" "$tmp/ink.args" && [ "$LEVEL" = high ]'
echo 3 > "$tmp/ink.mode"; set_level high "architect: hub down" 2>/dev/null
check "a level with the hub down is written locally" '[ $? -eq 0 ] && grep -q " — level high — architect: hub down\$" "$SPEC"'
echo late > "$tmp/ink.mode"; set_level high "architect: level written late" 2>/dev/null
check "a level the hub wrote and then timed out on leaves no second log line" \
  '[ $? -eq 0 ] && [ "$(grep -c " — level high — architect: level written late\$" "$SPEC")" = 1 ] && grep -q "^- 2000-01-01 00:00 — level high — architect: level written late" "$SPEC" && [ "$LEVEL" = high ]'
echo 1 > "$tmp/ink.mode"; cp "$SPEC" "$tmp/spec-before"; set_level medium "owner: refused" 2>/dev/null
check "a level the hub refuses is not written" '[ $? -ne 0 ] && cmp -s "$SPEC" "$tmp/spec-before"'
echo ok > "$tmp/ink.mode"; : > "$tmp/ink.args"; register_spec
check "register_spec asks the hub to read the spec file" '[ $? -eq 0 ] && grep -q "spec new $SPEC --project zz --origin flow" "$tmp/ink.args"'
echo none > "$tmp/ink.mode"

unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE; had=$REPO; REPO="$tmp/repo"; mkdir -p "$REPO"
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

rm -rf "$tmp"; [ "$fails" = 0 ] && echo "flow.sh: all checks passed" || { echo "flow.sh: $fails failed"; exit 1; }
