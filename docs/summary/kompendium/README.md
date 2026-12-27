# Compendium (Polish PDF of docs/)

`build.py` turns every document under `docs/` into `docs/summary/AgentInk-Kompendium-PL.pdf`: a cover, a table
of contents with page numbers, nine chapters (guide, architecture, roadmap, diagram atlas, architecture notes,
ADRs, specs, archived specs, plans) and a PDF outline. The sources are English; the PDF is a machine translation.

## Pipeline

1. `load` reads each Markdown file with pandoc into an AST. Code, identifiers, paths, links and glossary terms are
   masked as `[n]` so the translator only sees prose (`translate.py`).
2. `export DIR` writes the segments that are not in the cache as `DIR/in-NN.json` (about 22 000 characters each).
3. A translator fills `DIR/out-NN.json` with the same keys. `ingest DIR` keeps a translation only when its
   `[n]` masks match the source exactly; rejected segments are written to `DIR/retry/`.
4. `all` (or `html`, `pdf`) builds `kompendium.html` (Mermaid diagrams are rendered in the page, their labels are
   translated too) and prints it with Chrome. Pass one fills in the table of contents page numbers.

Translations are cached by text hash in `$KOMPENDIUM_WORK/cache.json` (default `.bin/kompendium`, git-ignored), so
a rerun only translates what changed.

## Translators

- **Claude Haiku 5.5 through subagents (preferred).** Start one `haiku` subagent per batch; each reads `RULES.md`
  (the translation rules: masks, glossary, status words) and writes its `out-NN.json`. The 34 batches of the first
  run cost well under one US dollar; the text goes to the Anthropic API, so use it only for documents that may leave
  the machine. Start with one batch, check the masks with `ingest`, then run the rest in waves.
- **Argos Translate (fully local, weaker Polish).** `python3 build.py translate` with `KOMPENDIUM_PY` pointing at a
  venv that has `argostranslate` and the en to pl model, and `ARGOS_CHUNK_TYPE=MINISBD`.
- A local LLM through Ollama is possible but slow on CPU (hours); keep the same `RULES.md` and the same mask check.

## Needs

`pandoc`, `pdfinfo` and `pdftotext` (poppler), Chrome (`KOMPENDIUM_CHROME`, default the Flatpak build, which gets
read and write access to the work directory only), and `mermaid.min.js` in the work directory
(`npm install mermaid@11` and copy `node_modules/mermaid/dist/mermaid.min.js`).
