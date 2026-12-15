---
name: spec-close
description: Close a spec only after every gate row is green, retain its final record, accept the ADR and run its post-mortem. Use for $spec-close requests.
---

# Close spec

Arguments: `[ID]` from the user's message.

Read `../spec-flow/SKILL.md`, then `../spec-flow/commands/spec-close.md` as the
full brief. Follow the Codex adapter, shell contract and approval boundaries in
the shared skill. Run only this action and its required post-mortem.
