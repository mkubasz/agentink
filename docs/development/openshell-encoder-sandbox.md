# Runbook: encoder inference in an OpenShell sandbox and in the cluster

Spec [INK-23](../specs/INK-23-openshell-encoder-inference-sandbox.md), decision
[ADR 0031](../adr/0031-encoder-inference-server-and-openshell-exposure.md), design
[`encoder-inference.md`](../architecture/encoder-inference.md). Files live in
[`deploy/encoder-inference/`](../../deploy/encoder-inference/). Nothing here needs `sudo`; the
commands below were written against OpenShell **v0.1.13** (stable, 2026-12-16) and the flags were
checked against that CLI's `--help`. They have **not** been run against a cluster by the author.

Two paths use the same image:

- **A. In-cluster service (recommended for callers):** Deployment, ClusterIP Service and
  NetworkPolicy in `agentink-inference`. Reachable as
  `http://encoder-inference.agentink-inference.svc:8080` from the `agentink` namespace.
- **B. OpenShell sandbox:** the image runs under a strict policy; it is published through
  `openshell service expose` (a gateway-managed URL). OpenShell v0.1.13 documents no ClusterIP for
  sandboxes, so other pods cannot call it directly.

Pick A, B or both. Models (about 3.5 GB) are downloaded once, per path, into its own volume.

```sh
export KUBECONFIG="${K8S_KUBECONFIG:-${XDG_RUNTIME_DIR:-/tmp}/agentik.kubeconfig}"   # the k3d cluster of `just k3d-up`
cd <repository root>
```

## 0. Build the image and load it into the cluster

```sh
docker build -t agentink-encoder:0.1.0 deploy/encoder-inference/server     # about 3 minutes, 2.1 GB image
k3d image import agentink-encoder:0.1.0 -c agentik                         # k3s/k8s: push to your registry and edit k8s/kustomization.yaml `images`
```

Weights are not in the image. Unit tests (no model, no network):
`cd deploy/encoder-inference/server && uv run --no-project --python 3.12 --with-requirements requirements-test.txt pytest -q`.

## 1. Token (never committed)

```sh
umask 077
openssl rand -base64 32 | tr -d '/+=' > "$XDG_RUNTIME_DIR/encoder.token"      # 40+ chars, kept outside the repo
export ENCODER_TOKEN="$(cat "$XDG_RUNTIME_DIR/encoder.token")"
```

## A. In-cluster Deployment and Service

```sh
kubectl apply -f deploy/encoder-inference/k8s/namespace.yaml
kubectl -n agentink-inference create secret generic encoder-token --from-file=token="$XDG_RUNTIME_DIR/encoder.token"
kubectl apply -f deploy/encoder-inference/k8s/pvc.yaml -f deploy/encoder-inference/k8s/networkpolicy.yaml

# one-time download of the four pinned revisions (egress 443 to public addresses only)
kubectl apply -f deploy/encoder-inference/k8s/download-job.yaml
kubectl -n agentink-inference wait --for=condition=complete job/encoder-download --timeout=30m
kubectl -n agentink-inference logs job/encoder-download | tail -5

kubectl apply -k deploy/encoder-inference/k8s
kubectl -n agentink-inference rollout status deploy/encoder-inference --timeout=120s
```

The Gemma-licensed PolDense-150M is among the four. To skip it until INK-23 Clarify 3 is answered,
edit `command` of the Job to `[python, -m, encoder_server.main, download, sdadas/polish-reranker-base-ranknet, Qwen/Qwen3-Embedding-0.6B, Qwen/Qwen3-Reranker-0.6B]`.
A model that is not downloaded returns `503 model_unavailable`, the others keep working.

### Verify with curl

```sh
kubectl -n agentink-inference port-forward svc/encoder-inference 18080:8080 &   # bypasses the NetworkPolicy, for a first check
H="Authorization: Bearer $ENCODER_TOKEN"; J='Content-Type: application/json'; U=http://127.0.0.1:18080
curl -s $U/healthz/ready
curl -s -H "$H" $U/v1/models
curl -s -H "$H" -H "$J" $U/v1/embeddings -d '{"model":"OPI-PIB/PolDense-150M","input":["Jak dożyć 100 lat?"],"input_type":"query"}' | head -c 300
curl -s -H "$H" -H "$J" $U/v1/embeddings -d '{"model":"Qwen/Qwen3-Embedding-0.6B","input":"What is the capital of China?","input_type":"query"}' | head -c 300
curl -s -H "$H" -H "$J" $U/v1/rerank -d '{"model":"sdadas/polish-reranker-base-ranknet","query":"Jak dożyć 100 lat?","documents":["Trzeba zdrowo się odżywiać i uprawiać sport.","Zakupy potwierdzasz PINem."]}'
curl -s -H "$H" -H "$J" $U/v1/rerank -d '{"model":"Qwen/Qwen3-Reranker-0.6B","query":"What is the capital of China?","documents":["The capital of China is Beijing.","Gravity is a force."],"return_documents":true}'
curl -s -o /dev/null -w '%{http_code}\n' $U/v1/models          # expect 401
kill %1
```

Expected: embeddings of dimension 768 (PolDense) and 1024 (Qwen), L2 norm 1; the relevant document
first, Polish reranker score about 0.1 against about -2.5 (raw logits), Qwen reranker about 0.9995
against about 0.00001 (probability). The first call per model loads it (5-40 s), later calls take tens of
milliseconds for short inputs (measured on the author's workstation, not on your cluster).

### Verify the NetworkPolicy from inside the cluster

```sh
# allowed: a pod in the agentink namespace (restricted Pod Security needs the securityContext)
kubectl -n agentink run enc-check --rm -i --restart=Never --image=curlimages/curl:8.11.1 \
  --overrides='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":1000,"seccompProfile":{"type":"RuntimeDefault"}},"containers":[{"name":"enc-check","image":"curlimages/curl:8.11.1","args":["-s","-H","Authorization: Bearer '"$ENCODER_TOKEN"'","http://encoder-inference.agentink-inference.svc:8080/v1/models"],"securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}'
# refused (times out): the same from the default namespace
kubectl -n default run enc-deny --rm -i --restart=Never --image=curlimages/curl:8.11.1 -- -s -m 5 http://encoder-inference.agentink-inference.svc:8080/healthz/live || echo "blocked, as intended"
```

The NetworkPolicy is enforced only if the CNI enforces it (k3s kube-router does; ADR 0027). To let OpenShell
sandboxes call the service too: `kubectl apply -f deploy/encoder-inference/k8s/networkpolicy-openshell-sandboxes.yaml`.

## B. OpenShell sandbox

### B1. Install the stable OpenShell CLI (v0.1.13, no sudo)

`install.sh` cannot install v0.1.13 on Linux (release notes), so install the archive by hand and verify its checksum.

```sh
V=v0.1.13; B=https://github.com/ai-openshell/openshell/releases/download/$V
d="$(mktemp -d)"; cd "$d"
curl -fsSLO $B/openshell-x86_64-unknown-linux-musl.tar.gz && curl -fsSLO $B/openshell-checksums-sha256.txt
grep ' openshell-x86_64-unknown-linux-musl.tar.gz$' openshell-checksums-sha256.txt | sha256sum -c -
tar xzf openshell-x86_64-unknown-linux-musl.tar.gz && install -m 0755 openshell ~/.local/bin/openshell
cd - >/dev/null; openshell --version          # openshell 0.1.13
```

Offline checks of the definitions (no gateway needed; both printed "Policy is valid" for the author):

```sh
openshell policy lint deploy/encoder-inference/openshell/policy-download.yaml
openshell policy lint deploy/encoder-inference/openshell/policy-runtime.yaml
```

### B2. Gateway on the cluster (already scripted)

```sh
just k8s-openshell       # Agent Sandbox v1.0.15 + chart oci://quay.io/ai-openshell/charts/openshell 0.1.13, namespace openshell
kubectl -n openshell port-forward svc/openshell 8080:8080 &
openshell gateway add https://127.0.0.1:8080 --local --name k8s
# `gateway add --local` rewrites the mTLS folder: copy the client bundle from the cluster (deploy/k8s/README.md)
m=~/.config/openshell/gateways/k8s/mtls; mkdir -p $m
for k in ca.crt tls.crt tls.key; do kubectl -n openshell get secret openshell-client-tls -o go-template="{{index .data \"$k\" | base64decode}}" > $m/$k; done
openshell status
```

The chart is documented for Kubernetes 1.33+ and an enforcing CNI. The dev-only `allowUnauthenticatedUsers=true`
of `just k8s-openshell` keeps the gateway cluster-internal; do not expose it.

### B3. Create the sandbox: download under the hub-only policy, then serve

```sh
openshell sandbox create --name encoder \
  --from agentink-encoder:0.1.0 \
  --policy deploy/encoder-inference/openshell/policy-download.yaml \
  --cpu 4 --memory 6Gi \
  --env ENCODER_CACHE_DIR=/sandbox/models \
  --env-from ENCODER_TOKEN \
  --detach --expose 8080 --expose-authorization-mode bearer-passthrough \
  -- sh -c 'python -m encoder_server.main download && exec env HF_HUB_OFFLINE=1 python -m uvicorn --factory encoder_server.main:create --host 127.0.0.1 --port 8080 --no-access-log'
openshell logs encoder -n 200            # watch the download; denied hosts show here
```

- `--cpu/--memory` become both request and limit on Kubernetes; reduce them on a small cluster
  (the service works with 2 CPUs and 3 GiB if `ENCODER_MAX_LOADED=1`, add `--env ENCODER_MAX_LOADED=1`).
- `--env-from ENCODER_TOKEN` copies the token from your shell without putting it on the command line.
- `bearer-passthrough` is required: by default OpenShell strips the `Authorization` header, so the
  server could not authenticate callers. Service routes skip gateway login, so the server's token is the only gate.
- If the log shows a denied Hub host that is not covered by `huggingface.co`, `*.huggingface.co`, `*.hf.co`,
  add exactly that host to `policy-download.yaml` and run
  `openshell policy set encoder --policy deploy/encoder-inference/openshell/policy-download.yaml --wait`.

When the log shows `Uvicorn running`, drop all egress (network rules are live; the other sections are identical):

```sh
openshell policy set encoder --policy deploy/encoder-inference/openshell/policy-runtime.yaml --wait
openshell policy get encoder --full | head -40      # no network_policies left
```

### B4. Verify with curl

```sh
openshell service list encoder                       # prints the URL (https://<hash>.<domain>/ or openshell.localhost)
URL=<printed url, no trailing slash>
curl -s $URL/healthz/ready
curl -s -H "Authorization: Bearer $ENCODER_TOKEN" -H 'Content-Type: application/json' $URL/v1/rerank \
  -d '{"model":"sdadas/polish-reranker-base-ranknet","query":"Jak dożyć 100 lat?","documents":["Trzeba zdrowo się odżywiać i uprawiać sport.","Zakupy potwierdzasz PINem."]}'
```

If the gateway requires a client certificate add `--cacert $m/ca.crt --cert $m/tls.crt --key $m/tls.key`.
Alternative without a URL: `openshell forward start 8080 encoder -d` then use `http://127.0.0.1:8080`.
To prove the runtime policy: `openshell sandbox exec --name encoder -- python -c "import urllib.request as u; u.urlopen('https://huggingface.co', timeout=5)"` must fail.

### B5. Optional provider for sandboxes that call the in-cluster service (Scout Lab)

Needs path A and the sandbox-ingress NetworkPolicy above. Edit `allowed_ips` in `provider-profile.yaml` to your Service CIDR
(`kubectl get svc kubernetes -o jsonpath='{.spec.clusterIP}'` shows the first address of it).

```sh
openshell profile lint -f deploy/encoder-inference/openshell/provider-profile.yaml       # needs a connected gateway
openshell profile import -f deploy/encoder-inference/openshell/provider-profile.yaml --global
openshell provider create --name agentink-encoder --type agentink-encoder --credential ENCODER_API_TOKEN="$ENCODER_TOKEN"
openshell sandbox provider attach <client-sandbox> agentink-encoder --wait
# inside the client sandbox, a NEW process:
curl -s -H "Authorization: Bearer $ENCODER_API_TOKEN" http://encoder-inference.agentink-inference.svc.cluster.local:8080/v1/models
```

`$ENCODER_API_TOKEN` there is a placeholder; the proxy swaps in the real token only for that host, port and `/v1/**`.
`--credential KEY=value` leaves the value in your shell history and the process table; prefer `--credential ENCODER_API_TOKEN`
with the variable exported. Not verified: whether the proxy accepts this plain-HTTP in-cluster endpoint or needs TLS in front of the service.

## Rollback and cleanup

```sh
# model change that went wrong: restore the previous SHA in models.lock.json, rebuild, import, then
kubectl -n agentink-inference rollout restart deploy/encoder-inference
# path A off (keeps the downloaded models and the token)
kubectl delete -k deploy/encoder-inference/k8s --selector=app.kubernetes.io/name=encoder-inference
# path A, everything including models, Secret and namespace
kubectl delete namespace agentink-inference
# path B
openshell service delete encoder 2>/dev/null; openshell sandbox delete encoder
# the provider and profile, if created
openshell sandbox provider detach <client-sandbox> agentink-encoder --wait; openshell provider delete agentink-encoder
# OpenShell itself (the owner wanted it only for this task)
kill %1 2>/dev/null; helm -n openshell uninstall openshell
kubectl delete -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.15/sandbox.yaml
rm -f ~/.local/bin/openshell; rm -rf ~/.config/openshell
shred -u "$XDG_RUNTIME_DIR/encoder.token" 2>/dev/null; docker rmi agentink-encoder:0.1.0
```

Check each `delete` flag with `--help` before relying on it; the OpenShell ones were not run.

## Smoke test without a cluster (opt-in, downloads one model)

```sh
ENCODER_SMOKE=1 deploy/encoder-inference/server/scripts/smoke.sh                       # sdadas reranker, about 0.5 GB
ENCODER_SMOKE=1 deploy/encoder-inference/server/scripts/smoke.sh Qwen/Qwen3-Reranker-0.6B
```

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `503 model_unavailable` | not downloaded (the server runs offline) or no read access to the volume; run the download again and read the pod log |
| `401` from a caller | wrong token, or `Authorization` stripped (path B needs `bearer-passthrough`) |
| pod `CrashLoopBackOff` with "configuration error" | missing or short token Secret (`encoder-token`, key `token`, at least 24 characters) |
| `OOMKilled` | two large models resident; set `ENCODER_MAX_LOADED=1` or raise the 6 GiB limit |
| Job pending, `Multi-Attach` | the RWO volume is mounted by the Deployment on another node; scale it to 0 first |
| sandbox pod `Pending` | `--cpu/--memory` larger than a node; lower them |
