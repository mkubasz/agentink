# Technical documentation

`agentink-technical-documentation.pdf` is the global technical documentation, Polish (Part I) and
English (Part II), consolidated from `docs/research/archive/` and checked against the repository
on 2026-12-21. Sources are Typst files: `main.typ` (cover, contents), `pl.typ`, `en.typ`, `lib.typ`.

Rebuild: `typst compile --root docs/technical docs/technical/main.typ docs/technical/agentink-technical-documentation.pdf`
(fonts: Liberation Sans, DejaVu Sans Mono). Keep `pl.typ` and `en.typ` in the same structure.
