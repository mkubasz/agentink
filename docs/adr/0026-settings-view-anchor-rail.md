# 0026 — Settings as a routable view with an anchor rail

- **Status:** proposed
- **Date:** 2026-12-19
- **Spec:** [INK-41](../specs/INK-41-settings-view-with-anchor-rail-layout.md)

## Context
Settings are split across the `Options ▾` popover (theme, density, zoom) and the
`Profile` modal (language, then Steward, Providers and Hub tabs). The modal has no
address, cannot be searched and saves through per-form buttons with no shared
feedback. The Jobster panel solves the same problem with a Settings screen made of
a header, a grouped anchor rail and a scrolling pane of label-and-control rows; the
owner asked for that structure and layout, not for its visual theme.
Findings: [reconnaissance](../research/ui-settings-jobster-rekonesans.md).

## Decision
1. Add a tenth view, `settings`, reachable at `#settings` and `#settings/<section>`
   through the existing `switchView`/`hashToView` routing. The foot button of the
   rail, now named `Settings`, opens it.
2. Describe the page as one data structure, a section registry in
   `internal/web/assets/settings/registry.js`. The anchor rail, the content pane and
   the search read the same list, and the module stays pure so `node --test`
   covers it without a DOM.
3. Borrow Jobster's structure only: screen header with a single status line and a
   search field, a 216 px rail with group labels and a 3 px accent edge on the
   current section, a pane capped at 980 px, rows of a 340 px label column and the
   controls, and a stacked row layout below 720 px of the *pane* (measured with a
   `ResizeObserver`, not the window). Colours, type and shapes stay "Leśny zielnik".
4. Save simple rows automatically on change or blur and report each result on the
   header's status line. Provider cards and the system prompt keep an explicit
   Save, and a card's Test connection stays separate, because saving a key or a
   binary path per keystroke is unsafe.
5. Remove the `Profile` modal and the `Options ▾` popover once the view has parity.
   `openProfileDialog(tab)` remains as a thin redirect to `#settings/<section>`
   so `steward.js` and `chat-sheet.js` need no new contract.
6. Add no dependency. New code follows the panel's CSP rules: no `style=`, no
   `innerHTML`, geometry through classes or CSSOM.

## Alternatives
- **Keep the modal and restyle its tabs.** Cheapest, but it keeps the missing
  address, search and shared feedback, and it does not give the Jobster layout.
- **Port Jobster's React components.** The panel has no bundler or framework, and
  adding both is expensive to reverse and far outside this change.
- **Save everything automatically.** Simpler to explain, but it would store
  half-typed keys and paths and skip the connection test.
- **A single Save bar for the page.** Safe, but gives up the per-row feedback that
  the reference layout is built around.

## Consequences
- One place for every setting, linkable and reachable with the back button.
- The registry makes a new setting a data change, not a layout change, and lets a
  future user-defined section reuse the same renderer.
- The modal code (about 760 lines in `steward/profile-dialog.js`) is reworked
  rather than deleted: its form logic moves into row renderers, so the diff is
  large and touches `index.html`, `app.js` and `steward/i18n.js`, which other
  branches are editing. The plan keeps edits to those three files small and puts
  the new code in new files.
- Theme and density remain per-device (`localStorage`); Steward and provider
  values remain hub configuration. The page labels which is which.
- Revisit if the panel gains a build step or a component framework.
