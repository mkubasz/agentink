# AgentInk — one entry point for the Go hub and the Python worker (ADR 0009).
# `just` lists the recipes; `just gate` is what runs before every commit.

set shell := ["bash", "-euo", "pipefail", "-c"]

go := env("GO", "go")
uv := env("UV", "uv")
# The Scout lab, the reference template of the sandbox catalog (INK-50, ADR 0036).
scout_lab := "sandboxes/templates/analytics/scout-lab"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-X main.Version=" + version
improve_hub := "http://" + env("AGENTINK_HTTP", "127.0.0.1:11975")

# List the recipes.
default:
    @just --list

# Build .bin/daemon/agentinkd, .bin/cli/agentink-cli, and .bin/web/agentink-web.
build:
    {{go}} build -ldflags "{{ldflags}}" -o .bin/daemon/agentinkd ./cmd/agentinkd
    {{go}} build -ldflags "{{ldflags}}" -o .bin/cli/agentink-cli ./cmd/agentink-cli
    {{go}} build -ldflags "{{ldflags}}" -o .bin/web/agentink-web ./cmd/agentink-web

# Build .bin/cli/agentink-cli-linux-arm64 and .bin/cli/agentink-cli-linux-amd64, for a VPS (no cgo, one file).
build-linux:
    for a in arm64 amd64; do GOOS=linux GOARCH=$a CGO_ENABLED=0 {{go}} build -ldflags "{{ldflags}}" -o .bin/cli/agentink-cli-linux-$a ./cmd/agentink-cli; done

# Build the Linux release of the Wails application (ADR 0056): curl archive, DEB, AppImage and install.sh, with Go only.
packages:
    bash installer/linux/build.sh

# On request only (ADR 0055), never from an aggregate or an automatic rebuild: the GPUI Kit window as .bin/desktop/agentink-gpui beside the hub .bin/desktop/agentinkd.
gpui-build:
    {{go}} build -ldflags "{{ldflags}}" -o .bin/desktop/agentinkd ./cmd/agentinkd
    cargo build --locked --manifest-path desktop/gpui/Cargo.toml --target-dir desktop/gpui/target
    install -m755 desktop/gpui/target/debug/agentink-gpui .bin/desktop/agentink-gpui

# On request only (ADR 0055): the GPUI window on a disposable profile, never the live one.
gpui-preview: gpui-build
    ./.bin/desktop/agentink-gpui --preview

gpui-test: gpui-build
    cargo test --locked --manifest-path desktop/gpui/Cargo.toml --target-dir desktop/gpui/target -- --include-ignored

# Build the default desktop application (Wails, ADR 0055): .bin/desktop/agentink beside its private hub .bin/desktop/agentinkd.
wails-build:
    {{go}} build -ldflags "{{ldflags}}" -o .bin/desktop/agentinkd ./cmd/agentinkd
    {{go}} -C desktop/wails build -tags production -o ../../.bin/desktop/agentink ./cmd/agentink

# Open the default desktop application on a disposable profile, never the live one.
wails-preview: wails-build
    ./.bin/desktop/agentink --preview

# Development build of the default desktop application with its MCP automation server (ADR 0047) as .bin/desktop/agentink-mcp; start it with --mcp. Never packaged.
wails-mcp-build:
    {{go}} build -ldflags "{{ldflags}}" -o .bin/desktop/agentinkd ./cmd/agentinkd
    {{go}} -C desktop/wails build -tags "production mcp" -o ../../.bin/desktop/agentink-mcp ./cmd/agentink

# Start the MCP build on a disposable profile; --mcp binds loopback and prints the endpoint and a one-run token to this terminal.
wails-mcp: wails-mcp-build
    ./.bin/desktop/agentink-mcp --preview --mcp

# Wails preview with the experimental native FluidUI inbox window beside the web window (--fluidui, or WAILS_EXP_FLUIDUI=1).
wails-fluidui: wails-build
    ./.bin/desktop/agentink --preview --fluidui

# Race-tested Go tests of the Wails module (it has its own go.mod).
wails-test:
    {{go}} -C desktop/wails test -race -count=1 ./...

# On request only (ADR 0055), never from an aggregate or an automatic rebuild: the Tauri shell as .bin/desktop/agentink-tauri, with the Go binaries it starts beside it.
tauri-build:
    AGENTINK_BUILD_VERSION="{{version}}" cargo build --locked --manifest-path desktop/tauri/Cargo.toml
    mkdir -p .bin/desktop
    install -m755 desktop/tauri/target/debug/agentink-tauri .bin/desktop/agentink-tauri
    for f in agentinkd agentink-cli; do install -m755 "desktop/tauri/target/debug/$f" ".bin/desktop/$f"; done

# On request only (ADR 0055): an isolated, disposable Tauri preview, never the live profile.
tauri-preview: tauri-build
    AGENTINK_BUILD_VERSION="{{version}}" cargo run --locked --manifest-path desktop/tauri/Cargo.toml -- --preview

# Build the desktop application: Wails only (ADR 0055). GPUI and Tauri are built by naming them.
desktop-build: wails-build

# Build and start the desktop application on the running agentinkd, the same hub as the web panel (ADR 0078); `--private` uses its own hub.
desktop-run *args: wails-build
    ./.bin/desktop/agentink {{args}}

# Open the desktop application (Wails only, ADR 0055) on a disposable profile.
desktop-preview: wails-preview

# ---- Release layout (ADR 0056), defined once in installer/common/layout.sh ----
# .artifacts/bin/<platform> holds plain binaries, .artifacts/release/<platform> what is distributed;
# <platform> is linux/ubuntu, linux/archlinux, mac or windows. Folders are always present, only files come and go.
art_dir := shell('. installer/common/layout.sh && printf %s "$ART_DIR"')
art_bin := art_dir + "/bin"
art_release := art_dir + "/release"

# Create every folder of the release layout (idempotent).
artifacts-dirs:
    bash -c '. installer/common/layout.sh && art_dirs'

# Delete the files under .artifacts and keep its folders.
artifacts-clean:
    bash -c '. installer/common/layout.sh && art_clean'

# Rebuild every Linux artifact (Ubuntu packages, installer script, binaries) and the Arch package when makepkg exists.
release-linux: packages
    @if command -v makepkg >/dev/null; then just package-arch; else echo "makepkg not found: skipping Arch package"; fi

# Arch Linux package from the tarball built by `just packages`.
package-arch:
    bash installer/linux/archlinux/build.sh

# Native macOS release, by name only (ADR 0056): run on a Mac; it builds the Tauri shell because the Wails shell is Linux-only (duckdb needs CGO).
[macos]
release-mac:
    just artifacts-dirs
    {{go}} build -ldflags "{{ldflags}}" -o {{art_bin}}/mac/agentinkd ./cmd/agentinkd
    {{go}} build -ldflags "{{ldflags}}" -o {{art_bin}}/mac/agentink-cli ./cmd/agentink-cli
    AGENTINK_BUILD_VERSION="{{version}}" cargo build --locked --release --features custom-protocol --manifest-path desktop/tauri/Cargo.toml
    install -m755 desktop/tauri/target/release/agentink-tauri {{art_bin}}/mac/
    install -m755 installer/common/install-release.sh {{art_release}}/mac/

# Native Windows release, by name only (ADR 0056): run from Git Bash on Windows; it builds the Tauri shell because the Wails shell is Linux-only (needs MinGW-w64 for duckdb CGO).
[windows]
release-windows:
    just artifacts-dirs
    {{go}} build -ldflags "{{ldflags}}" -o {{art_bin}}/windows/agentinkd.exe ./cmd/agentinkd
    {{go}} build -ldflags "{{ldflags}}" -o {{art_bin}}/windows/agentink-cli.exe ./cmd/agentink-cli
    AGENTINK_BUILD_VERSION="{{version}}" cargo build --locked --release --features custom-protocol --manifest-path desktop/tauri/Cargo.toml
    install -m755 desktop/tauri/target/release/agentink-tauri.exe {{art_bin}}/windows/
    install -m755 installer/common/install-release.sh {{art_release}}/windows/

# Install the release binaries for this machine's platform into ~/.local/bin.
[linux]
install-release:
    bash installer/common/install-release.sh {{art_bin}}/linux/ubuntu
[macos]
install-release:
    bash installer/common/install-release.sh {{art_bin}}/mac
[windows]
install-release:
    bash installer/common/install-release.sh {{art_bin}}/windows

# Upgrade the OpenShell CLI to the latest stable release (checksum-verified, never a prerelease).
openshell-upgrade:
    bash installer/common/openshell-upgrade.sh

# Show the installed and the latest stable OpenShell version without changing anything.
openshell-check:
    bash installer/common/openshell-upgrade.sh --check

# Build .bin/debug/{agentink-cli,agentinkd} for Delve without replacing the normal binaries.
build-debug:
    {{go}} build -gcflags "all=-N -l" -ldflags "{{ldflags}}" -o .bin/debug/agentinkd ./cmd/agentinkd
    {{go}} build -gcflags "all=-N -l" -ldflags "{{ldflags}}" -o .bin/debug/agentink-cli ./cmd/agentink-cli

# Build and symlink agentink-cli, agentinkd, and agentink-web into ~/.local/bin so they are always on PATH.
install: build
    mkdir -p "$HOME/.local/bin"
    ln -sf "$PWD/.bin/cli/agentink-cli" "$HOME/.local/bin/agentink-cli"
    ln -sf "$PWD/.bin/daemon/agentinkd" "$HOME/.local/bin/agentinkd"
    ln -sf "$PWD/.bin/web/agentink-web" "$HOME/.local/bin/agentink-web"
    @echo "installed $HOME/.local/bin/agentink-cli, $HOME/.local/bin/agentinkd, and $HOME/.local/bin/agentink-web"

# Start the local browser panel (http://127.0.0.1:8090) proxying the running agentinkd API (http://127.0.0.1:11975).
web-run listen="127.0.0.1:8090" hub=improve_hub: build
    ./.bin/web/agentink-web --listen "{{listen}}" --hub "{{hub}}"

# Publish the tablet gateway through the tunnel defined in <data>/instance/tunnels/<id>.json: `just tablet-run <id>`.
# The hub must run with --remote-listen 127.0.0.1:11976 (docs/architecture/remote-access.md). It does not build,
# because that would overwrite the binaries a running hub was started from.
tablet-run id *args:
    @test -x .bin/web/agentink-web || { echo "tablet-run: .bin/web/agentink-web is missing; run: just build" >&2; exit 1; }
    ./.bin/web/agentink-web --tunnel "{{id}}" {{args}}

# Go tests, Python test suites (worker + the Scout lab template), and native Node ESM web tests.
test:
    {{go}} test ./... -count=1
    {{uv}} run --project worker pytest -q worker/tests
    {{uv}} run --project {{scout_lab}} pytest -q {{scout_lab}}/tests
    just web-test

# Native Node ESM unit tests for desktop/ui/assets/core (zero node_modules).
web-test:
    @command -v node >/dev/null 2>&1 || { echo "web-test: node: not found" >&2; exit 127; }
    @node --test desktop/ui/tests/*.test.mjs

# Syntax check all embedded browser JS modules (and run biome check when installed).
web-check:
    #!/usr/bin/env bash
    set -euo pipefail
    if command -v node >/dev/null 2>&1; then
      while IFS= read -r -d '' f; do
        node --check "$f"
      done < <(find desktop/ui/assets -name '*.js' -not -path 'desktop/ui/assets/vendor/*' -print0)
      echo "web-check: node --check passed"
    else
      echo "node not installed; skipping node --check"
    fi
    if command -v biome >/dev/null 2>&1; then
      biome check desktop/ui/assets --files-ignore-unknown=true
    fi

# Go race detector across all packages.
race:
    {{go}} test -race -count=1 ./...

# Go static vet and vulnerability check (govulncheck when installed).
audit:
    {{go}} vet ./...
    @if command -v govulncheck >/dev/null 2>&1; then govulncheck ./...; else echo "govulncheck not installed (go install golang.org/x/vuln/cmd/govulncheck@latest)"; fi

# Install pinned developer binaries under .bin/go-tools, without changing go.mod or PATH.
go-tools:
    GOBIN="$PWD/.bin/go-tools" {{go}} install github.com/go-delve/delve/cmd/dlv@v1.28.0
    GOBIN="$PWD/.bin/go-tools" {{go}} install golang.org/x/tools/gopls@v0.25.0
    GOBIN="$PWD/.bin/go-tools" {{go}} install golang.org/x/perf/cmd/benchstat@v0.0.0-20261209194708-331cfee220ce
    GOBIN="$PWD/.bin/go-tools" {{go}} install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

# Apply the Go formatters in .golangci.yml to selected files or packages.
[positional-arguments]
go-fmt *paths:
    PATH="$PWD/.bin/go-tools:$PATH" golangci-lint fmt "$@"

# Check formatting without editing Go files (all packages when no paths are passed).
[positional-arguments]
go-fmt-check *paths:
    PATH="$PWD/.bin/go-tools:$PATH" golangci-lint fmt --diff "$@"

# Run the existing Go lint policy, including the tagged e2e packages.
go-lint:
    PATH="$PWD/.bin/go-tools:$PATH" golangci-lint run ./...
    PATH="$PWD/.bin/go-tools:$PATH" golangci-lint run --build-tags e2e ./e2e/...

# Run only gosec and save a local SARIF report; default to all Go packages.
[positional-arguments]
go-sast *packages:
    @umask 077; mkdir -p .data/go-quality; \
      if [ "$#" -eq 0 ]; then set -- ./...; fi; \
      ./.bin/go-tools/golangci-lint run --enable-only gosec \
        --output.sarif.path .data/go-quality/gosec.sarif -- "$@"

# Run the Go quality checks without Python, JavaScript, or SonarQube.
go-quality: go-fmt-check go-lint
    {{go}} test -count=1 ./...

# Ask the Go language server to diagnose specific source files.
[positional-arguments]
go-diagnostics file *files:
    ./.bin/go-tools/gopls check "$@"

# Launch a build-debug binary in local Delve; pass program flags after --.
[positional-arguments]
go-debug binary *args:
    @case "$1" in agentink-cli|agentinkd) binary="$1";; *) printf 'Choose agentink-cli or agentinkd.\n' >&2; exit 2;; esac; shift; \
      if [ ! -x "./.bin/debug/$binary" ]; then printf 'Run just build-debug first.\n' >&2; exit 1; fi; \
      exec ./.bin/go-tools/dlv exec "./.bin/debug/$binary" "$@"

# Debug package tests interactively with Delve; pass test flags after --.
[positional-arguments]
go-debug-test package="./internal/agents/domain/activity" *args:
    ./.bin/go-tools/dlv test "$@"

# Repeat a benchmark without running unit tests. Override package, regex, count, and duration as needed.
[positional-arguments]
go-bench package="./internal/agents/domain/activity" pattern="State" count="6" duration="1s":
    @{{go}} test -run '^$' -bench "$2" -benchmem -count "$3" -benchtime "$4" "$1"

# Compare raw go-bench captures from the same machine and toolchain.
[positional-arguments]
go-benchstat before after:
    ./.bin/go-tools/benchstat "$@"

# Capture CPU and heap samples for one package in .data/go-quality.
[positional-arguments]
go-profile package="./internal/agents/domain/activity" pattern="FoldActivityState" duration="3s":
    umask 077; mkdir -p .data/go-quality; {{go}} test -run '^$' -bench "$2" -benchtime "$3" -outputdir "$PWD/.data/go-quality" -o "$PWD/.data/go-quality/profile.test" -cpuprofile cpu.prof -memprofile heap.prof "$1"

# Read CPU or heap profile without opening a listener.
[positional-arguments]
go-profile-top kind="cpu":
    @case "$1" in cpu|heap) {{go}} tool pprof -top .data/go-quality/profile.test ".data/go-quality/$1.prof";; *) printf 'Use cpu or heap.\n' >&2; exit 2;; esac

# Generate a Go coverage report for local analysis (including optional SonarQube).
go-coverage:
    mkdir -p .data/go-quality
    {{go}} test -coverprofile=.data/go-quality/cover.out ./...

# Start the optional SonarQube Community server on loopback only.
sonar-up:
    docker compose -f deploy/infrastructure/compose.sonar.yml up -d sonarqube

# Analyze Go sources with the official CLI; create a project token in the local UI first.
sonar-scan:
    @: "${SONAR_TOKEN:?Export a project token for the local SonarQube server}"
    docker compose -f deploy/infrastructure/compose.sonar.yml run --rm --no-deps scanner

# Stop the optional server without deleting its local data.
sonar-down:
    docker compose -f deploy/infrastructure/compose.sonar.yml down

# golangci-lint, ruff and mypy.
lint: go-lint
    {{uv}} run --project worker ruff check worker
    {{uv}} run --project worker mypy worker/inkworker
    {{uv}} run --project {{scout_lab}} ruff check {{scout_lab}}
    {{uv}} run --project {{scout_lab}} mypy {{scout_lab}}/scout_lab {{scout_lab}}/tests
    just web-check

# Allowed to name the upstream: this justfile, CLAUDE.md, ACKNOWLEDGMENTS.md, docs/.
# No upstream name outside the allowed files (ADR 0003, rule 4).
# `kompendium` is the generator's work dir (.bin/kompendium): a translated copy of docs/, which is exempt too.
# Rebuild the merged Excalidraw canvas docs/summary/Agentink-Diagrams.excalidraw from every drawing in docs/architecture/diagrams/.
diagrams-merge:
    python3 scripts/diagrams-merge.py

provenance:
    #!/usr/bin/env bash
    set -euo pipefail
    if grep -rIn -E 'michal-franc|issue-viewer|issue-cli|ai-workflow-engine|dark-factory' \
        --exclude-dir=.git --exclude-dir=.venv --exclude-dir=.mypy_cache --exclude-dir=.data --exclude-dir=docs --exclude-dir=kompendium \
        --exclude=justfile --exclude=CLAUDE.md --exclude=ACKNOWLEDGMENTS.md .; then
      echo "provenance: upstream name found outside the allowed files"
      exit 1
    fi
    echo "provenance: clean"

# Before every commit: test, lint, provenance.
# Regenerate AgentInkTokens.kt/.swift from desktop/ui/assets/styles/00-tokens.css (INK-64): the canonical copies in
# contracts/tokens and, when the mobile tree is present, the copies the native clients compile.
tokens:
    #!/usr/bin/env bash
    set -euo pipefail
    kt=(-kotlin contracts/tokens/AgentInkTokens.kt)
    sw=(-swift contracts/tokens/AgentInkTokens.swift)
    if [ -d mobile ]; then
      kt+=(-kotlin mobile/android/ui/components/src/main/kotlin/dev/agentink/mobile/ui/components/AgentInkTokens.kt)
      sw+=(-swift mobile/ios/Packages/AgentInk/Sources/UIComponents/AgentInkTokens.swift)
    fi
    {{go}} run ./cmd/tokensgen "${kt[@]}" "${sw[@]}"

# Cross-compile the Wails-free shell library (and the Windows Wails app) for the OSes this host cannot run
# (INK-64, ADR 0062). macOS needs cgo for Wails, so only the library is checked for darwin.
shell-crosscheck:
    #!/usr/bin/env bash
    set -euo pipefail
    for os in darwin windows; do
      for arch in amd64 arm64; do
        GOOS=$os GOARCH=$arch {{go}} build ./desktop/shell/...
        GOOS=$os GOARCH=$arch {{go}} vet ./desktop/shell/...
      done
    done
    (cd desktop/wails && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 {{go}} vet ./cmd/agentink/)
    if {{go}} list -deps ./desktop/shell/... | grep -E 'wailsapp|gtk|webkit'; then
      echo "desktop/shell must not import Wails, GTK or WebKit" >&2
      exit 1
    fi
    echo "shell-crosscheck: ok (darwin, windows)"

# The spec flow's shell functions over a stand-in vault and a stand-in agentink-cli, in both shells at once.
flow-test:
    #!/usr/bin/env bash
    set -uo pipefail
    TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
    T=.agents/skills/spec-flow/scripts/flow.test.sh; RC=0
    bash "$T" >"$TMP/bash" 2>&1 & B=$!
    zsh "$T" >"$TMP/zsh" 2>&1 & Z=$!
    wait "$B" || { RC=1; echo "flow-test: red in bash" >&2; grep -v '^ok ' "$TMP/bash" >&2; }
    wait "$Z" || { RC=1; echo "flow-test: red in zsh" >&2; grep -v '^ok ' "$TMP/zsh" >&2; }
    [ "$RC" != 0 ] || echo "flow-test: $(grep -c '^ok ' "$TMP/bash") checks in bash, $(grep -c '^ok ' "$TMP/zsh") in zsh"
    exit "$RC"

# Before every commit: test, lint, provenance, shell-crosscheck, the spec flow's shell functions.
gate: test lint provenance shell-crosscheck flow-test

# Generate internal/platform/hostpb from contracts/host.proto (ADR 0022). The plugins
# are pinned by `tool` in go.mod; protoc is not, so any other version is refused.
proto:
    #!/usr/bin/env bash
    set -euo pipefail
    have=$(protoc --version 2>/dev/null || echo "no protoc")
    [ "$have" = "libprotoc 37.0" ] || { echo "proto: want libprotoc 37.0, have: $have" >&2; exit 1; }
    out=internal/platform/hostpb
    protoc -I contracts \
      --plugin=protoc-gen-go="$({{go}} tool -n protoc-gen-go)" \
      --plugin=protoc-gen-go-grpc="$({{go}} tool -n protoc-gen-go-grpc)" \
      --go_out="$out" --go_opt=paths=source_relative \
      --go-grpc_out="$out" --go-grpc_opt=paths=source_relative \
      contracts/host.proto
    shasum -a 256 contracts/host.proto "$out/host.pb.go" "$out/host_grpc.pb.go" >"$out/host.sha256"

# Run one test by its full name; fails when there is no such test (go test alone would pass).
test-one package name:
    #!/usr/bin/env bash
    set -euo pipefail
    tests=$({{go}} test {{package}} -list '^{{name}}$') || { echo "$tests" >&2; exit 1; }
    grep -qx '{{name}}' <<<"$tests" || { echo "test-one: no test {{name}} in {{package}}" >&2; exit 1; }
    {{go}} test {{package}} -run '^{{name}}$' -count=1 -v

# The whole loop with the real slices so far and stand-ins for the rest (spec 1.7).
e2e: build
    {{go}} test ./e2e/ -count=1 -tags e2e -v -run TestE2E 2>&1 | tee "${TMPDIR:-/tmp}/agentink-e2e.log" | grep -E '^ *--- |_test\.go:[0-9]+:|^(ok|FAIL|panic)'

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

# Remove build output and local quality reports; .bin/go-tools (the pinned tools) stays.
clean:
    rm -rf .bin/daemon .bin/cli .bin/desktop .bin/debug .data/go-quality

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
    ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$TMP/agentinkd.sock" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --enable-agent-launch --profiles-file "$TMP/profiles.json" >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do
      [ -S "$TMP/agentinkd.sock" ] && break
      sleep 0.1
    done
    ./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" project add "$PWD" --slug agentink --orchestrator rex --type go --json >"$TMP/proj.json"
    LAUNCH=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission launch --project agentink --profile probe --idempotency-key "rehearsal-$(date +%s)" "echo agentink-rex-rehearsal-ok && sleep 5" --json)
    MID=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    FIRST_SESS=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_session",""))')
    FIRST_BLOCK=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_block",""))')
    FOCUS=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission focus "$MID" --json)
    STOP=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission stop "$MID" --json)
    FIRST_SESS=""
    FIRST_BLOCK=""
    LAUNCH_EXIT=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission launch --project agentink --profile probe --idempotency-key "rehearsal-exit0-$(date +%s)" "echo agentink-rex-exit0-ok" --json)
    MID_EXIT=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    EXIT_SESS=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_session",""))')
    EXIT_BLOCK=$(printf '%s' "$LAUNCH_EXIT" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("handle",{}).get("rex_block",""))')
    if [ -z "${EXIT_SESS}" ] || [ -z "${EXIT_BLOCK}" ]; then
      echo "smoke-rex-rehearsal: missing handle.rex_session/rex_block in launch_exit: $LAUNCH_EXIT" >&2
      exit 1
    fi
    EXIT_ROW=""
    for _ in $(seq 1 24); do
      LS_JSON=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission ls --project agentink --json)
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

# INK-19 task 1: Rex, Claude Code, the tunnel, gRPC and the gate on an OrbStack machine.
# `rehearse` is free and stays on the Mac; the owner starts the rest, in this order:
# create, login, run, delete. Results: .data/qa/INK-19/linux-<date>.txt.
qa-host-probe step="rehearse" *args:
    e2e/hostprobe/probe.sh {{step}} {{args}}

# INK-19: one scenario of a hub and a registered machine on this computer, over real
# processes, a real port and a stand-in for Rex and GitHub. No model, no network.
qa-host-local name: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-19
    OUT=.data/qa/INK-19/host-local-{{name}}.txt
    {{go}} test ./e2e -tags e2e -count=1 -v -run '^TestE2E_HostLocal$/^{{name}}$' 2>&1 | grep -v '^=== ' | tee "$OUT"
    grep -q -- '--- PASS: TestE2E_HostLocal/{{name}} ' "$OUT" || { echo "qa-host-local: no passing scenario {{name}}" >&2; exit 1; }

# Owner-approved live macOS Rex + agy smoke (spends model quota; run smoke-rex-rehearsal first).
smoke-rex-agy: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-4
    TMP=$(mktemp -d /private/tmp/ink-rex-agy.XXXXXX)
    trap 'if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi; rm -rf "$TMP"' EXIT
    ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$TMP/agentinkd.sock" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --enable-agent-launch >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do
      [ -S "$TMP/agentinkd.sock" ] && break
      sleep 0.1
    done
    ./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" project add "$PWD" --slug agentink --orchestrator rex --type go --json >"$TMP/proj.json"
    LAUNCH=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission launch --project agentink --profile agy --idempotency-key "agy-smoke-$(date +%s)" "Reply with AGENTINK_REX_AGY_OK and nothing else." --json)
    MID=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    FOCUS=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission focus "$MID" --json)
    sleep 5
    STATUS=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission ls --project agentink --json)
    STOP=$(./.bin/cli/agentink-cli --socket "$TMP/agentinkd.sock" mission stop "$MID" --json 2>&1 || true)
    {
      echo "=== smoke-rex-agy ($(date -u +%Y-%m-%dT%H:%M:%SZ)) ==="
      echo "launch: $LAUNCH"
      echo "focus:  $FOCUS"
      echo "status: $STATUS"
      echo "stop:   $STOP"
    } | tee -a .data/qa/INK-4/g10-live-rex.txt

# Mission activity timeline (INK-8, G1-G3). `fake` is free: a fake agent replays the
# recorded Claude Code and agy hook payloads (internal/cli/testdata/hooks) through the real
# `agentink-cli hook` into a temporary agentinkd. `claude` and `agy` launch a live mission through Rex
# and spend model quota: run `just smoke-mission-activity fake` and smoke-rex-rehearsal first.
smoke-mission-activity agent="fake": build
    #!/usr/bin/env bash
    set -euo pipefail
    case "{{agent}}" in fake|claude|agy) ;; *) echo "smoke-mission-activity: agent is fake, claude or agy" >&2; exit 2;; esac
    mkdir -p .data/qa/INK-8
    TMP=$(mktemp -d /private/tmp/ink-activity.XXXXXX)
    trap 'if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi; rm -rf "$TMP"' EXIT
    SOCK="$TMP/agentinkd.sock"
    LIVE=""; [ "{{agent}}" = fake ] || LIVE="--rex-bin auto --enable-agent-launch"
    # shellcheck disable=SC2086 # LIVE is two flags or none
    ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$SOCK" --http-listen off --webdav-listen off --render off --obsidian-backup off $LIVE >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do [ -S "$SOCK" ] && break; sleep 0.1; done
    ink() { ./.bin/cli/agentink-cli --socket "$SOCK" "$@"; }
    agentink-cli project add "$PWD" --slug agentink --orchestrator rex --type go --json >/dev/null
    # check <agent> <mission id> <kinds…>: every kind is on the timeline, a tool has its
    # input and output, and no activity record entered the event log.
    check() {
      local agent=$1 mid=$2; shift 2
      agentink-cli mission show "$mid" --json >"$TMP/$agent.json"
      python3 - "$TMP/$agent.json" "$agent" "$@" <<'PY'
    import json, sys
    page = json.load(open(sys.argv[1])); agent = sys.argv[2]; want = sys.argv[3:]
    kinds = [r["kind"] for r in page["records"]]
    missing = [k for k in want if k not in kinds]
    if missing:
        sys.exit(f"smoke-mission-activity {agent}: missing {missing}, timeline {kinds}")
    ends = [r for r in page["records"] if r["kind"] == "tool_end"]
    if not any(r.get("tool") and r.get("input") and r.get("output") for r in ends):
        sys.exit(f"smoke-mission-activity {agent}: no tool_end with its tool, input and output")
    print(f"{agent}: {len(kinds)} records, state {page.get('state', '-')}: {' '.join(kinds)}")
    PY
      if grep -rqs '"tool_start"' "$TMP/data" --include=events.jsonl; then
        echo "smoke-mission-activity {{agent}}: an activity record is in events.jsonl" >&2; exit 1
      fi
    }
    ulid() { python3 -c 'import os,time;A="0123456789ABCDEFGHJKMNPQRSTVWXYZ";n=(int(time.time()*1000)<<80)|int.from_bytes(os.urandom(10),"big");print("".join(A[(n>>(5*i))&31] for i in range(25,-1,-1)))'; }
    if [ "{{agent}}" = fake ]; then
      for a in claude agy; do
        MID=$(ulid)
        for f in internal/cli/testdata/hooks/$a/*.json; do
          out=$(AGENTINK_MISSION_ID="$MID" AGENTINK_PROJECT=agentink AGENTINK_SOCKET="$SOCK" ./.bin/cli/agentink-cli hook "$a" <"$f")
          [ "$out" = "{}" ] || { echo "smoke-mission-activity: agentink-cli hook $a answered '$out' for $f" >&2; exit 1; }
        done
        if [ "$a" = claude ]; then K="session_start prompt tool_start tool_end turn_end session_end"; else K="session_start prompt tool_start tool_end turn_end"; fi
        # shellcheck disable=SC2086 # K is a list of kinds
        check "$a" "$MID" $K | tee -a .data/qa/INK-8/smoke-mission-activity.txt
      done
      exit 0
    fi
    LAUNCH=$(agentink-cli mission launch --project agentink --profile {{agent}} --idempotency-key "activity-smoke-$(date +%s)" "Run the shell command: echo AGENTINK_ACTIVITY_OK. Then reply with its output and nothing else." --json)
    MID=$(printf '%s' "$LAUNCH" | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    echo "smoke-mission-activity {{agent}}: mission $MID launched, waiting for turn_end (up to 180 s)"
    for _ in $(seq 1 90); do
      agentink-cli mission show "$MID" --json 2>/dev/null | grep -Eq '"kind": *"turn_end"' && break
      sleep 2
    done
    STATE=$(agentink-cli mission show "$MID" --json | python3 -c 'import json,sys; print(json.load(sys.stdin).get("state",""))')
    agentink-cli mission stop "$MID" --json >/dev/null 2>&1 || true
    K="session_start prompt tool_start tool_end turn_end"
    if [ "{{agent}}" = claude ]; then
      for _ in $(seq 1 15); do agentink-cli mission show "$MID" --json | grep -Eq '"kind": *"session_end"' && break; sleep 1; done
      K="$K session_end"
    fi
    {
      echo "=== smoke-mission-activity {{agent}} ($(date -u +%Y-%m-%dT%H:%M:%SZ)) mission $MID, state after the turn: $STATE ==="
      # shellcheck disable=SC2086 # K is a list of kinds
      check {{agent}} "$MID" $K
    } | tee -a .data/qa/INK-8/smoke-mission-activity.txt
    [ "{{agent}}" != claude ] || [ "$STATE" = awaiting_prompt ] || { echo "smoke-mission-activity claude: state after the turn is '$STATE', not awaiting_prompt" >&2; exit 1; }

# The spec flow through ink (INK-8 G16b): a temporary agentinkd with the Obsidian copier on
# (a recording stub), a throwaway repository registered with it, and flow.sh with a stub
# `obsidian` over a temporary vault. `bump` moves the card at once, the event carries
# origin flow, the copier writes nothing, and the real vault is never touched.
flow-ink-e2e: build
    #!/usr/bin/env bash
    set -euo pipefail
    TMP=$(mktemp -d /private/tmp/ink-flow.XXXXXX)
    trap 'if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi; rm -rf "$TMP"' EXIT
    SOCK="$TMP/agentinkd.sock"; REPO="$TMP/repo"; VAULT="$TMP/vault"; mkdir -p "$TMP/bin" "$REPO/docs/specs" "$VAULT/Tickets/ZZ-1-e2e"
    # The copier's obsidian: it only records.
    printf '#!/bin/sh\necho "$*" >> "%s/copier.log"\n' "$TMP" >"$TMP/agentinkd-obsidian"
    # flow.sh's obsidian: read, create and append over $VAULT.
    cat >"$TMP/bin/obsidian" <<OBS
    #!/bin/sh
    d="$VAULT"; cmd=''; p=''; c=''
    for a in "\$@"; do case \$a in vault=*|overwrite) ;; path=*) p=\${a#path=};; content=*) c=\${a#content=};; *) [ -n "\$cmd" ] || cmd=\$a;; esac; done
    case \$cmd in
      read) if [ -f "\$d/\$p" ]; then cat "\$d/\$p"; else echo "Error: File \"\$p\" not found."; fi;;
      create) mkdir -p "\$(dirname "\$d/\$p")"; printf '%s\n' "\$c" > "\$d/\$p"; echo "Created: \$p";;
      append) printf '%s\n' "\$c" >> "\$d/\$p";;
    esac
    OBS
    chmod +x "$TMP/agentinkd-obsidian" "$TMP/bin/obsidian"
    git -C "$REPO" init -q -b main
    cp docs/specs/README.md "$REPO/docs/specs/README.md"
    printf -- '---\nid: ZZ-1\ntitle: E2e\nstep: developer\nstatus: doing\nmode: session\nlevel: light\nbranch: main\nrepo: repo\nvault: Tickets/ZZ-1-e2e\ncreated: 2026-01-01\nupdated: 2026-01-01\ntags: [spec/ZZ-1, step/developer, branch/main, status/doing]\n---\n<!-- spec-card -->\n\n# ZZ-1 — E2e\n\n## Plan\n\n## Log\n- 2026-01-01 00:00 — spec opened\n' >"$REPO/docs/specs/ZZ-1-e2e.md"
    printf -- '---\nid: ZZ-1\nstep: developer\nstatus: doing\nupdated: 2026-01-01\ntags: []\n---\n\n## Log\n' >"$VAULT/Tickets/ZZ-1-e2e/_index.md"
    mkdir -p "$VAULT/Boards"; printf -- '---\nkanban-plugin: basic\n---\n\n## Backlog\n\n## Developer\n\n## QA\n\n## Done\n' >"$VAULT/Boards/Pipeline.md"
    AGENTINK_OBSIDIAN_BIN="$TMP/agentinkd-obsidian" ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$SOCK" --http-listen off --webdav-listen off --render off --obsidian-backup on >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do [ -S "$SOCK" ] && break; sleep 0.1; done
    ink() { ./.bin/cli/agentink-cli --socket "$SOCK" "$@"; }
    agentink-cli project add "$REPO" --slug zz --json >/dev/null
    sleep 1; touch "$TMP/copier.log"; BEFORE=$(wc -l <"$TMP/copier.log")
    FLOW="$PWD/.agents/skills/spec-flow/scripts/flow.sh"
    ROOT=$PWD
    (cd "$REPO" && PATH="$TMP/bin:$PATH" AGENTINK_BIN="$ROOT/.bin/cli/agentink-cli" AGENTINK_SOCKET="$SOCK" SPEC_VAULT_DIR="$VAULT" \
      bash -c '. "$1" >/dev/null 2>&1; resolve_spec ZZ-1 >/dev/null || exit 1; bump qa doing "developer done: e2e"' _ "$FLOW")
    agentink-cli spec ls --project zz --json | python3 -c '
    import json, sys
    specs = [s for s in json.load(sys.stdin) if s["id"] == "ZZ-1"]
    if not specs or specs[0]["step"] != "qa":
        sys.exit(f"flow-ink-e2e: agentink-cli spec ls does not show ZZ-1 in qa: {specs}")'
    [ "$(grep -c 'developer done: e2e' "$REPO/docs/specs/ZZ-1-e2e.md")" = 1 ] || { echo "flow-ink-e2e: the log line is not in the spec exactly once" >&2; cat "$REPO/docs/specs/ZZ-1-e2e.md" >&2; exit 1; }
    grep -rqs '"origin":"flow"' "$TMP/data" --include=events.jsonl || { echo "flow-ink-e2e: no event with origin flow" >&2; exit 1; }
    grep -q 'developer done: e2e' "$VAULT/Tickets/ZZ-1-e2e/_index.md" || { echo "flow-ink-e2e: flow.sh did not write the vault index" >&2; exit 1; }
    sleep 2; AFTER=$(wc -l <"$TMP/copier.log")
    [ "$AFTER" = "$BEFORE" ] || { echo "flow-ink-e2e: the copier wrote for an origin-flow event:" >&2; cat "$TMP/copier.log" >&2; exit 1; }
    echo "flow-ink-e2e: ZZ-1 in qa at once, origin flow in the event log, copier silent, vault written by flow.sh"

# Start an isolated offline agentinkd for deterministic browser QA (no host CLI probing, no WebDAV/Obsidian/Rex/Typst).
qa-agentinkd-offline port="18092" data="/private/tmp/agentink-qa-offline": build
    mkdir -p "{{data}}"
    ./.bin/daemon/agentinkd \
      --data "{{data}}" \
      --socket "{{data}}/agentinkd.sock" \
      --http-listen "127.0.0.1:{{port}}" \
      --webdav-listen off \
      --render off \
      --obsidian-backup off \
      --rex-bin off \
      --steward-offline

# Start an isolated offline agentinkd with a spec whose rows are confirmed, failed, stale and not run, for browser QA of the checks.
qa-checks port="18093": build
    #!/usr/bin/env bash
    set -euo pipefail
    unset AGENTINK_MISSION_ID AGENTINK_PROJECT AGENTINK_SOCKET AGENTINK_DATA
    dir=$(mktemp -d /private/tmp/ink-qa.XXXXXX)
    shop="$dir/shop"
    ink=("$PWD/.bin/cli/agentink-cli" --socket "$dir/s")
    cp -R e2e/testdata/evidence "$shop"
    git -C "$shop" init -q -b main
    git -C "$shop" add .
    git -C "$shop" -c user.name=qa -c user.email=qa@example.com -c commit.gpgsign=false -c maintenance.auto=false commit -qm "a shop"
    ./.bin/daemon/agentinkd --data "$dir/data" --socket "$dir/s" --http-listen "127.0.0.1:{{port}}" \
      --webdav-listen off --render off --obsidian-backup off --rex-bin off --steward-offline \
      >"$dir/agentinkd.log" 2>&1 &
    hub=$!
    trap 'kill "$hub" 2>/dev/null || true; wait "$hub" 2>/dev/null || true; rm -rf "$dir"' EXIT
    for _ in $(seq 100); do "${ink[@]}" status >/dev/null 2>&1 && break; sleep 0.1; done
    "${ink[@]}" project add "$shop" --slug shop
    cd "$shop"
    "${ink[@]}" spec move SHP-21 Developer
    "${ink[@]}" check run SHP-21 G3
    echo "Sunday is not decided" >> hours.txt
    "${ink[@]}" check run SHP-21 G1 G2 || true
    for n in 1 2; do "${ink[@]}" check review SHP-19 --round "$n" --findings "reviews/round-$n.json"; done
    echo "- $(date '+%Y-%m-%d %H:%M') — gate red: G2, G3" >> docs/specs/SHP-19-door-that-opens.md
    echo "SHP-21 is at http://127.0.0.1:{{port}}/ ; its code is $shop/hours.txt ; Ctrl-C ends and removes it"
    wait "$hub"

# A tablet's browser through a tunnel (INK-75), on binaries and a hub of its own: `rehearse` is free and uses stand-ins; `<id>` is the owner's definition and the owner's tablet.
qa-tablet mode:
    GO="{{go}}" e2e/tablet/qa.sh "{{mode}}"

# Start an isolated agentinkd with stand-ins for claude and pi, for browser QA of the improvement runs. No model is called.
qa-improve port="18093": build
    STANDIN_SECONDS=2 e2e/improve_stand_ins.sh "{{port}}"

# Free: the same two runs as smoke-improve-live with stand-ins for the models; when spec is given, also prints what would be sent from your own hub.
smoke-improve-rehearsal spec="" hub=improve_hub: build
    #!/usr/bin/env bash
    set -euo pipefail
    echo "=== with stand-ins, in an isolated hub"
    e2e/improve_stand_ins.sh 18094 python3 e2e/improve_smoke.py --hub http://127.0.0.1:18094 --project shop --spec SHP-22 --send --yes
    if [ -n "{{spec}}" ]; then
      echo && echo "=== what smoke-improve-live would send"
      python3 e2e/improve_smoke.py --hub "{{hub}}" --project agentink --spec "{{spec}}"
    fi

# Owner-started, paid: improves an open spec with the strategy from Settings, then checks the judge on the decisions kept from it. Accepts nothing.
smoke-improve-live spec hub=improve_hub:
    mkdir -p ".data/qa/{{spec}}"
    python3 -u e2e/improve_smoke.py --hub "{{hub}}" --project agentink --spec "{{spec}}" --send 2>&1 | tee ".data/qa/{{spec}}/smoke-improve-live-$(date +%Y%m%d-%H%M%S).txt"


# --- Kubernetes: k3d / k3s / k8s (ADR 0027, deploy/k8s/README.md) ---

k8s_cluster := "agentik"
k8s_image := env("K8S_IMAGE", "agentink:dev")

# Build the hub container image (agentinkd, agentink-cli, Typst 0.15.1).
k8s-image:
    docker build -f deploy/container/Dockerfile --build-arg VERSION={{version}} -t {{k8s_image}} .

# Render a kustomize overlay (k3d or cluster) without touching a cluster.
k8s-render overlay="k3d":
    kubectl kustomize deploy/k8s/overlays/{{overlay}}

# Create a dedicated k3d cluster with Traefik, import the image and deploy. Never changes your kubectl context.
# Eviction thresholds are lowered to 5% (the kubelet default imagefs 15% taints a 90%-full workstation disk).
# Panel: http://agentink.localhost:$K8S_HTTP_PORT, WebDAV: http://dav.agentink.localhost:$K8S_HTTP_PORT.
k3d-up: k8s-image
    #!/usr/bin/env bash
    set -euo pipefail
    runtime="${XDG_RUNTIME_DIR:-/tmp}"
    kubeconfig="${K8S_KUBECONFIG:-$runtime/{{k8s_cluster}}.kubeconfig}"
    port="${K8S_HTTP_PORT:-8088}"
    if ! k3d cluster list -o json | grep -q '"name": *"{{k8s_cluster}}"'; then
        k3d cluster create {{k8s_cluster}} --servers 1 --agents 0 --wait \
            -p "${port}:80@loadbalancer" \
            --k3s-arg "--kubelet-arg=eviction-hard=imagefs.available<5%,nodefs.available<5%@server:*" \
            --kubeconfig-update-default=false --kubeconfig-switch-context=false
    fi
    k3d kubeconfig get {{k8s_cluster}} > "$kubeconfig"
    chmod 600 "$kubeconfig"
    export KUBECONFIG="$kubeconfig"
    k3d image import {{k8s_image}} -c {{k8s_cluster}}
    kubectl create namespace agentink --dry-run=client -o yaml | kubectl apply -f - >/dev/null
    if ! kubectl -n agentink get secret agentink-basic-auth >/dev/null 2>&1; then
        pass="$(openssl rand -base64 18 | tr -d '/+=' | cut -c1-20)"
        kubectl -n agentink create secret generic agentink-basic-auth \
            --from-literal=users="agentink:$(openssl passwd -apr1 "$pass")" >/dev/null
        creds="$runtime/{{k8s_cluster}}.credentials"
        (umask 077; printf 'user: agentink\npassword: %s\n' "$pass" > "$creds")
        echo "created login agentink (password saved to $creds)"
    fi
    kubectl apply -k deploy/k8s/overlays/k3d
    kubectl -n agentink rollout status statefulset/agentink --timeout=180s
    echo "panel  http://agentink.localhost:${port}"
    echo "webdav http://dav.agentink.localhost:${port}"

# Delete only the dedicated k3d cluster (and its data volume).
k3d-down:
    k3d cluster delete {{k8s_cluster}}

# Install OpenShell (gateway + Agent Sandbox controller) into the dedicated k3d cluster (ADR 0027).
# Dev-only auth: the gateway accepts unauthenticated users, so keep it reachable from inside the cluster only.
k8s-openshell:
    #!/usr/bin/env bash
    set -euo pipefail
    export KUBECONFIG="${K8S_KUBECONFIG:-${XDG_RUNTIME_DIR:-/tmp}/{{k8s_cluster}}.kubeconfig}"
    kubectl apply -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.15/sandbox.yaml
    kubectl -n agent-sandbox-system rollout status deploy/agent-sandbox-controller --timeout=120s
    kubectl create namespace openshell --dry-run=client -o yaml | kubectl apply -f - >/dev/null
    helm upgrade --install openshell oci://quay.io/ai-openshell/charts/openshell --version 0.1.13 \
        --namespace openshell --set server.auth.allowUnauthenticatedUsers=true --wait --timeout 4m
    echo "gateway: openshell.openshell.svc:8080 (mTLS client bundle: secret openshell-client-tls)"

smoke-worktree-claude: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-27
    TMP=$(mktemp -d /private/tmp/ink-worktree.XXXXXX)
    SOCK="$TMP/agentinkd.sock"; REPO="$TMP/shop"; MID=""
    agentink-cli() { ./.bin/cli/agentink-cli --socket "$SOCK" "$@"; }
    cleanup() {
      [ -z "$MID" ] || agentink-cli mission stop "$MID" --json >/dev/null 2>&1 || true
      if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi
      rm -rf "$TMP"
    }
    trap cleanup EXIT
    git init -q -b main "$REPO"
    git -C "$REPO" config user.name smoke; git -C "$REPO" config user.email smoke@example.invalid; git -C "$REPO" config commit.gpgsign false
    printf '# shop\n' >"$REPO/README.md"; git -C "$REPO" add -A; git -C "$REPO" commit -qm base
    echo "smoke-worktree-claude: first answer Claude's question about trust for $REPO, then leave it with /exit"
    (cd "$REPO" && AGENTINK_HOOK_DISABLE=1 claude) || true
    BEFORE=$(git -C "$REPO" status --porcelain) # that session's MCP servers may write here, as Serena does with .serena/
    ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$SOCK" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --enable-agent-launch >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 40); do [ -S "$SOCK" ] && break; sleep 0.1; done
    agentink-cli project add "$REPO" --slug shop --orchestrator rex --json >/dev/null
    MID=$(agentink-cli mission launch --project shop --profile claude --worktree --skip-permissions "Create the file price.txt with the text 5, commit it with the message 'feat: price', and stop." --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    BRANCH="agentink/$MID"
    echo "smoke-worktree-claude: mission $MID launched, waiting for its commit (up to 180 s)"
    started() { agentink-cli mission show "$MID" --json 2>/dev/null | python3 -c 'import json,sys; sys.exit(not json.load(sys.stdin)["records"])'; }
    for _ in $(seq 1 20); do started && break; sleep 1; done
    SCREEN="" # a mission starts in a second or two; one that has not may be asking something
    started || SCREEN=$(rex capture -s agentink-shop 2>&1 | grep -v '^ *$' | tail -40)
    [ -z "$SCREEN" ] || echo "smoke-worktree-claude: the agent has not started after 20 s; its screen is kept, answer it if it asks"
    for _ in $(seq 1 90); do
      [ "$(git -C "$REPO" log -1 --format=%s "$BRANCH" 2>/dev/null)" = "feat: price" ] && break
      sleep 2
    done
    {
      echo "=== smoke-worktree-claude ($(date -u +%Y-%m-%dT%H:%M:%SZ)) mission $MID ==="
      git -C "$REPO" log --format='%h %s' "main..$BRANCH"
      agentink-cli mission show "$MID" --json | python3 -c 'import json,sys; print("timeline:", " ".join(r["kind"] for r in json.load(sys.stdin)["records"]))'
      [ -z "$SCREEN" ] || printf 'screen after 20 s without a start:\n%s\n' "$SCREEN"
    } | tee -a .data/qa/INK-27/smoke-worktree-claude.txt
    [ "$(git -C "$REPO" log --format=%s "main..$BRANCH")" = "feat: price" ] || { echo "smoke-worktree-claude: no commit on $BRANCH; look at the mission's pane" >&2; exit 1; }
    [ -z "$SCREEN" ] || { echo "smoke-worktree-claude: the agent did not start by itself; see its screen above" >&2; exit 1; }
    AFTER=$(git -C "$REPO" status --porcelain)
    [ "$AFTER" = "$BEFORE" ] || { echo "smoke-worktree-claude: the project folder was changed: was [$BEFORE], is [$AFTER]" >&2; exit 1; }

# Free macOS Rex rehearsal for INK-73 (G10): A (worktree) commits and calls `agentink-cli mission finish`,
# unblocking dependent C which branches from clean `agentink/<A>` without auto-merge and zero LLM tokens.
smoke-queue-rehearsal: build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-73
    TMP=$(mktemp -d /private/tmp/ink73-rex.XXXXXX)
    SOCK="$TMP/agentinkd.sock"; REPO="$TMP/demo"; OUT=".data/qa/INK-73/smoke-queue-rehearsal.txt"
    agentink-cli() { ./.bin/cli/agentink-cli --socket "$SOCK" "$@"; }
    dump_diag() {
      {
        echo "=== smoke-queue-rehearsal DIAGNOSTICS ($(date -u +%Y-%m-%dT%H:%M:%SZ)) ==="
        echo "--- missions ---"
        agentink-cli mission ls --project demo --json 2>&1 || true
        echo "--- rex capture ---"
        rex --autostart=false capture -s agentink-demo 2>&1 | tail -80 || true
        echo "--- agentinkd.log (tail 80) ---"
        tail -80 "$TMP/agentinkd.log" 2>&1 || true
      } | tee "$OUT" >&2
    }
    cleanup() {
      rex --autostart=false kill agentink-demo >/dev/null 2>&1 || true
      if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi
      rm -rf "$TMP"
    }
    trap cleanup EXIT
    rex --autostart=false kill agentink-demo >/dev/null 2>&1 || true
    git init -q -b main "$REPO"
    git -C "$REPO" config user.name smoke; git -C "$REPO" config user.email smoke@example.invalid; git -C "$REPO" config commit.gpgsign false
    printf '# demo\n' >"$REPO/README.md"; git -C "$REPO" add -A; git -C "$REPO" commit -qm base
    CLI_ABS="$PWD/.bin/cli/agentink-cli"
    cat >"$TMP/rehearsal-agent.sh" <<AGENT
    #!/usr/bin/env bash
    set -euo pipefail
    PROMPT="\${2:-}"
    MID="\$(git rev-parse --abbrev-ref HEAD | sed 's|^agentink/||')"
    case "\$PROMPT" in
      *REHEARSAL_STEP=A*)
        printf 'from-A\n' > a.txt
        git add a.txt
        git commit -qm 'feat: A'
        ;;
      *REHEARSAL_STEP=C*)
        test -f a.txt
        printf 'from-C\n' > c.txt
        git add c.txt
        git commit -qm 'feat: C'
        ;;
      *)
        echo "unexpected rehearsal prompt" >&2
        exit 3
        ;;
    esac
    exec "$CLI_ABS" --socket "$SOCK" mission finish "\$MID"
    AGENT
    chmod +x "$TMP/rehearsal-agent.sh"
    cat >"$TMP/profiles.json" <<EOF
    {
      "profiles": [
        {
          "id": "shell-rehearsal",
          "label": "Shell Rehearsal",
          "binary": "$TMP/rehearsal-agent.sh",
          "args": [],
          "prompt_flag": "--prompt",
          "default_model": "",
          "default_effort": ""
        }
      ]
    }
    EOF
    ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$SOCK" --http-listen off --webdav-listen off --render off --obsidian-backup off --rex-bin auto --profiles-file "$TMP/profiles.json" --enable-agent-launch >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 50); do [ -S "$SOCK" ] && break; sleep 0.1; done
    agentink-cli project add "$REPO" --slug demo --orchestrator rex --json >/dev/null
    MID_A=$(agentink-cli mission launch --project demo --profile shell-rehearsal --worktree --idempotency-key reh-a "REHEARSAL_STEP=A" --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    MID_C=$(agentink-cli mission launch --project demo --profile shell-rehearsal --worktree --depends-on "$MID_A" --idempotency-key reh-c "REHEARSAL_STEP=C" --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    ST_C=""
    for _ in $(seq 1 60); do
      ST_C=$(agentink-cli mission ls --project demo --json | python3 -c "import json,sys; ms=json.load(sys.stdin); m=[x for x in ms if x['mission_id']=='$MID_C']; print(m[0]['status'] if m else '')")
      [ "$ST_C" = "finished" ] && break
      [ "$ST_C" = "failed" ] && { echo "smoke-queue-rehearsal: C failed" >&2; dump_diag; exit 1; }
      sleep 0.5
    done
    [ "$ST_C" = "finished" ] || { echo "smoke-queue-rehearsal: timed out waiting for C to finish (status=$ST_C)" >&2; dump_diag; exit 1; }
    {
      echo "=== smoke-queue-rehearsal ($(date -u +%Y-%m-%dT%H:%M:%SZ)) A=$MID_A C=$MID_C ==="
      echo "main HEAD: $(git -C "$REPO" rev-parse --short main)"
      echo "agentink/$MID_A commits:"
      git -C "$REPO" log --format='  %h %s' "main..agentink/$MID_A"
      echo "agentink/$MID_C commits:"
      git -C "$REPO" log --format='  %h %s' "main..agentink/$MID_C"
    } | tee "$OUT"
    [ "$(git -C "$REPO" rev-list --count "main..agentink/$MID_A")" -eq 1 ]
    [ "$(git -C "$REPO" rev-list --count "agentink/$MID_A..agentink/$MID_C")" -eq 1 ]
    [ "$(git -C "$REPO" status --porcelain)" = "" ]
    echo "smoke-queue-rehearsal: PASS (evidence: $OUT)"

# Owner-started paid live CLI smoke for INK-73 (G11): read-only pre-clarify -> Inbox answer -> dependent execution (Guardrail #13) -> mission finish.
smoke-queue-live profile="claude": build
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p .data/qa/INK-73
    TMP=$(mktemp -d /private/tmp/ink73-live.XXXXXX)
    SOCK="$TMP/agentinkd.sock"; REPO="$TMP/demo"; OUT=".data/qa/INK-73/smoke-queue-live-$(date +%Y%m%d-%H%M%S).txt"
    agentink-cli() { ./.bin/cli/agentink-cli --socket "$SOCK" "$@"; }
    cleanup() {
      rex --autostart=false kill agentink-demo >/dev/null 2>&1 || true
      if [ -n "${INKD_PID:-}" ]; then kill "$INKD_PID" 2>/dev/null || true; wait "$INKD_PID" 2>/dev/null || true; fi
      rm -rf "$TMP"
    }
    trap cleanup EXIT
    rex --autostart=false kill agentink-demo >/dev/null 2>&1 || true
    git init -q -b main "$REPO"
    git -C "$REPO" config user.name smoke; git -C "$REPO" config user.email smoke@example.invalid; git -C "$REPO" config commit.gpgsign false
    printf '# demo\n' >"$REPO/README.md"; git -C "$REPO" add -A; git -C "$REPO" commit -qm base
    REAL_REX=$(command -v rex)
    REX_TRACE_DIR="$TMP/rex-trace"
    mkdir -p "$REX_TRACE_DIR"
    cat >"$TMP/rex-trace.sh" <<REXWRAP
    #!/usr/bin/env bash
    CALL_FILE=\$(mktemp "$REX_TRACE_DIR/call.XXXXXX")
    printf '%s ' "\$@" > "\$CALL_FILE"
    printf '\n' >> "\$CALL_FILE"
    if [ "\$#" -gt 0 ] && [ "\${@: -1}" = "-" ]; then
      STDIN_TMP=\$(mktemp "$REX_TRACE_DIR/stdin.XXXXXX")
      cat > "\$STDIN_TMP"
      exec "$REAL_REX" "\$@" < "\$STDIN_TMP"
    fi
    exec "$REAL_REX" "\$@"
    REXWRAP
    chmod +x "$TMP/rex-trace.sh"
    PATH="$PWD/.bin/cli:$PATH" AGENTINK_BIN="$PWD/.bin/cli/agentink-cli" ./.bin/daemon/agentinkd --data "$TMP/data" --socket "$SOCK" --http-listen 127.0.0.1:0 --webdav-listen off --render off --obsidian-backup off --rex-bin "$TMP/rex-trace.sh" --enable-agent-launch >"$TMP/agentinkd.log" 2>&1 &
    INKD_PID=$!
    for _ in $(seq 1 50); do [ -S "$SOCK" ] && grep -q 'web api at ' "$TMP/agentinkd.log" && break; sleep 0.1; done
    HTTP_URL=$(grep -m1 'web api at ' "$TMP/agentinkd.log" | awk '{print $4}')
    [ -n "$HTTP_URL" ] || { echo "smoke-queue-live: agentinkd did not print web api URL" >&2; cat "$TMP/agentinkd.log" >&2; exit 1; }
    agentink-cli project add "$REPO" --slug demo --orchestrator rex --json >/dev/null
    MID=$(agentink-cli mission launch --project demo --profile "{{profile}}" --pre-clarify --worktree --skip-permissions --idempotency-key live-prep \
      "Ask the owner one clarifying decision (options A: alpha, B: beta) about which greeting to put in greeting.txt, then once answered read the confirmed answer via agentink-cli answer <id> --json, write greeting.txt, commit it, and run agentink-cli mission finish." --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["mission_id"])')
    echo "smoke-queue-live: launched $MID (profile={{profile}}), waiting for pre-clarify..." | tee "$OUT"
    PREP_STATE=""
    QIDS=""
    for _ in $(seq 1 90); do
      INFO=$(agentink-cli mission ls --project demo --json | python3 -c "import json,sys; ms=json.load(sys.stdin); m=[x for x in ms if x['mission_id']=='$MID'][0]; print(m.get('prep_state',''), ','.join(m.get('prep_question_ids') or []), m.get('prep_error',''))")
      PREP_STATE=$(printf '%s' "$INFO" | awk '{print $1}')
      QIDS=$(printf '%s' "$INFO" | awk '{print $2}')
      echo "  prep: $INFO" | tee -a "$OUT"
      [ "$PREP_STATE" = "ready" ] && break
      [ "$PREP_STATE" = "failed" ] && { echo "smoke-queue-live: prep failed ($INFO)" | tee -a "$OUT" >&2; exit 1; }
      sleep 2
    done
    [ "$PREP_STATE" = "ready" ] || { echo "smoke-queue-live: timed out waiting for pre-clarify (state=$PREP_STATE)" | tee -a "$OUT" >&2; exit 1; }
    [ -n "$QIDS" ] || { echo "smoke-queue-live: expected >=1 Inbox question from pre-clarify" | tee -a "$OUT" >&2; exit 1; }
    SECRET_MARKER="smoke-answer-marker-alpha"
    IFS=',' read -r -a QARR <<< "$QIDS"
    for QID in "${QARR[@]}"; do
      CRIT=$(curl -fsS "$HTTP_URL/v1/questions/$QID" | python3 -c 'import json,sys; print("1" if json.load(sys.stdin).get("critical") else "0")')
      if [ "$CRIT" = "1" ]; then
        FIELDS="{\"choice\":{\"kind\":\"choice\",\"value\":\"A\",\"confirmed\":true},\"stamp\":{\"kind\":\"stamp\",\"value\":true,\"confirmed\":true}}"
      else
        FIELDS="{\"choice\":{\"kind\":\"choice\",\"value\":\"A\",\"confirmed\":true}}"
      fi
      curl -fsS -X POST "$HTTP_URL/v1/questions/$QID/answer" -H 'Content-Type: application/json' \
        -d "{\"question_rev\":1,\"fields\":$FIELDS,\"words\":\"$SECRET_MARKER\"}" >/dev/null
      echo "  confirmed question $QID (critical=$CRIT)" | tee -a "$OUT"
    done
    ST_FINAL=""
    for _ in $(seq 1 120); do
      ST_FINAL=$(agentink-cli mission ls --project demo --json | python3 -c "import json,sys; ms=json.load(sys.stdin); m=[x for x in ms if x['mission_id']=='$MID'][0]; print(m.get('status',''))")
      [ "$ST_FINAL" = "finished" ] && break
      [ "$ST_FINAL" = "failed" ] && { echo "smoke-queue-live: execution failed" | tee -a "$OUT" >&2; cat "$TMP/agentinkd.log" >&2; exit 1; }
      sleep 2
    done
    [ "$ST_FINAL" = "finished" ] || { echo "smoke-queue-live: timed out waiting for mission finish (status=$ST_FINAL)" | tee -a "$OUT" >&2; exit 1; }
    # Verify Guardrail #13 on decoded rex API stdin payloads: launched prompt carries
    # pre-clarification question_id refs and never raw owner answer text.
    python3 - "$REX_TRACE_DIR" "$QIDS" "$SECRET_MARKER" <<'PY'
    import glob, json, os, sys
    trace_dir, qids_csv, secret = sys.argv[1], sys.argv[2], sys.argv[3]
    qids = [q for q in qids_csv.split(",") if q]
    payloads = []
    for path in sorted(glob.glob(os.path.join(trace_dir, "*"))):
        raw = open(path, "r", encoding="utf-8", errors="replace").read()
        if secret in raw:
            sys.exit(f"Guardrail #13 violation: raw owner answer leaked in {path}")
        if os.path.basename(path).startswith("stdin."):
            try:
                decoded = json.dumps(json.loads(raw), ensure_ascii=False)
            except Exception:
                decoded = raw
            if secret in decoded:
                sys.exit(f"Guardrail #13 violation: raw owner answer leaked in decoded payload {path}")
            payloads.append(decoded)
    joined = "\n".join(payloads)
    has_compact = "agentink-cli mission resume " in joined
    if "Pre-clarification answers (read via agentink-cli answer <id> --json):" not in joined and not has_compact:
        sys.exit("Guardrail #13 check failed: no traced rex launch payload carried pre-clarification answer references")
    for qid in qids:
        if qid not in joined and not has_compact:
            sys.exit(f"Guardrail #13 check failed: traced rex launch payload missing question_id {qid}")
    PY
    if grep -q "$SECRET_MARKER" "$TMP/agentinkd.log" 2>/dev/null; then
      echo "smoke-queue-live: Guardrail #13 violation — raw answer marker logged by daemon" | tee -a "$OUT" >&2
      exit 1
    fi
    rex --autostart=false capture -s agentink-demo 2>&1 | tail -40 >> "$OUT" || true
    echo "smoke-queue-live: PASS (MID=$MID, QIDS=$QIDS, status=$ST_FINAL, Guardrail #13 clean, evidence=$OUT)" | tee -a "$OUT"

# --- Mobile: KMP core, Android tablet app, iPad skeleton (mobile/, ADR 0059, 0061) ---
# The Android cycle on Linux and macOS is mobile/scripts/android-dev.sh; the runbook is
# docs/development/android-tablet-cycle/README.md. None of these recipes is part of `just gate` (ADR 0059).

# Check JDK, Android SDK, KVM, adb, AVDs and attached devices, and say what is missing.
mobile-doctor:
    mobile/scripts/android-dev.sh doctor

# Install the Android SDK packages the build and the tablet emulator need (you accept the licences).
mobile-sdk-install:
    mobile/scripts/android-dev.sh sdk-install

# Create the tablet AVD (pixel_tablet, API 35, x86_64).
mobile-avd-create:
    mobile/scripts/android-dev.sh avd-create

# Start the tablet emulator and wait for it to boot.
mobile-emulator:
    mobile/scripts/android-dev.sh emulator

# Stop the running emulator.
mobile-emulator-stop:
    mobile/scripts/android-dev.sh emulator-stop

# Build, install and launch the debug app on the attached tablet or the emulator.
mobile-android-run:
    mobile/scripts/android-dev.sh run

# Rebuild and reinstall on every source change (Gradle continuous build). Stop with Ctrl-C.
mobile-android-watch:
    mobile/scripts/android-dev.sh watch

# Follow the app's log (arguments go to `adb logcat`).
mobile-android-logcat *args:
    mobile/scripts/android-dev.sh logcat {{args}}

# Save a screenshot of the tablet to .bin/mobile/ and print its path.
mobile-android-screenshot:
    mobile/scripts/android-dev.sh screenshot

# Let the tablet reach a hub on the workstation's loopback port (adb reverse).
mobile-android-reverse port:
    mobile/scripts/android-dev.sh reverse {{port}}

# Run KMP :core unit tests (Android host JVM; macOS native too when run on a Mac).
mobile-shared-test:
    #!/usr/bin/env bash
    set -euo pipefail
    standin=""
    cleanup() { [ -n "$standin" ] && rm -rf "$standin"; }
    trap cleanup EXIT
    if [ "$(uname -s)" = "Darwin" ] && ! xcodebuild -version >/dev/null 2>&1; then
        standin="$(mktemp -d /private/tmp/agentink-xcode.XXXXXX)"
        export DEVELOPER_DIR="$(mobile/xcode-stand-in.sh "$standin")"
    fi
    mobile/scripts/android-dev.sh shared-test

# Run Android unit tests across all modules and assemble the debug APK.
mobile-android-test:
    mobile/scripts/android-dev.sh test

# Run the instrumented tests on the attached tablet or the emulator.
mobile-android-instrumented:
    mobile/scripts/android-dev.sh instrumented

# Build and install a Shared.xcframework slice (macosx, iphonesimulator or iphoneos). macOS only.
mobile-shared-framework platform="macosx" configuration="Debug":
    #!/usr/bin/env bash
    set -euo pipefail
    [ "$(uname -s)" = "Darwin" ] || { echo "mobile-shared-framework needs macOS with Xcode or the Command Line Tools"; exit 1; }
    eval "$(mobile/scripts/android-dev.sh env)"
    standin=""
    cleanup() { [ -n "$standin" ] && rm -rf "$standin"; }
    trap cleanup EXIT
    if [ "{{platform}}" = "macosx" ] && ! xcodebuild -version >/dev/null 2>&1; then
        standin="$(mktemp -d /private/tmp/agentink-xcode.XXXXXX)"
        export DEVELOPER_DIR="$(mobile/xcode-stand-in.sh "$standin")"
    fi
    mobile/ios/build-shared-framework.sh "{{configuration}}" "{{platform}}"

# Run all SwiftPM module tests (macOS only).
mobile-ios-test *args: (mobile-shared-framework "macosx" "Debug")
    swift test --package-path mobile/ios/Packages/AgentInk {{args}}

# Generate mobile/ios/AgentInk.xcodeproj from project.yml (macOS, needs xcodegen).
mobile-ios-generate:
    cd mobile/ios && xcodegen generate

# Generate the Xcode project and build the iPad Simulator app (macOS, needs Xcode.app and xcodegen).
mobile-ios-build: mobile-ios-generate
    cd mobile/ios && xcodebuild -project AgentInk.xcodeproj -scheme AgentInk -destination 'generic/platform=iOS Simulator' -derivedDataPath .build/DerivedData ARCHS=arm64 CODE_SIGNING_ALLOWED=NO -quiet build

# Everything that can run on this host: KMP shared and Android always, SwiftPM only on macOS.
# The native colour tokens must equal the canonical generated copies (INK-64: `just tokens` writes both).
mobile-tokens-check:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ ! -d contracts/tokens ]; then echo "mobile-tokens-check: contracts/tokens not in this tree yet, skipped"; exit 0; fi
    cmp contracts/tokens/AgentInkTokens.kt mobile/android/ui/components/src/main/kotlin/dev/agentink/mobile/ui/components/AgentInkTokens.kt
    cmp contracts/tokens/AgentInkTokens.swift mobile/ios/Packages/AgentInk/Sources/UIComponents/AgentInkTokens.swift
    echo "mobile-tokens-check: ok"

mobile-check: mobile-shared-test mobile-android-test
    #!/usr/bin/env bash
    set -euo pipefail
    just mobile-tokens-check
    if [ "$(uname -s)" = "Darwin" ]; then just mobile-ios-test; else echo "mobile-check: SwiftPM tests skipped (not macOS)"; fi
