# Technical documentation

[Desktop requirements, installation and paths](desktop-requirements.md) — Linux, macOS and Windows runtime libraries, build tools, package locations and persistent data.

`agentink-technical-documentation.pdf` is the global technical documentation, Polish (Part I) and
English (Part II), consolidated from `docs/research/archive/` and checked against the repository
on 2026-12-23 (`develop`, `1a551b6`). Sources are Typst files: `main.typ` (cover, contents), `pl.typ`, `en.typ`, `lib.typ`.

Rebuild: `typst compile --root docs/technical docs/technical/main.typ docs/technical/agentink-technical-documentation.pdf`
(fonts: Liberation Sans, DejaVu Sans Mono). Keep `pl.typ` and `en.typ` in the same structure.

Rebuild the illustrated Polish handbook from the repository root:

`typst compile --root . docs/technical/podrecznik-pl.typ docs/technical/agentink-podrecznik-pl.pdf`

Fonts: Fira Sans, Fira Mono, Roboto Slab. Keep `agentink-komunikacja.excalidraw` and its embedded PNG in sync.
