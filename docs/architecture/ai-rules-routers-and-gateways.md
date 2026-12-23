# AI rules, routers and gateways

Status: proposed (INK-42, ADR 0028). Describes the target shape; nothing here is built yet.

## Concepts

| Concept | What it is | Stored | Used by |
|---|---|---|---|
| Provider | One way to call a model (CLI dialect or OpenAI-compatible HTTP). Exists today (ADR 0018). | `<data>/steward.json` | Router targets |
| Gateway | A named OpenAI-compatible endpoint (base URL, auth reference, optional OpenShell binding). Providers of kind `http` may point at a gateway instead of a raw URL. | `<data>/gateways.json` (0600) | Providers, sandboxes |
| Router | An ordered list of routes `match -> target chain`, plus a default. Picks a provider and model per request and falls back down the chain on error or timeout. | `<data>/routers.json` | Steward loop, mission dispatch, Scout |
| Rule | Owner-written instruction text with scope (`global` or `project:<id>`), applies-to (`steward`, `missions`, `all`), enabled flag and order. | `<data>/rules/*.md` with frontmatter | Prompt assembly |
| Permission profile | Per-permission autonomy levels plus command and MCP allow/deny lists. | `<data>/steward.json` | Tool execution gate |

## Flow

```
request (task kind, project) ──► Router.Select ──► Provider(model) ──► Gateway? ──► model API
                │                                        ▲
                └─► Rules.Resolve(scope, applies-to) ────┘  (prepended to the system prompt)

OpenShell sandbox ──► https://inference.local ──► gateway bound to the sandbox ──► Gateway
```

## Boundaries

- Router, rules and gateways are pure domain code with no I/O (`decide`/`evolve` style, see
  `agent-runtime-and-durable-workflows.md`); file stores and the OpenShell CLI sit behind ports.
- Recognised handwriting is data and never becomes a rule, route or gateway (CLAUDE.md).
- Secrets (gateway tokens, API keys) stay in 0600 files and are masked in every API response.
- The OpenShell binding calls the installed `openshell` CLI only through the existing sandbox
  runner seam and never with a prerelease version.
