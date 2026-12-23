# 0036 — Sandbox catalog: classes, templates, policies, targets, and Scout Lab as an example template

- **Status:** proposed
- **Date:** 2026-12-23
- **Spec:** [INK-50](../specs/INK-50-universal-sandbox-manager.md)
- **Builds on:** ADR 0035, ADR 0015, ADR 0031, ADR 0014 (0600 equipment vault)
- **Amends:** ADR 0015 (the policy is no longer written by Go string code; the lab is a template)
- **Architecture:** [`sandboxes.md`](../architecture/sandboxes.md)

## Context

`sandboxes/scout-lab/` mixes the Python project, the image recipe, an OpenShell policy and, in Go,
`BuildOpenShellPolicy` and the command strings. The draft splits this into a catalog: classes, versioned
templates, policies, targets and engine-specific extensions. The owner wants the current Scout lab to be an
**example template**, not a special case.

## Decision

1. **Layout.** Declarative data lives under `sandboxes/`; the draft's `catalog/` and `contracts/` roots do
   not exist at the top level.

   ```
   sandboxes/
     README.md
     embed.go                          # go:embed of catalog/ (precedent: skills_embed.go)
     catalog/
       classes/                        # <class>.yaml
       policies/                       # engine-neutral isolation, network, cost, lifetime profiles
       targets/                        # example targets (an engine instance, no secrets)
       extensions/<engine>/            # closed schemas for engine-specific fields
       templates/
         agents/  training/  analytics/
           <template-id>/
             template.yaml             # engine-neutral recipe, with variants per engine
             Dockerfile  ...           # whatever runs inside (Python project, notebooks, tests)
             engines/<engine>/         # artefacts only this template needs (e.g. base policy)
       engines/<engine>/               # shared artefacts for one engine
         policies/                     # network-policy fragments by intent
         credentials/                  # engine credential definitions (OpenShell provider profiles)
   ```

   `sandboxes/scout-lab/` becomes `sandboxes/catalog/templates/analytics/scout-lab/`, the reference
   example. Its id is `scout-lab`, its class is `research-lab`, and `template.yaml` keeps `aliases:
   [python314-uv-marimo]` for stored data.
2. **Published revisions are immutable.** A class or template is published as `id@revision`; an alias
   (`latest`) resolves at planning time. The embedded catalogue is revision 1 of everything it ships; later
   revisions come from the profile (disabled by default in the first release).
3. **A template names no engine flag and no secret.** It holds a class reference, a parameter schema,
   defaults, `variants` (engine, OS, architecture, image source, resources, `extensionRef`), readiness
   (probe by the manager), exposed ports, network **intents**, credential **names**, and artefact rules.
4. **Network intents** (`pypi-read`, `github-read`, `arxiv-read`, `none`) are engine-neutral. A driver
   resolves each to its own artefact: the `openshell` driver composes
   `sandboxes/catalog/engines/openshell/policies/<intent>.yaml` fragments with the template's
   `engines/openshell/base-policy.yaml`, and lints the result with `openshell policy lint` in tests.
   `BuildOpenShellPolicy` and `SandboxPolicyOptions` are deleted once the fragments exist. A driver without
   `network.egressAllowlist` refuses a template that needs an intent other than `none`.
5. **Credential bindings.** A request or template names credentials only. The hub resolves the value from
   the 0600 equipment vault (ADR 0014) at start time and hands it to the driver. The `openshell` driver maps
   a name to an OpenShell provider attached at create: the sandbox sees a placeholder and the proxy
   substitutes the token only for the declared host, port, path and binary (ADR 0031). A secret value never
   appears in an event, log line, API body, plan or catalog file.
6. **Parameters cannot widen anything.** A request may set only parameters the template author exposed; it
   cannot add network, change the host identifier, or override a class limit. Unknown extension fields are
   errors.
7. **Validation.** `agentink-cli sandbox catalog lint` validates every file against the schemas in
   `contracts/sandboxes/catalog/v1`, resolves references, and runs the driver's offline checks. The same
   checks run at hub start for the embedded set; an invalid entry is reported and skipped, never half-loaded.

Alternatives considered: one folder per engine with templates inside (duplicates every template per
engine); engine flags in `template.yaml` (couples templates to one engine); keep policies as Go strings
(rebuild for every policy change, hides what is declarative).

## Consequences

- Adding an engine adds a driver package and `sandboxes/catalog/engines/<engine>/`; existing templates are
  untouched unless they need an intent the engine has no artefact for.
- The move from `scout-lab/` leaves references to fix (justfile Python recipes, `mise.toml`, the Go default
  work directory, Knowledge component names); INK-50 phase 0 lists them.
- Scout stops being special: it asks the manager for `analytics/scout-lab`, like any other owner.
