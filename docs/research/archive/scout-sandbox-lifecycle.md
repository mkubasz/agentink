# Scout Lab sandbox lifecycle

## Summary

`inkd` orchestrates the lab from the host. NVIDIA OpenShell runs the Marimo editor and Python notebook inside a container. The Scout research agent is a separate process with a separate lifecycle: stopping the expedition does not stop its lab.

Three signals describe different things: `config.status` describes provisioning, `runner_state` describes the last managed operation (or a state inferred from a port probe), and `marimo_reachable` describes the latest loopback HTTP response. None of these is a direct inventory of running OpenShell instances.

## 1. Provision the workspace

`POST /v1/scout/expeditions/{id}/sandbox/init` generates `<data>/scouts/<id>/lab/` on the host. It contains a Dockerfile, `pyproject.toml`, an OpenShell policy, `notebooks/research_lab.py`, an `experiments/` package, a smoke test, and a copy of `report.md` if the expedition already has a report. The `ScoutSandboxProvisioned` event records the configuration; `none` becomes `ready`. No container is started. Refreshing the template rewrites generated files, including the notebook.

Sources: [initialization handler](../../internal/scout/manage/sandbox.go#L38), [workspace generator](../../internal/scout/domain/sandbox.go#L537), [event projection](../../internal/scout/domain/expeditions.go#L426).

## 2. Start and detect readiness

`POST …/sandbox/start` requires `--enable-agent-launch`, a prepared workspace, and Docker and OpenShell on `PATH`. The browser route also uses `LocalLaunchGuard`. The runner sets `starting` and runs the pipeline independently of the HTTP request. A second start for the same expedition while `starting` reuses that state. The API returns `202 Accepted` if the response still shows `starting`.

The runner builds the Docker image (5-minute timeout), then asks OpenShell to create a detached instance with the generated policy and forward the configured notebook port (2-minute create timeout). The image uses Python 3.14 and uv 0.14.0; uv installs dependencies into `/app/.venv` during the build. The foreground workload is `marimo edit` in headless watch mode, serving `/sandbox/notebooks/research_lab.py`. The managed flow does not run Marimo on the host.

After launch, the runner polls the host loopback port (default `2718`) at 500 ms intervals, with a 35-second readiness timer. A response with HTTP status `200–499` counts as reachable; the probe does not verify the server's identity. Errors in the build, launch, or readiness check set `error`. A readiness timeout does not clean up a detached instance that was already created.

While the visible Scout panel reports `starting`, it reloads sandbox status every two seconds. If `marimo_reachable` is true and the URL is loopback HTTP, the browser opens Marimo directly in an iframe rather than through an `inkd` proxy.

Sources: [route wiring](../../internal/app/app.go#L616), [HTTP response](../../internal/scout/manage/http.go#L280), [runner pipeline and probe](../../internal/scout/manage/sandbox_runner.go#L144), [image template](../../internal/scout/domain/sandbox.go#L296), [UI polling](../../internal/web/assets/scout/marimo-api.js#L59), [iframe](../../internal/web/assets/scout-marimo.js#L579).

## 3. Edit files during a session

`PUT …/sandbox/file` validates the path and content, then saves the file to the host workspace. If the runner reports `running` or the loopback port responds, `inkd` attempts to upload that file to its matching path under `/sandbox/`. Marimo's watch mode picks up changes to the notebook. An upload failure returns a sync warning without undoing the host save. There is no continuous, bidirectional sync between the workspace and the container.

Saving the expedition report through the separate report endpoint stores the report and attempts to copy it into the host lab directory. That code path does not upload `report.md` to an already-running container.

Sources: [file save and upload decision](../../internal/scout/manage/sandbox.go#L120), [runner upload](../../internal/scout/manage/sandbox_runner.go#L350), [report save](../../internal/scout/manage/reports.go#L14).

## 4. Stop, reopen, or restart

`POST …/sandbox/stop` cancels in-flight startup, sets `stopping`, attempts to stop port forwarding, and asks OpenShell to stop the named sandbox. A forwarding error is ignored. An absent or already-stopped sandbox is treated as success and the runner returns to `idle`; other stop failures set `error`. Stop does not delete the sandbox or the host workspace.

Starting again still builds an image. If the sandbox name already exists, the runner starts the existing instance (or accepts that it is already running) and tries to restore forwarding and upload the main notebook. This path does not deploy the freshly built image or synchronize the entire workspace.

Closing the browser does not call Stop. A graceful `inkd` shutdown cancels and waits for in-flight starts, but does not explicitly stop detached instances. On daemon restart, the event log restores the configuration and the runner's in-memory map starts empty. There is no automatic restart or reconciliation with OpenShell. If the loopback port still responds, a status request can present `running` even with no new managed start; conversely, the last managed state can still say `running` when the port is no longer reachable.

Sources: [existing-instance and stop paths](../../internal/scout/manage/sandbox_runner.go#L257), [runner shutdown](../../internal/scout/manage/sandbox_runner.go#L421), [app shutdown](../../internal/app/app.go#L757), [status calculation](../../internal/scout/manage/sandbox.go#L287), [separate expedition stop](../../internal/scout/manage/expeditions.go#L340).

## Isolation and verification scope

The generated image and policy specify UID/GID `1500:1500`. The generated policy makes `/app` and specified system directories read-only, permits writes under `/sandbox`, `/home/sandbox`, `/tmp`, and `/dev/shm`, and sets Landlock compatibility to `best_effort`. Default runtime egress rules allow read-only PyPI and GitHub API traffic; arXiv is opt-in. The Docker build runs before this OpenShell policy is applied.

These findings describe the checked-in code. No sandbox was launched to verify enforcement, forwarding, or restart behavior. See the [policy generator](../../internal/scout/domain/sandbox.go#L132) and [ADR 0015](../adr/0015-scout-openshell-marimo-python314-sandbox.md) for design context.
