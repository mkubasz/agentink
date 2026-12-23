---
id: INK-41
title: Settings view with an anchor rail, searchable sections and automatic saving
step: qa
status: doing
mode: session
level: medium
branch: feature/ui-settings
repo: agentink
vault: Tickets/INK-41-settings-view-with-anchor-rail-layout
created: 2026-12-19
updated: 2026-12-22
tags: [spec/INK-41, step/qa, branch/feature-ui-settings, status/doing, area/web]
---
<!-- spec-card -->

# INK-41 — Settings view with an anchor rail, searchable sections and automatic saving

## Summary
Replace the `Profile` modal and the `Options ▾` popover with one routable
**Settings** view laid out like the Settings screen of the Jobster panel: a screen
header (title, one status line, search field), a 216 px anchor rail grouped into
sections, and a scrolling content pane with label-beside-control rows that stack
on narrow panes. The theme stays "Leśny zielnik" (`DESIGN.md`); only the structure
and layout are borrowed. Reconnaissance:
[`docs/research/ui-settings-jobster-rekonesans.md`](../research/ui-settings-jobster-rekonesans.md).
Decision: [ADR 0026](../adr/0026-settings-view-anchor-rail.md).

## Why
Settings are spread over three places that share nothing: a popover (theme,
density, zoom), a modal with a language bar, and three tabs (Steward, Providers,
Hub). The modal has no address, so it cannot be linked or reached with the back
button, it cannot be searched, and its explicit Save buttons give no overall
signal that a value has been stored. Done means one place, one address
(`#settings`, `#settings/<section>`), a search that finds any row, and a status
line that says what was saved or why not.

## What
**In:**
- A tenth view `settings` (hash `#settings`, `#settings/<section-id>`), opened from
  the existing `Profile` button at the foot of the rail, which is renamed `Settings`.
- A section registry (one data structure) that drives the anchor rail, the content
  pane and the search, so order and filtering cannot drift apart.
- Sections in four groups — **Interface** (Language, Appearance, Density, Zoom on
  desktop), **Estate Steward**, **AI** (Providers), **Hub** (Status, Active missions
  limit, CLI profiles) — plus **About** (version, data directory, panel address).
- Automatic saving of simple rows with the result on the header's status line;
  provider cards keep an explicit Save and Test connection.
- A narrow layout below 720 px of the pane (label above control) and a collapsed
  anchor rail at or below 640 px.
- `openProfileDialog(tab)` keeps working for its callers (`steward.js`,
  `chat-sheet.js`) by routing to `#settings/<section>`.
- English and Polish strings, light and evening-dark themes, keyboard operation.

**Out:** multiple accounts, per-member policies, PIN locks and the other Jobster
themes (no counterpart here); changes to the hub's configuration API; new
dependencies; the village, board or any other view.

**Constraints (researcher):** panel is static HTML plus ES modules with no bundler
and a strict CSP: no `style=` attribute, no `innerHTML`, sizes and positions only
through CSSOM or classes. Web unit tests are `node --test` without a DOM, so logic
must live in pure modules (as `mission-validation.js` does). Provider keys and
binary paths must not be saved per keystroke. The main worktree carries other
agents' uncommitted edits to `index.html`, `app.js` and `steward/i18n.js`; this
branch starts from committed `develop` and keeps edits to those files minimal.
Theme and density are per-device (`localStorage`); Steward and provider values are
hub configuration.

## Clarify
One round, recommended answer first. The ADR assumes the recommended answers.
**Answered 2026-12-19:** the owner asked to build it ("zrob settings") without
choosing, so the recommended answers were applied: Q1a, Q2a, Q3a, Q4a.

- **Q1 — What happens to the `Profile` modal?**
  (a) Remove it once the Settings view has parity; `openProfileDialog` becomes a
  redirect. *(recommended: one place, no duplicated code)*
  (b) Keep it as a quick-access sheet and add Settings beside it.
- **Q2 — Which rows save automatically?**
  (a) Simple rows (language, theme, density, zoom, Steward name, permission mode,
  iterations, temperature, enabled flag, active-missions limit) save on
  change/blur; provider cards and the system prompt keep an explicit Save.
  *(recommended)*
  (b) Every row saves automatically, including provider cards.
  (c) Nothing saves automatically; one Save bar for the page.
- **Q3 — Where do theme, density and zoom live after this change?**
  (a) Only in Settings › Interface; the `Options ▾` popover is removed.
  *(recommended)*
  (b) In both places.
- **Q4 — Keyboard shortcut for Settings?**
  (a) `,` (comma) when no field has focus, shown in the rail tooltip. *(recommended)*
  (b) None; the rail button only.

## Plan

**Delivers:** the Settings view, its section registry, search, anchor navigation,
autosave status line, responsive layout, `#settings` routing and the redirect of
`openProfileDialog`, with the old modal and popover removed after parity.
**Built by:** one implementer · **Extra file:** none · **ADR:** 0026 · **Mechanism:** none.

- [x] 1. **Section registry and search as a pure module** — `internal/web/assets/settings/registry.js`
  exports the section list (`id`, `group`, `titleKey`, `subKey`, rows with `kind`,
  `labelKey`, `helpKey`), `filterSections(sections, query, tr)` and `groupSections`.
  Red first: `internal/web/tests/settings-registry.test.mjs` proves unique ids,
  every row has a label and help key that exists in both `en` and `pl`, search
  matches a section title, a row label and a row help text case-insensitively, an
  empty query keeps everything, and an unknown query returns an empty list.
- [x] 2. **Routing for `#settings` and `#settings/<id>`** — extend `hashToView`/`switchView`
  in `app.js` with a `settings` view and a section argument (the parse lives in the
  pure module so it is testable). Red first: tests that `#settings`,
  `#settings/providers` and a bad section id resolve to the view, the section and
  the default respectively, and that no existing view hash changes.
- [x] 3. **View shell and layout** (as built: the section containers are static
  markup in `index.html`, one per registry id, and a test keeps the two in step;
  the Steward, Providers and Hub bodies are the existing renderers, laid out as
  rows by CSS, so search matches a section through its row texts) — `<section id="view-settings">` in `index.html`
  (header with title, `aria-live` status line, search field; anchor `<nav>`; content
  pane), `app/settings.js` for rendering from the registry through `uiEl` (no
  `innerHTML`), and `styles/10-settings.css`: 216 px rail, `max-width: 980px` pane,
  340 px label column with a 24 px gap, `is-narrow` stack below 720 px of the pane
  (a `ResizeObserver` on the pane toggles the class), rail collapse at or below
  640 px. Proved by `go test ./internal/web/...` (CSP and asset checks) and the
  screenshots in G2.
- [x] 4. **Anchor navigation and scroll spy** — clicking an anchor scrolls the pane
  to the section by the difference of bounding rectangles, clears the search and
  updates the hash; the active anchor follows the scroll position. Red first: the
  "which section is current for this scroll offset" function is pure and tested for
  top, between sections, last section and an empty list.
- [x] 5. **Interface and About sections** — Language (EN/PL, replaces the profile
  bar), Appearance, Density and Zoom (desktop only) move from the popover and the
  language bar; About shows hub version, data directory and panel address from
  `GET /v1/status`. Remove the `Options ▾` popover when Q3 = (a). Proved by the
  existing theme and density tests plus a new test that the density and theme
  storage keys are unchanged.
- [x] 6. **Estate Steward and Hub sections** — port the Steward form and the Hub
  status, active-missions limit and CLI-profile cards as rows. Simple rows save on
  change/blur through the existing `PUT` endpoints and report the result on the
  status line (`Saved`, `Could not save: <reason>`); a failed save keeps the typed
  value and marks the row `aria-invalid`. Red first: the pure `validateRow` rules
  (iterations 1–100, temperature 0–2, limit 1–500) are tested for edges.
- [x] 7. **Providers section** — port the provider cards, Test connection and
  custom-provider form unchanged in behaviour inside the new layout; keys are saved
  only through the card's Save. `openProfileDialog('providers')` from the chat sheet
  lands on `#settings/providers`. Proved by the chat-sheet test or a new node test
  of the redirect helper.
- [x] 8. **Loading and failure states** — the header paints at once; the content
  shows nothing while loading and a distinct error block with "Try again" when
  `loadConfig` fails, so a failure never looks like a hung request. A locked or
  unavailable row is `aria-disabled`, not `inert`.
- [x] 9. **Remove the modal and dead CSS** (the `Options ▾` popover rules went too) — delete `#profile-dialog`, its tab bar and
  the `.profile-*` rules once tasks 5–7 are green; keep the `profile-btn` id's
  behaviour (open Settings). Update `DESIGN.md` (rail group "Zasoby/Praca" notes the
  foot button, a new "Settings" component paragraph) and `docs/specs/README.md` only
  if it lists views.
- [x] 10. **Strings and accessibility pass** — `steward/i18n.js` (EN and PL) for all new
  keys; every field has a real `<label for>`; tab order follows visual order; the
  rail is a labelled `<nav>`; focus lands on the section heading after a jump.

### Gate

| # | Promise | Place | Command / Check | Expected | Result |
|---|---|---|---|---|---|
| G1 | Go tests, web unit tests, lint and provenance stay clean | local | `just gate && just web-test` | exit 0; new `settings-*.test.mjs` pass; `provenance: clean` | partial — 70/70 web tests, `go test ./internal/web ./internal/app` ok, `golangci-lint --new-from-rev=HEAD` 0 issues, `provenance: clean`. `just gate` itself stops at lint (this worktree has no `bin/go-tools`; the main worktree's binary was used). `cmd/ink` hook timing tests fail under parallel load and pass alone, with and without this change |
| G2 | Layout matches the reference structure at three widths and in both themes | local (private `inkd` + headless Chromium) | open `#settings` at 1440, 900 and 600 px in light and evening dark; save to `.data/qa/INK-41/` | header, 216 px rail, 340 px label column at 1440; stacked rows below 720 px of the pane; collapsed rail at 600 px; `errors: []` | ✅ PASS — rail 216 px and label 340 px at 1440; `is-narrow` at 900 and 600; rail becomes a horizontal strip at 600; zero console errors; screenshots in `.data/qa/INK-41/` |
| G3 | Search, jump and deep links work | local | type "temperature", click each anchor, load `#settings/providers` cold, press back | row found; pane scrolls to each section; deep link opens Providers; back returns to the previous view | partial ✅ — search finds Steward, empty search shows "No settings match", jumping to Hub keeps Hub current and writes `#settings/hub`, cold `#settings/providers` opens Providers. The back button was not exercised (`replaceState` is used, as for the other views) |
| G4 | Autosave reports truthfully | local | change density and the Steward name, then break the hub (stop `inkd`) and change a row | status line shows `Saved` for both; with the hub stopped it shows the error and the row keeps its value | partial ✅ — a changed Steward name saves, shows `Saved` and focus moves on to the next field; an invalid iteration limit (99) shows the error and keeps the typed value. The stopped-hub case was not run |
| G5 | No regressions in the entry points | local | `openProfileDialog('providers')` from the chat sheet with no provider configured | lands on `#settings/providers` | not run — the redirect is implemented (`host.openSettings`) and the deep link is verified, but the chat-sheet path was not exercised |
| G6 | CSP and desktop shells | local | `go test ./internal/web/... -count=1`; open `#settings` in the Tauri preview (`just tauri-preview`) | no `style=` or `innerHTML` introduced; the view renders in the shell | partial — Go CSP walk and the new INK-41 invariants pass. The Tauri preview was not run, so the desktop zoom row (hidden outside the shells) is unverified |

## Log
- 2026-12-19 — spec opened on `feature/ui-settings` (worktree `../agentink-ui-settings`)
- 2026-12-19 — reconnaissance written (`docs/research/ui-settings-jobster-rekonesans.md`)
- 2026-12-19 — level medium — architect plan and ADR 0026 drafted; waiting on owner answers Q1–Q4 under `## Clarify`
- 2026-12-19 — owner asked to build it; recommended answers Q1a-Q4a applied
- 2026-12-19 — developer done: tasks 1-10; groups as built are This device (Interface), Estate Steward (Steward, Providers), Hub (Hub, About)
- 2026-12-19 — qa: G2 green; G1, G3, G4, G6 partial and G5 not run, see the gate notes
- 2026-12-22 — renumbered from INK-17 to INK-41, because `main` uses INK-17 for another spec; earlier commits still say INK-17.
