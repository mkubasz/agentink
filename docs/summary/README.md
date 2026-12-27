# AgentInk documentation

The project's current documentation, in English. It replaces the older Polish and English PDF handbooks.

| Document | Read it to learn |
|---|---|
| [`functional.md`](functional.md) | What AgentInk does: concepts, views, user journeys, CLI, worlds, shells |
| [`technical.md`](technical.md) | How it is built: contexts, event sourcing, missions, API, data, deployment, quality, sandboxes |
| [`AgentInk-Kompendium-PL.pdf`](AgentInk-Kompendium-PL.pdf) | Everything under `docs/` in one Polish PDF (machine translated): guide, architecture, roadmap, diagram atlas, notes, ADRs, specs. Built by [`kompendium/`](kompendium/README.md) |
| [`roadmap.md`](roadmap.md) | What is next: open specs by theme, the sandbox phases 4 to 9, known gaps |
| [`../architecture/`](../architecture/README.md) | Deep notes per subsystem and every diagram (Mermaid and Excalidraw) |
| [`../adr/`](../adr/README.md) | One decision record per choice that is expensive to reverse |
| [`../specs/`](../specs/README.md) | One spec per change, with its plan and log |

## Keeping it true

- These pages summarize; the specs, ADRs and architecture notes are the record. When they disagree, the
  record wins and this page is fixed.
- Status words (`shipped`, `in progress`, `designed`, `planned`) follow the spec `status:` field. Update the
  roadmap when a spec moves.
- A diagram has two sources: a `.mmd` file (Mermaid, rendered by GitLab and GitHub) and a `.excalidraw`
  file (open it at excalidraw.com or in an editor plugin). Keep both in sync; see
  [`../architecture/diagrams/README.md`](../architecture/diagrams/README.md).
