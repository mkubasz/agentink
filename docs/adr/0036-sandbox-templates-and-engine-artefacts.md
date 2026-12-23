# 0036 — Sandbox templates, neutral network intents and engine artefacts

- **Status:** proposed
- **Date:** 2026-12-23
- **Spec:** [INK-26](../specs/INK-26-universal-sandbox-manager.md)
- **Builds on:** ADR 0035 (sandbox manager), ADR 0015 (Scout sandbox), ADR 0031 (OpenShell exposure and
  provider profiles), ADR 0014 (0600 equipment vault)
- **Amends:** ADR 0015 (the policy is no longer written by Go string code)
- **Architecture:** [`sandboxes.md`](../architecture/sandboxes.md)

## Context

`sandboxes/scout-lab/` mixes four things: the Python project that runs inside (`scout_lab`, notebooks,
`pyproject.toml`), the image recipe (`Dockerfile`), an OpenShell policy (`openshell-policy.yaml`) and,
in Go, `BuildOpenShellPolicy` and the CLI command strings that decide ports and names. With a second
template (encoder inference) and OpenShell-only artefacts such as provider profiles and network
policies, one flat folder per sandbox will not scale and will hide which files are engine-neutral.

## Decision

1. **Layout of `sandboxes/`.**

   ```
   sandboxes/
     README.md
     embed.go                         # go:embed of templates/ and engines/ (precedent: skills_embed.go)
     templates/
       <template-id>/
         template.yaml                # engine-neutral recipe (below)
         Dockerfile                   # OCI image recipe
         ...                          # whatever runs inside (pyproject.toml, scout_lab/, notebooks/, tests/)
         engines/<engine>/            # artefacts only this template needs from that engine (optional)
     engines/
       <engine>/
         README.md
         policies/                    # reusable network-policy fragments, by intent name
         providers/                   # engine credential definitions (OpenShell provider profiles)
   ```

   `sandboxes/scout-lab/` becomes `sandboxes/templates/scout-lab/`. Template ids are the directory names;
   `template.yaml` lists `aliases` so persisted data that says `python314-uv-marimo` still resolves.
2. **`template.yaml` is engine-neutral.** It names: `id`, `aliases`, `image` (tag and build context),
   `workspace` path, `command` (the main process, or none), `ports` (name, number, whether to expose),
   `ready` (an HTTP or TCP probe that the manager runs, not the template), `size` (a named class such as
   `small`, with explicit CPU and memory the engine maps), `network.intents`, `credentials` (names only),
   `ttl`, and `labels`. It contains no OpenShell flag, no policy YAML and no secret value.
3. **Network intents.** A template asks for behaviour by intent (`pypi-read`, `github-read`,
   `arxiv-read`, or `none` for default deny). The engine resolves each intent to its own artefact: the
   `openshell` engine composes `engines/openshell/policies/<intent>.yaml` fragments with the template's
   `engines/openshell/base-policy.yaml` (filesystem, process, landlock) into one policy, and lints it with
   `openshell policy lint` in tests. An engine without `NetworkPolicy=allowlist` refuses a template that
   needs an intent other than `none`. `BuildOpenShellPolicy` and `SandboxPolicyOptions` are deleted once
   the fragments exist.
4. **Credentials.** A template or spec names credentials only (`credentials: [github]`). The value is
   resolved by the hub from the 0600 equipment vault (ADR 0014) at start time and handed to the engine.
   For OpenShell the engine maps a name to an OpenShell **provider** attached with `--provider`: the
   sandbox sees a placeholder, and the proxy substitutes the token only for the declared host, port, path
   and binary (ADR 0031). Provider profiles live in `sandboxes/engines/openshell/providers/`. A secret
   value never appears in an event, a log line, an API response or a template file.
5. **Where files come from.** The embedded catalogue is the built-in set. A profile may add or override
   templates under `<config>/sandboxes/templates/` (later slice, off by default), validated by the same
   loader; a template that fails validation is reported and skipped, never half-loaded.
6. **Validation.** `agentink-cli sandbox template lint [id]` validates `template.yaml`, checks that
   referenced intents and credentials resolve for the selected engine, and runs the engine's offline
   lint where one exists. The same checks run in `cfg.Validate()`-style at hub start for the embedded set.

Alternatives considered: keep policies as Go strings (every policy change needs a rebuild and review of
Go code, and it hides what is declarative); one folder per engine with templates inside (duplicates a
template per engine); put engine flags directly in `template.yaml` (couples every template to one engine,
which is what this ADR removes).

## Consequences

- Adding an engine means adding `sandboxes/engines/<engine>/` and an adapter package; no template changes
  unless it needs an intent the engine has no artefact for.
- The move from `scout-lab/` leaves references to fix (justfile Python recipes, `mise.toml`, the Go
  default work directory, Knowledge component names); INK-26 phase 0 lists them.
- Policies become reviewable YAML with offline lint instead of generated text.
- Credential handling gains one more indirection (name to vault entry to engine credential); that is the
  price of keeping values out of events and templates.
