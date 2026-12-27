# 0027 — Kubernetes deployment (k3d, k3s, k8s) behind Traefik

- **Status:** proposed; the browser edition is dropped by [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md)
- **Date:** 2026-12-18

## Context

AgentInk ran only as a user or systemd service on one machine (`deploy/`). Owners
want it in a cluster: local k3d to try it, k3s or k8s for a home server. `inkd`
keeps state in `events.jsonl` plus a disposable `hub.duckdb` (ADR 0005, ADR 0012),
binds loopback by default, rejects non-loopback `Host` headers (DNS rebinding,
security.md #20), hard-refuses ~25 mission, file and Orders endpoints when
`--http-allow-any` is set (`LocalLaunchGuard`, ADR 0013) and has no login of its
own. A plain Ingress therefore returned 403 on probes and left much of the panel
dead.

## Decision

Ship one image (`deploy/container/Dockerfile`: `inkd`, `ink`, Typst 0.15.1 by
sha256, `git`, `ps`) and Kustomize manifests (`deploy/k8s/`: base, overlays `k3d`
and `cluster`). Traefik is the entry point.

- **Trusted-proxy mode in `inkd`** (new): `--http-allowed-hosts` adds Host/Origin
  names to the loopback allowlist (`httpapi.HostGuard`); `--http-trust-proxy`
  lifts `LocalLaunchGuard` for those endpoints. The operator thereby asserts that
  an authenticating proxy is the only route in. `config.Validate` refuses
  `--http-trust-proxy` without allowed hosts and `--http-allow-any`. Defaults and
  every existing guard are unchanged. Env: `AGENTINK_HTTP_ALLOW_ANY`,
  `AGENTINK_HTTP_ALLOWED_HOSTS`, `AGENTINK_HTTP_TRUST_PROXY`.
- **Authentication at the edge:** a Traefik `basicAuth` Middleware fed by the
  Secret `agentink-basic-auth`. Missing Secret means 401/500, never an open panel.
  The WebDAV host is not behind it: it has per-device tokens (security.md #2).
- **One replica, StatefulSet, one RWO volume**: single writer.
- **No Helm, no operator**: Kustomize ships with `kubectl`; no new dependency, so
  no `ACKNOWLEDGMENTS.md` entry.
- `just k3d-up` creates its own cluster, generates the login and never switches
  the user's kubectl context.

## Consequences

Easier: reproducible local and home-server deployment, full panel including
missions' read paths, Orders, village, knowledge, workspace files and WebDAV.
Harder: security now rests on the proxy; publishing port 8090 any other way
exposes unauthenticated project-file endpoints. Basic auth over HTTP needs TLS
outside localhost. Still unavailable in the cluster: agent launches (Rex and the
agent CLIs are not in the image), Obsidian backup (its CLI drives a running
desktop app and no official image exists), the OCR worker (not yet wired into
`inkd`) and Scout Lab. OpenShell itself runs in the cluster (`just k8s-openshell`,
verified with a real sandbox), but Scout needs a prebuilt registry image, a
proxied Marimo URL and the CLI plus mTLS bundle in the pod: a separate decision.

Verified on k3d v5.9.0 / k3s v1.35.5: no login 401, wrong login 401, login 200;
`POST /v1/orders` 201 (was 403 under `--http-allow-any`); cross-origin POST 403;
unknown Host 404; WebDAV 207 with a device token and 401 without; data survives
deleting the pod. Unit tests: `HostGuard`, config validation, and the app-level
`TestWebHandler_TrustedProxyLiftsLaunchGuardOnlyForAllowedHost`. Not verified: k3s
on a real node, k8s, TLS, arm64 image (its Typst checksum is pinned, the image was
built for amd64 only), `just gate` as a whole (the lint run was limited to changed
code; `cmd/ink` hook timing tests are flaky under parallel load and pass alone).
