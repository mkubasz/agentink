# AgentInk — one entry point for the Go hub and the Python worker (ADR 0009).
# `just` lists the recipes; `just gate` is what runs before every commit.

set shell := ["bash", "-euo", "pipefail", "-c"]

go := env("GO", "go")
uv := env("UV", "uv")
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-X main.Version=" + version

# List the recipes.
default:
    @just --list

# Build bin/inkd and bin/ink.
build:
    {{go}} build -ldflags "{{ldflags}}" -o bin/inkd ./cmd/inkd
    {{go}} build -ldflags "{{ldflags}}" -o bin/ink ./cmd/ink

# Build and symlink bin/ink and bin/inkd into ~/.local/bin so `ink` is always on PATH.
install: build
    mkdir -p "$HOME/.local/bin"
    ln -sf "$PWD/bin/ink" "$HOME/.local/bin/ink"
    ln -sf "$PWD/bin/inkd" "$HOME/.local/bin/inkd"
    @echo "installed $HOME/.local/bin/ink and $HOME/.local/bin/inkd"

# Go tests and the Python test suites (worker + scout-lab).
test:
    {{go}} test ./... -count=1
    {{uv}} run --project worker pytest -q worker/tests
    {{uv}} run --project scout-lab pytest -q scout-lab/tests

# Go race detector across all packages.
race:
    {{go}} test -race -count=1 ./...

# Go static vet and vulnerability check (govulncheck when installed).
audit:
    {{go}} vet ./...
    @if command -v govulncheck >/dev/null 2>&1; then govulncheck ./...; else echo "govulncheck not installed (go install golang.org/x/vuln/cmd/govulncheck@latest)"; fi

# golangci-lint, ruff and mypy.
lint:
    golangci-lint run ./...
    golangci-lint run --build-tags e2e ./e2e/...
    {{uv}} run --project worker ruff check worker
    {{uv}} run --project worker mypy worker/inkworker
    {{uv}} run --project scout-lab ruff check scout-lab
    {{uv}} run --project scout-lab mypy scout-lab/scout_lab scout-lab/tests

# Allowed to name the upstream: this justfile, CLAUDE.md, ACKNOWLEDGMENTS.md, docs/.
# No upstream name outside the allowed files (ADR 0003, rule 4).
provenance:
    #!/usr/bin/env bash
    set -euo pipefail
    if grep -rIn -E 'michal-franc|issue-viewer|issue-cli|ai-workflow-engine|dark-factory' \
        --exclude-dir=.git --exclude-dir=.venv --exclude-dir=.mypy_cache --exclude-dir=docs \
        --exclude=justfile --exclude=CLAUDE.md --exclude=ACKNOWLEDGMENTS.md .; then
      echo "provenance: upstream name found outside the allowed files"
      exit 1
    fi
    echo "provenance: clean"

# Before every commit: test, lint, provenance.
gate: test lint provenance

# The whole loop with the real slices so far and stand-ins for the rest (spec 1.7).
e2e: build
    {{go}} test ./e2e/ -count=1 -tags e2e -v -run TestE2E 2>&1 | tail -20

# Sync the worker's Python environment.
worker:
    {{uv}} sync --project worker

# ADR 0008: the schemas are the source of truth; both sides prove their examples.
contracts:
    {{go}} test ./contracts/... -count=1
    {{uv}} run --project worker pytest -q worker/tests/test_contracts.py

# Render a YAML decision pack to an e-ink PDF booklet (device: a4 | boox-tab-x-c | supernote-manta).
decision-pack yaml out="" device="a4":
    #!/usr/bin/env bash
    set -euo pipefail
    yaml="{{yaml}}"
    yaml="${yaml#./}"
    out="{{out}}"
    if [ -z "$out" ]; then out="${yaml%.yaml}.pdf"; out="${out%.yml}.pdf"; fi
    case "{{device}}" in
      a4) w=210; h=297 ;;
      boox-tab-x-c) w=203.2; h=270.93 ;;
      supernote-manta) w=162.56; h=216.75 ;;
      *) echo "unknown device: {{device}} (use a4, boox-tab-x-c, supernote-manta)" >&2; exit 1 ;;
    esac
    typst compile \
      --root . \
      --font-path internal/pages/domain/fonts \
      --ignore-system-fonts \
      --input "pack_path=/$yaml" \
      --input "page_w=$w" \
      --input "page_h=$h" \
      internal/pages/domain/templates/decision-pack.typ "$out"
    echo "rendered $out ({{device}}, ${w}x${h} mm)"

# Remove build output.
clean:
    rm -rf bin cover.out

# Free macOS Rex Server rehearsal (spends zero model quota; writes .data/qa/INK-4/g10-live-rex.txt).
smoke-rex-rehearsal: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-4
    TMP=$(mktemp -d /private/tmp/ink-rex-rehearsal.XXXXXX)
    REX_BIN=$(command -v rex || echo "$HOME/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex")
    FIRST_SESS=""
    FIRST_BLOCK=""
    EXIT_SESS=""
    EXIT_BLOCK=""
    close_rex_block() {
      local sess="$1" blk="$2"
      if [ -n "${sess}" ] && [ -n "${blk}" ] && [ -x "${REX_BIN}" ]; then
        printf '{"session_id":"%s","block_id":"%s"}' "${sess}" "${blk}" \
          | "${REX_BIN}" --autostart=false api call --session "${sess}" block.close - >/dev/null 2>&1 || true
      fi
    }
    cleanup() {
      close_rex_block "${FIRST_SESS}" "${FIRST_BLOCK}"
      close_rex_block "${EXIT_SESS}" "${EXIT_BLOCK}"
      if [ -n "${INKD_PID:-}" ]; then
        kill "$INKD_PID" 2>/dev/null || true
        wait "$INKD_PID" 2>/dev/null || true
      fi
      rm -rf "$TMP"
    }
    trap cleanup EXIT
    cat >"$TMP/profiles.json" <<'EOF'
    {
      "profiles": [
        {
          "id": "probe",
          "label": "Harmless Rex Probe",
          "binary": "/bin/sh",
          "args": [],
          "prompt_flag": "-c"
        }
      ]
    }
    EOF
    ./bin/inkd --data "$TMP/data" --socket "$TMP/inkd.sock" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --enable-agent-launch --profiles-file "$TMP/profiles.json" >"$TMP/inkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do
      [ -S "$TMP/inkd.sock" ] && break
      sleep 0.1
    done
    ./bin/ink --socket "$TMP/inkd.sock" project add "$PWD" --slug agentink --orchestrator rex --type go --json >"$TMP/proj.json"
    LAUNCH=$(./bin/ink --socket "$TMP/inkd.sock" mission launch --project agentink --profile probe --idempotency-key "rehearsal-$(date +%s)" "echo agentink-rex-rehearsal-ok && sleep 5" --json)
    MID=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    FIRST_SESS=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_session",""))')
    FIRST_BLOCK=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_block",""))')
    FOCUS=$(./bin/ink --socket "$TMP/inkd.sock" mission focus "$MID" --json)
    STOP=$(./bin/ink --socket "$TMP/inkd.sock" mission stop "$MID" --json)
    FIRST_SESS=""
    FIRST_BLOCK=""
    LAUNCH_EXIT=$(./bin/ink --socket "$TMP/inkd.sock" mission launch --project agentink --profile probe --idempotency-key "rehearsal-exit0-$(date +%s)" "echo agentink-rex-exit0-ok" --json)
    MID_EXIT=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    EXIT_SESS=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_session",""))')
    EXIT_BLOCK=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_block",""))')
    if [ -z "${EXIT_SESS}" ] || [ -z "${EXIT_BLOCK}" ]; then
      echo "smoke-rex-rehearsal: missing handle.rex_session/rex_block in launch_exit: $LAUNCH_EXIT" >&2
      exit 1
    fi
    EXIT_ROW=""
    for _ in $(seq 1 24); do
      LS_JSON=$(./bin/ink --socket "$TMP/inkd.sock" mission ls --project agentink --json)
      EXIT_ROW=$(printf '%s' "$LS_JSON" | python3 -c 'import json,sys; mid=sys.argv[1]; data=json.load(sys.stdin); items=data if isinstance(data, list) else data.get("missions", []); rows=[m for m in items if m.get("mission_id")==mid]; print(json.dumps(rows[0]) if rows else "")' "$MID_EXIT")
      EXIT_STATUS=$(printf '%s' "$EXIT_ROW" | python3 -c 'import json,sys; s=sys.stdin.read().strip(); print(json.loads(s).get("status","") if s else "")')
      if [ "$EXIT_STATUS" = "finished" ] || [ "$EXIT_STATUS" = "failed" ] || [ "$EXIT_STATUS" = "stopped" ]; then
        break
      fi
      sleep 0.5
    done
    if [ ! -x "${REX_BIN}" ]; then
      echo "smoke-rex-rehearsal: rex binary not executable at ${REX_BIN}" >&2
      exit 1
    fi
    EXIT_CLOSE=$(printf '{"session_id":"%s","block_id":"%s"}' "${EXIT_SESS}" "${EXIT_BLOCK}" | "${REX_BIN}" --autostart=false api call --session "${EXIT_SESS}" block.close -)
    EXIT_SESS=""
    EXIT_BLOCK=""
    {
      echo "=== smoke-rex-rehearsal ($(date -u +%Y-%m-%dT%H:%M:%SZ)) ==="
      echo "launch:      $LAUNCH"
      echo "focus:       $FOCUS"
      echo "stop:        $STOP"
      echo "launch_exit: $LAUNCH_EXIT"
      echo "exit_row:    $EXIT_ROW"
      echo "exit_close:  $EXIT_CLOSE"
    } | tee -a .data/qa/INK-4/g10-live-rex.txt
    printf '%s' "$EXIT_ROW" | python3 -c '
    import json, sys
    raw = sys.stdin.read().strip()
    if not raw:
        sys.exit("smoke-rex-rehearsal: natural-exit mission not found in mission ls")
    m = json.loads(raw)
    st, ec, rs = m.get("status"), m.get("exit_code"), m.get("reason")
    if st != "finished" or ec != 0:
        sys.exit(f"smoke-rex-rehearsal: expected finished exit_code=0, got status={st!r} exit_code={ec!r} reason={rs!r}")
    '

# Owner-approved live macOS Rex + agy smoke (spends model quota; run smoke-rex-rehearsal first).
smoke-rex-agy: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-4
    TMP=$(mktemp -d /private/tmp/ink-rex-agy.XXXXXX)
    trap 'if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi; rm -rf "$TMP"' EXIT
    ./bin/inkd --data "$TMP/data" --socket "$TMP/inkd.sock" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --enable-agent-launch >"$TMP/inkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do
      [ -S "$TMP/inkd.sock" ] && break
      sleep 0.1
    done
    ./bin/ink --socket "$TMP/inkd.sock" project add "$PWD" --slug agentink --orchestrator rex --type go --json >"$TMP/proj.json"
    LAUNCH=$(./bin/ink --socket "$TMP/inkd.sock" mission launch --project agentink --profile agy --idempotency-key "agy-smoke-$(date +%s)" "Reply with AGENTINK_REX_AGY_OK and nothing else." --json)
    MID=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    FOCUS=$(./bin/ink --socket "$TMP/inkd.sock" mission focus "$MID" --json)
    sleep 5
    STATUS=$(./bin/ink --socket "$TMP/inkd.sock" mission ls --project agentink --json)
    STOP=$(./bin/ink --socket "$TMP/inkd.sock" mission stop "$MID" --json 2>&1 || true)
    {
      echo "=== smoke-rex-agy ($(date -u +%Y-%m-%dT%H:%M:%SZ)) ==="
      echo "launch: $LAUNCH"
      echo "focus:  $FOCUS"
      echo "status: $STATUS"
      echo "stop:   $STOP"
    } | tee -a .data/qa/INK-4/g10-live-rex.txt
