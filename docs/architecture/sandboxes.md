# Sandboxes

Architecture note for INK-50, [ADR 0035](../adr/0035-universal-sandbox-manager-and-engine-port.md) and
[ADR 0036](../adr/0036-sandbox-templates-and-engine-artefacts.md).

## Vocabulary

| Term | Meaning |
|---|---|
| **Sandbox manager** | The `internal/sandboxes` bounded context: lifecycle, registry, limits, events. |
| **Controller** | The manager's reconcile loop, a managed `lifecycleUnit`. |
| **Engine** | Adapter for one isolation mechanism. First: `openshell`. Test: `fake`. |
| **Template** | A reusable recipe for one kind of sandbox, under `sandboxes/templates/<id>/`. |
| **Owner** | What asked for the sandbox, for example `scout.expedition/<id>`. |
| **Capabilities** | What an engine can do; checked before a spec is accepted. |

"Provider" is not used for engines: in OpenShell a provider is a credential object attached to a sandbox.

## Layers

```
 Owners: Scout expeditions, encoder inference, agent tasks
          |  SandboxService (in-process port)       HTTP /v1/sandboxes, agentink-cli sandbox ...
 +--------v---------------------------------------------------+
 | internal/sandboxes                                          |
 |  domain   Sandbox, Spec, State, Capabilities, errors        |  pure Decide*/Apply, zero I/O
 |  slices   create start stop delete exec files expose list   |  command.go handler.go events.go
 |  controller   reconcile, TTL, limits, adopt after restart   |
 |  templates    loader + validator for sandboxes/templates    |
 +--------+---------------------------------------------------+
          |  Engine port (defined in domain)
    +-----+---------------------+
 engine/openshell          engine/fake  (in-memory, test only)
```

## Lifecycle

```
requested -> creating -> starting -> running -> stopping -> stopped -> deleted
                 \           \          \
                  +-----------+----------+--> failed   (cause kept; engine resource removed)
```

- One transition in flight per sandbox; a second request waits or is refused with `ErrConflict`.
- Wanted state is an event (`sandbox.requested`, `sandbox.stopped`...); the controller drives the engine
  until the observed state matches, then appends the matching fact.
- `Create` is idempotent on `(owner, template)`: asking twice returns the same sandbox.
- After a hub restart the controller lists engine resources by label `agentink.sandbox=<id>` and adopts
  them; a resource with no event history is reported, never deleted automatically.

## The Engine port

```go
type Engine interface {
    Name() string
    Capabilities() Capabilities
    Create(ctx context.Context, s Spec) (Ref, error)
    Get(ctx context.Context, r Ref) (Observed, error)
    Start(ctx context.Context, r Ref) error
    Stop(ctx context.Context, r Ref) error
    Delete(ctx context.Context, r Ref) error
    Exec(ctx context.Context, r Ref, e ExecSpec) (ExecResult, error)
    ExecStream(ctx context.Context, r Ref, e ExecSpec) (<-chan Chunk, error) // when Capabilities.ExecStream
    PutFile(ctx context.Context, r Ref, path string, data io.Reader) error
    GetFile(ctx context.Context, r Ref, path string) (io.ReadCloser, error)
    Expose(ctx context.Context, r Ref, port int) (Endpoint, error)           // when Capabilities.Expose
}
```

`Spec` is neutral: `Template`, `Image`, `Size`, `Command`, `Env` (non-secret), `Credentials` (names),
`Ports`, `Network` (intents), `TTL`, `Labels`. The engine derives its own name from the sandbox id (the
OpenShell gateway's 19-character limit is an engine detail, not a domain rule).

| Capability | Values | Effect when missing |
|---|---|---|
| `ExecStream` | bool | owner gets buffered `Exec` only |
| `Expose` | bool | specs with exposed ports are refused |
| `Persistence` | `none`, `workspace-on-stop`, `full` | owners are told what survives a stop |
| `NetworkPolicy` | `none`, `allowlist` | templates needing intents other than `none` are refused |
| `LiveNetworkPolicy` | bool | policy changes need a restart |
| `CredentialInjection` | bool | specs with credentials are refused |
| `PrivateImages`, `Gpu`, `Snapshot` | bool | refused if requested |
| `MaxFileBytes`, `MaxIdle` | numbers | enforced by the manager before calling the engine |

Errors: `ErrNotFound`, `ErrConflict`, `ErrCapacity`, `ErrUnsupported`, `ErrAuth`, `ErrRuntimeMissing`,
`ErrTimeout`. Every engine maps its own failures to these.

## The `openshell` engine

Maps the port onto the OpenShell CLI and gateway (facts: ADR 0031, release v0.1.13):

| Port | OpenShell |
|---|---|
| `Create` | `openshell sandbox create --from <image> --policy <composed> [--provider ...] [--cpu --memory]` |
| `Stop`/`Delete` | `openshell sandbox` stop/delete |
| `PutFile` | the existing upload path used by `UploadFile` today |
| `Expose` | `openshell forward` (loopback) or `openshell service expose` |
| Network intents | policy fragments under `sandboxes/engines/openshell/policies/`, linted by `openshell policy lint` |
| Credentials | OpenShell providers from `sandboxes/engines/openshell/providers/` |

Capabilities: `Expose`, `NetworkPolicy=allowlist`, `LiveNetworkPolicy`, `CredentialInjection`; no
`Snapshot`. Docker and the `openshell` binary are checked once; absence gives `ErrRuntimeMissing`.

## Templates and files

```
sandboxes/templates/scout-lab/{template.yaml, Dockerfile, pyproject.toml, uv.lock, scout_lab/, notebooks/, tests/,
                               engines/openshell/base-policy.yaml}
sandboxes/engines/openshell/{policies/*.yaml, providers/*.yaml}
```

The catalogue is embedded in the binary; a profile may later add templates under
`<config>/sandboxes/templates/`. See ADR 0036 for `template.yaml` fields and the intent mapping.

## How Scout uses it

1. Starting an expedition sandbox calls `SandboxService.Ensure(owner="scout.expedition/<id>", template="scout-lab")`.
2. Readiness is the template's HTTP probe on the exposed `marimo` port, run by the manager.
3. Saving a notebook calls `PutFile`.
4. `/v1/scout/expeditions/{id}/sandbox*` stays as a façade over `/v1/sandboxes/*` until the UI moves, then is removed.

`ScoutSandboxConfig` keeps `enabled`, `template` and the saved `sandbox_id`; engine, port, image and policy
fields leave the Scout API.

## Safety

- Execution is always inside an engine sandbox, never on the host (ADR 0015 keeps holding).
- Secret values never reach events, logs, API bodies or template files; only names do.
- Default network policy is deny; templates opt in by intent.
- Limits: active sandboxes per hub (`--max-active-sandboxes`, validated at boot), per-file size, idle TTL.
- Handwriting and other recognised text are data and are never turned into a sandbox command.

## Observability

Structured `slog` with sandbox id, owner, template, engine, state; no command arguments or file contents.
Events feed the Activity view; a new SSE event type must be registered in `sse-worker.js` and
`realtime.js` (INK-20 rule).
