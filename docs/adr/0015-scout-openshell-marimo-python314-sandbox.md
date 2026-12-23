# 0015 — Scout OpenShell research sandbox with Python 3.14, uv_build, and interactive Marimo

- **Status:** proposed
- **Date:** 2026-12-16
- **Spec:** Scout extension (builds on ADR 0014)
- **Amended by:** [ADR 0035](0035-universal-sandbox-manager-and-driver-contract.md) (the runner moves into the sandbox manager) and [ADR 0036](0036-sandbox-catalog-templates-and-the-scout-example.md) (the lab becomes an example template)

## Context

Long-running Scout research expeditions (ADR 0014) produce multi-step findings and Markdown reports, but owners frequently want to immediately prototype, benchmark, or reproduce algorithms described in the research without letting an autonomous agent execute arbitrary Python code directly on the host machine.

At the same time, AgentInk's Scout UI needed:
1. A collapsible Scholar plan with individually expandable, Markdown-formatted waypoints (including tables, code blocks, and `--note-file` support) alongside a collapsible/expandable formatted report view.
2. A repeatable, modern Python 3.14 + `uv` + `uv_build` + interactive `marimo` research lab template modeled on the owner's `aiwatcher` Python 3.14 notebook runtime (`requires-python = ">=3.14"`, `uv_build>=0.13.9,<0.14`, strict `mypy`, `ruff` `py314`, and hardened Marimo plugin allowlists).
3. Kernel- and proxy-enforced container isolation via **NVIDIA OpenShell** (`https://github.com/ai-openshell/openshell`) using declarative Landlock filesystem rules and default-deny network policies.

## Decision

1. **Reusable Python 3.14 template in `scout-lab/`**:
   - Uses `requires-python = ">=3.14"`, `uv_build>=0.13.9,<0.14`, `[tool.uv] required-version = ">=0.13.9,<0.14"`, `marimo>=0.26.1,<0.27`, `orjson`, `pydantic`, `structlog`, and strict `ruff` / `mypy` / `pytest` gates.
   - Ships a hardened `Dockerfile` (`ghcr.io/astral-sh/uv:0.13.9` + `python:3.14-slim-bookworm`, non-root `USER 1500:1500`, empty Marimo plugin allowlists/denylists) and `openshell-policy.yaml` (`version: 1`, Landlock read-only system dirs, read-write `/sandbox` and `/tmp`, default-deny network policies with read-only PyPI/GitHub presets).
2. **Per-expedition sandbox scaffolding in `internal/scout/`**:
   - `POST /v1/scout/expeditions/{id}/sandbox/init` and `agentink-cli scout sandbox init <id>` materialize `<data>/scouts/<id>/lab/` with `pyproject.toml`, `Dockerfile`, `openshell-policy.yaml`, `experiments/` (`py.typed`), `tests/`, and an interactive `notebooks/research_lab.py` seeded with the expedition's topic, objective, waypoints, and live `report.md` viewer.
   - Saving a report automatically syncs `report.md` into the expedition's lab directory when provisioned.
   - `GET /v1/scout/expeditions/{id}/sandbox` exposes copy-ready OpenShell commands (`openshell sandbox create --from ... --policy ... --forward 2718 -- marimo edit ... --watch --skip-update-check ...`, `openshell forward start`, `openshell sandbox connect`, `openshell policy lint`) plus local availability probes for `openshell`, `docker`, and `uv`, live loopback Marimo reachability (`127.0.0.1:<port>`), and managed container runner status.
   - `POST /v1/scout/expeditions/{id}/sandbox/{start,stop}` (behind `LocalLaunchGuard` and `--enable-agent-launch`) starts and stops the isolated **NVIDIA OpenShell + Docker** container only (never invoking `uv` or `marimo` directly on the host — confirmed by owner round `scout-marimo-r1`, `01M9ZPYZHD42AWN23J121RP00W` choice B).
   - `PUT /v1/scout/expeditions/{id}/sandbox/file` writes UTF-8 text files strictly within `<data>/scouts/<id>/lab/` (symlink- and traversal-checked) and uploads edits via `openshell sandbox upload` into running containers so `marimo edit --watch` reloads live.
3. **Scout UI disclosures, CodeMirror 6 workbench & embedded Marimo iframe (`internal/web/assets/`)**:
   - Upgraded strict-CSP-safe `renderMarkdown` to support GFM tables, horizontal rules, heading hierarchy, task lists, and keyboard-scrollable `<pre role="region" tabindex="0"><code>` blocks.
   - Scholar Plan and Report panels collapse with `hidden="until-found"` (preserving Find-in-Page via `beforematch`), while individual waypoints render as native `<details>` disclosures with Markdown-formatted goals and Scout findings.
   - Hybrid Marimo Research Lab workbench (`internal/web/assets/scout-marimo.js`, confirmed by owner round `scout-marimo-r1`, `01M9ZPY1Z9FP4EM34Q3CTYW0WG` choice A): inline ShadowRoot-mounted CodeMirror 6 editor for viewing/editing/saving `notebooks/research_lab.py` and sandbox files alongside an embedded live Marimo `<iframe>` (loopback-only CSP `frame-src 'self' http://127.0.0.1:* http://localhost:*`) with fullscreen expand/dock via `moveBefore()` so active Marimo sessions never reload.

## Alternatives

- **Run Marimo directly on the host without a container sandbox**: rejected — executing untrusted research prototypes directly on the developer's host bypasses filesystem and network isolation.
- **Plain `docker run` without OpenShell policy**: rejected — lacks declarative Landlock filesystem rules and L7 default-deny egress controls provided by NVIDIA OpenShell.
- **Third-party JS Markdown library (`marked` / `DOMPurify`)**: rejected — keeps `internal/web/` zero-build, zero-`innerHTML`, and compliant with strict CSP `script-src 'self'`.

## Consequences

- `just gate` verifies Go tests/lint/provenance alongside both `worker/` and `scout-lab/` (`pytest`, `ruff`, `mypy --strict`).
- Hosts without `openshell` installed still get full workspace scaffolding, offline `uv run ... marimo edit` commands, and clear runtime-availability pills in the UI.
