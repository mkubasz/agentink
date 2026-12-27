# AgentInk on Kubernetes (k3d, k3s, k8s) behind Traefik

Decision and limits: [ADR 0027](../../docs/adr/0027-kubernetes-deployment.md).

## What runs

One `StatefulSet` replica (`agentinkd` is a single writer over `events.jsonl` and
`hub.duckdb`) with a 2 Gi volume at `/data`, a `ClusterIP` Service (HTTP API 8090,
readers' WebDAV 8080), two Traefik `Ingress` objects, a basic-auth `Middleware`
and a `NetworkPolicy` (ingress from Traefik only; egress open for model
providers and git). Pod: non-root uid 10001, read-only root filesystem, no
capabilities, `RuntimeDefault` seccomp. The image holds `agentinkd`, `agentink-cli`, Typst
0.15.1 (checksum-verified), `git` and `ps`.

| Host | Behind | Purpose |
|---|---|---|
| `agentink.localhost` | Traefik basic auth | the API only, including missions, Orders, village, knowledge and project files |
| `dav.agentink.localhost` | per-device token (`agentink-cli device add`) | readers' WebDAV share |

## Local k3d

```sh
just k3d-up      # image + cluster `agentik` (with Traefik) + deploy
```

It prints the URLs and writes the generated login to
`$XDG_RUNTIME_DIR/agentik.credentials` (mode 0600). Open
<http://agentink.localhost:8088> (`K8S_HTTP_PORT` changes the port).
`*.localhost` resolves to 127.0.0.1 in browsers and curl. `just k3d-down`
removes only that cluster. The recipe never changes your `kubectl` context and
never touches other k3d clusters. Needs `docker`, `k3d`, `kubectl`, `openssl`.

Pair a reader: `kubectl -n agentink exec agentink-0 -- agentink-cli device add NAME --project SLUG`.

## k3s or k8s

1. Push an image: `docker build -f deploy/container/Dockerfile -t REGISTRY/agentink:TAG .`
2. Edit `overlays/cluster/kustomization.yaml`: image, the two hosts,
   `AGENTINK_HTTP_ALLOWED_HOSTS` (add `:port` if not 80/443) and `AGENTINK_WEBDAV_URL`.
3. Create the login (the API stays closed until this exists; the hub serves no browser UI, ADR 0057, clients are the desktop and tablet applications):
   ```sh
   kubectl create namespace agentink
   kubectl -n agentink create secret generic agentink-basic-auth \
     --from-literal=users="me:$(openssl passwd -apr1 'CHOOSE-A-PASSWORD')"
   ```
4. `kubectl apply -k deploy/k8s/overlays/cluster`

Needs Traefik v3 with its CRDs (k3s ships it), a default `StorageClass`
(k3s: `local-path`) and a CNI that enforces `NetworkPolicy`. For TLS add a
`websecure` entrypoint and certificate to the Ingress; basic auth over plain
HTTP is only acceptable on localhost.

## How the trust model works

`agentinkd` runs with `--http-trust-proxy`, `--http-allow-any` and
`--http-allowed-hosts`. It still rejects any `Host` that is neither loopback nor
listed (DNS rebinding) and any cross-origin mutation, but no longer refuses the
mission, file and Orders endpoints for non-loopback peers. That is safe only
because Traefik authenticates every request first. **Do not publish port 8090
by any other route.** `agentinkd` refuses to start with `--http-trust-proxy` unless
hosts and `--http-allow-any` are set.

Health probes send `Host: localhost`, so they pass the same guard.

## OpenShell in the cluster

OpenShell runs on Kubernetes (its `kubernetes` compute driver). `just k8s-openshell`
installs Agent Sandbox v1.0.15 and the OpenShell chart 0.1.13 into `agentik`.
Verified on k3d: the gateway is `Connected` over mTLS, and `openshell sandbox create
--no-keep -- sh -c '...'` ran a command in a sandbox pod (uid 10001) and deleted it.
Requirements: Kubernetes 1.33+, a CNI that enforces ingress and egress
`NetworkPolicy` (k3s's kube-router does), a default `StorageClass`, and the CLI
at the same version as the gateway (CLI 0.1.4 fails with `BadSignature` against
0.1.13). `openshell gateway add --local` overwrites `mtls/`, so copy
`ca.crt`, `tls.crt`, `tls.key` from the `openshell-client-tls` Secret afterwards.

This does **not** yet make Scout Lab work from the AgentInk pod; see the next section.

## What stays unavailable, and why

- **Agent launches from Garrison** (Rex, `claude`, `pi`, `codex`, `agy` run in
  terminals): not in the image, and `--enable-agent-launch` stays off.
- **Obsidian backup** needs the desktop Obsidian CLI.
- **OCR worker**: not yet wired into `agentinkd` (INK-1 task 4.1 is open).
- **Scout Lab from inside the cluster** needs three code changes first: Scout runs
  `docker build` and then `openshell sandbox create --from <local image>` (a
  cluster pulls from a registry, and the pod has no Docker); it reaches Marimo
  through a CLI port-forward on the pod's loopback, which a browser cannot
  reach; and the pod needs the `openshell` CLI plus the gateway's mTLS bundle.
- **More than one replica** would corrupt the event log.
