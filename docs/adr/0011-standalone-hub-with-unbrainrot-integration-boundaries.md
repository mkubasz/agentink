# 0011 — AgentInk stays a standalone hub and integrates with Unbrainrot by contract

- **Status:** accepted (2026-12-22, at INK-1's close: in force since it was written)
- **Date:** 2026-12-15
- **Spec:** docs/specs/archive/INK-1-agentink-foundation.md · **Decision point:** D12 (owner: "tak zrobmy A")

## Context

The owner's `unbrainrot-app` repository already implements a mature study
application across Android (including native BOOX Tab X C stylus/PDF rendering
with MuPDF), browser extension, macOS menu bar, and a local `mlplatform`
PDF/LightOCR worker (`UB-31`), using the "Leśny zielnik" visual theme.

AgentInk (`INK-1`) solves a separate problem across all repositories: a local
coding-agent decision hub (`agentink-service`, `agentink-cli`, Typst page/booklet rendering,
WebDAV for Supernote Manta, Syncthing watch for Boox, `specflow`, and
`herdr`/`rex` delivery) under its own security boundary (handwriting is
untrusted data, never an instruction; `docs/architecture/security.md`).
Supernote Manta cannot run the Unbrainrot Android app and relies on WebDAV.

## Decision

- **Separate repositories, no monorepo merge.** AgentInk remains a standalone
  Go + Python repository (`github.com/mkubasz/agentink`) with zero runtime or
  build dependency on `unbrainrot-app` (no Node/WXT, Gradle/Android, or
  DuckDB study schema inside AgentInk).
- **Shared visual system by specification, not shared build artifacts.**
  AgentInk adopts the "Leśny zielnik" palette, Vollkorn + Nunito typography,
  and flat e-ink layout rules in `DESIGN.md` and `internal/pages/domain/templates/`
  (both single-page `decision.typ` cards and multi-page YAML `decision-pack.typ`
  booklets).
- **Shared OCR capability behind the ADR 0007 worker boundary.** In Phase 4,
  `inkworker` (`worker/`) owns AgentInk's page alignment, zone cropping,
  checkbox detection, and `contracts/ocr.schema.json` output, and may delegate
  handwriting OCR to an existing local LightOCR backend (such as `mlplatform`
  from `UB-31`) over loopback/Unix socket rather than maintaining a second
  independent OCR model stack.
- **Unbrainrot as an optional HTTP client surface.** Any future BOOX or macOS
  decision view inside `unbrainrot-app` integrates with `agentink-service` strictly as an
  external client over `agentink-service`'s documented HTTP/contract API (fetching inbox
  items/PDFs and submitting annotated answers), leaving WebDAV (Supernote
  Manta), Syncthing, CLI, and voice as first-class standalone paths.

## Alternatives

- **Merge AgentInk into `unbrainrot-app` as a module (Option B).** Would reuse
  the Android BOOX pen stack and macOS bar directly inside one app, but couples
  two distinct domains and threat models (personal study vs coding-agent
  control), bloats an already large multi-platform repo, complicates Supernote
  WebDAV and cross-repo CLI usage, and prevents shipping AgentInk independently.
- **Keep both completely isolated with duplicate OCR and themes (Option C).**
  Forces building and maintaining a second OCR stack and diverging page visual
  language across the same owner's e-ink devices.

## Consequences

- AgentInk stays fast to build, test, and run (`just gate`, `just e2e`) across
  any repository on the owner's machine.
- Phase 4 (`worker/`) stays focused on AgentInk-specific geometry (fiducials,
  QR, zone crops, checkbox scoring, CER harness) while reusing LightOCR locally
  where available.
- Any future `unbrainrot-app` client integration requires a stable, authenticated
  HTTP/contract surface on `agentink-service` rather than direct event-log or filesystem
  access.
