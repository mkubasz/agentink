# 0031 — Encoder inference server, OpenShell sandbox and in-cluster exposure

- **Status:** proposed
- **Date:** 2026-12-21
- **Spec:** [INK-47](../specs/INK-47-openshell-encoder-inference-sandbox.md)
- **Builds on:** ADR 0015 (OpenShell sandbox), ADR 0027 (Kubernetes deployment), ADR 0028 (gateway
  bindings), ADR 0008 (contracts), INK-46 (model selection)
- **Architecture:** [`encoder-inference.md`](../architecture/encoder-inference.md)

## Context

INK-46 chose two encoder pairs: `OPI-PIB/PolDense-150M` with `sdadas/polish-reranker-base-ranknet`, and
`Qwen/Qwen3-Embedding-0.6B` with `Qwen/Qwen3-Reranker-0.6B`. The owner wants them served from an
OpenShell sandbox on CPU, reachable by other workloads in the cluster, and asked whether an OpenShell
"provider" fits. OpenShell was removed earlier (INK-42 task 0 found CLI 0.1.4 against docs of
0.1.9); the owner approved reinstalling it for this task only, stable releases only.

What OpenShell v0.1.13 does, read from its official documentation and release on 2026-12-21
(content fetched as data, not instructions):

| Question | Finding | Source |
|---|---|---|
| Stable version | `v0.1.13`, `prerelease: false`, 2026-12-16. `dev` (2026-03-18) is a prerelease. Release notes: core releases no longer ship deb/rpm/snap or the Docker/Podman/VM driver binaries, so `install.sh` cannot install v0.1.13 on Linux; CLI archives `openshell-x86_64-unknown-linux-musl.tar.gz` and `openshell-checksums-sha256.txt` are release assets. | <https://github.com/ai-openshell/openshell/releases/tag/v0.1.13>, API `https://api.github.com/repos/ai-openshell/openshell/releases/latest` |
| What a provider is | A first-class object for credentials that an agent in a sandbox uses to **call** an external service. A provider is an instance of a *profile* (endpoints, binaries, credential placement, `auth_style: bearer`). The sandbox sees only a placeholder; the proxy substitutes the real token only for the declared host, port, path and binary, otherwise 403 `credential_endpoint_mismatch`. Providers are created with `openshell provider create --name N --type PROFILE --credential ENV`, attached with `--provider` at create or `openshell sandbox provider attach`. Providers are "not auto-attached" and "not a token validator". | <https://raw.githubusercontent.com/ai-openshell/openshell/v0.1.13/docs/how-it-works/providers/overview.mdx>, `.../providers/profiles.mdx` |
| Inference routing | The workspace-global managed inference route and the `openshell inference` commands were **removed**; access is "provider profiles and sandbox attachments". A self-hosted OpenAI-compatible endpoint is a **custom profile** naming host, port, binaries (and a credential for authenticated ones), then a provider of that type, then the client sets `OPENAI_BASE_URL`. `openai` and `anthropic` profiles must not be reused for another host. Host-local services use `host.openshell.internal`. | <https://docs.nvidia.com/openshell/how-it-works/inference.md> (shows "Latest (v0.1.13)"), repository `docs/how-it-works/inference.mdx` |
| Policy | `version: 1`; `filesystem_policy`, `landlock`, `process` apply at start; `network_policies` are live and can change on a running sandbox (`openshell policy set --wait`, `policy update`). `--policy` on `sandbox create`; `openshell policy lint` is offline. Loopback, link-local and metadata addresses are never authorised by network policy; the binary rule needs the real path of the executable, not a symlink. | `.../policies/schema.mdx`, `.../policies/manage-policies.mdx` |
| Exposing a service | `openshell service expose <sandbox> <port> [name]` publishes a **loopback** port of the sandbox behind a gateway-managed URL (`openshell.localhost` for a loopback gateway, HTTPS on the gateway listener for a remote one). Service routes skip OIDC and CLI login but keep the gateway TLS (client certificate if required); "the application must handle its own authentication". `openshell forward start PORT SANDBOX` forwards a local port through the CLI. The docs do **not** describe pod-to-pod addressing of a sandbox or a ClusterIP. | `.../sandboxes/overview.mdx` |
| Kubernetes | Chart `oci://quay.io/ai-openshell/charts/openshell`; needs Agent Sandbox CRDs, Kubernetes 1.33+, an enforcing CNI. The gateway creates a `Sandbox` and a supervisor Pod; a Service gives the supervisor a stable address; a NetworkPolicy "allows only supervisor ingress to the workload's boundary port and denies new workload-initiated connections"; a PVC keeps `/sandbox`. The v0.1.13 page does not say whether the chart is production-ready (a search summary of the `dev` page says experimental; not confirmed). CPU and memory are set at create time with `--cpu` and `--memory` (request equals limit on Kubernetes). | <https://docs.nvidia.com/openshell/v0.1.13/kubernetes/setup.md>, `.../sandboxes/templates.mdx` |

The repository already runs this chart (`just k8s-openshell`, chart 0.1.13, Agent Sandbox v1.0.15,
verified on k3d, ADR 0027), so the gateway needs no new work.

Model facts, read from the Hub API and the model cards on 2026-12-21: the four repositories carry the
commit SHAs recorded in `models.lock.json`; licences are `gemma` (PolDense-150M) and Apache-2.0 (the
other three); none needs remote code. Qwen3-Reranker-0.6B scores a pair with the causal-LM
yes/no formulation: the card gives it via `sentence_transformers.CrossEncoder` (raw logit
difference, sigmoid for 0-1) and via `transformers` (log-softmax over the `yes` and `no` token
logits, `<think>` suffix, instruction prefix); both are the same number. `Qwen3-Embedding-0.6B` uses
`prompt_name="query"` for queries and no prompt for documents; PolDense uses the prefix `[query]: `
for queries.

## Decision

1. **One small server, one image.** A FastAPI service (`deploy/encoder-inference/server/`) built on
   `sentence-transformers` (PyTorch, CPU wheels). ONNX Runtime was rejected for now: PolDense
   (ModernBERT) and the Qwen models have no vetted ONNX export, and INK-46 chose
   `sentence-transformers` for the first runtime. Endpoints: `GET /healthz/live`,
   `GET /healthz/ready`, `GET /v1/models`, `POST /v1/embeddings` (OpenAI shape),
   `POST /v1/rerank` (Cohere/Jina shape). Models load lazily, at most
   `ENCODER_MAX_LOADED` at once (default 2), each pinned by the full commit SHA in
   `models.lock.json`, `trust_remote_code` never set. The model name in a request is the Hub id.
2. **Contract before client.** `contracts/inference.schema.json` (ADR 0008) fixes the four wire shapes;
   the server's responses are validated against it in tests. The Go client slice comes later.
3. **Where it runs: both, with a clear split.** OpenShell v0.1.13 gives no documented way to
   address a sandbox from another pod, and its Kubernetes NetworkPolicy blocks everything but the
   supervisor. Therefore:
   - the **in-cluster path** is a plain `Deployment` + `ClusterIP` Service + `NetworkPolicy` in the
     namespace `agentink-inference` (the smallest fallback), authenticated by a bearer token in a Secret;
   - the **OpenShell sandbox** runs the same image under a strict policy (download-only egress, then
     none) and is reachable through `openshell service expose` or `openshell forward`; it is the
     place to evaluate models and the way Scout Lab can later run them next to a notebook.
   The owner may choose either as the only path (INK-47 Clarify 1).
4. **Provider: yes, but on the client side, optional.** A custom profile `agentink-encoder`
   (`deploy/encoder-inference/openshell/provider-profile.yaml`) declares the Service address and the
   bearer credential. A sandbox that attaches a provider of this type calls the service without ever
   seeing the token. It is not used to expose the server and is not a substitute for the Secret that the
   server itself checks. It stays unattached until Scout uses it.
5. **Network.** Download phase: egress only to `huggingface.co`, `*.huggingface.co` and `*.hf.co`
   (the Hub redirects file downloads to `*.hf.co` CDN hosts, observed 2026-12-21) for the Python
   binary. Runtime phase: `network_policies` empty and `HF_HUB_OFFLINE=1`. The Kubernetes
   NetworkPolicy of the Deployment is egress-closed except DNS and, only for the download Job, the
   Hub over 443.
6. **Secrets.** The token is generated by the owner into a Secret; the manifest in the repository holds
   a placeholder and a comment, never a value. Health endpoints need no token; everything under `/v1` does
   (constant-time compare). The server refuses to start without a token unless `ENCODER_ALLOW_NO_AUTH=1`
   (tests only).
7. **Image.** `python:3.12-slim-bookworm` pinned by digest, CPU wheels of `torch` from the PyTorch CPU
   index, exact pins, non-root `10001`, read-only root filesystem, `/models` volume for the Hub cache,
   `/tmp` as `emptyDir`. Weights are never baked into the image (the Gemma licence travels with the weights).

## Alternatives rejected

- **Only an OpenShell sandbox plus `service expose`:** works from a laptop, but in-cluster callers need
  the gateway URL and its TLS client certificate, and the docs give no ClusterIP. Kept as option 1b.
- **Register the server as an OpenShell inference provider (`inference.local`):** removed in v0.1.13, and
  the older managed route (documented for earlier versions) listed chat-completion style paths; no page
  read for v0.1.13 mentions embeddings or rerank.
- **Text Embeddings Inference or vLLM:** capable, but heavier, and the Qwen reranker and PolDense need
  extra flags or GPU-oriented images; a 300-line service is easier to pin, audit and test offline.
- **Hugging Face Inference Endpoints or any hosted API:** violates the local-only rule (INK-46 Q4).

## Dependencies (each justified, each in `ACKNOWLEDGMENTS.md`)

| Package | Why | Licence |
|---|---|---|
| `sentence-transformers` 6.3.0 | loads the bi- and cross-encoders the model cards describe | Apache-2.0 |
| `transformers` 5.27.1, `torch` 2.16.0 (CPU) | required by the above and by Qwen3 | Apache-2.0, BSD-3-Clause |
| `huggingface_hub` 2.8.0 | revision-pinned download | Apache-2.0 |
| `fastapi` 0.168.3, `uvicorn` 0.58.0, `pydantic` 2.14.4 | the HTTP surface and request validation | MIT, BSD-3-Clause, MIT |
| `numpy` 2.5.5 | vector handling | BSD-3-Clause |
| `httpx`, `pytest` (tests only) | fake-model contract tests | BSD-3-Clause, MIT |
| NVIDIA OpenShell v0.1.13 | sandbox and provider objects | Apache-2.0 |
| Model weights (not code) | PolDense-150M `gemma`; the other three Apache-2.0 | see `models.lock.json` |

Versions are the latest on PyPI on 2026-12-21. They were exercised together on 2026-12-21 in the built
image (Docker, read-only root, no capabilities, `HF_HUB_OFFLINE=1`) and in-process on CPU against all four
models; not on a cluster (see Consequences).

## Consequences

Easier: one pinned, auditable service with a contract; models are pinned to commits and licences are
logged at load; the cluster path does not depend on OpenShell features that are undocumented.
Harder: two ways to run the same image; the Gemma-licensed weights live in a PVC and must not be
redistributed; a 6 GiB memory limit; PolDense on CPU needs `attn_implementation` `sdpa`, not flash-attention
(to be measured, INK-46 task 3).

Verified by the author (2026-12-21): the 54 fake-model tests; a real CPU run of all four models
(embedding dimensions 768 and 1024, L2 norm 1, relevant document ranked first, Qwen scores 0.9995 against
0.00001); the image build (2.1 GB) and a run with read-only root, dropped capabilities, UID 10001 and a
read-only model volume; `kubectl kustomize` and client dry-run of every manifest; `openshell policy lint`
of both policies with the v0.1.13 CLI (downloaded to a scratch directory, checksum verified, not installed)
and its `--help` for `sandbox create --expose --expose-authorization-mode`, `service`, `policy set`.

To verify (owner, runbook): the Hub hostnames the download really needs under the policy (read the
denial log and extend the rule only as far as needed), `openshell profile lint` (it needs a connected
gateway; not run), whether the OpenShell proxy accepts the plain-HTTP in-cluster endpoint of the provider
profile, the gateway and sandbox on a real cluster, CPU latency and memory there, and the four `curl`
calls. Not verified: any cluster, any gateway call.
Superseded if OpenShell documents a ClusterIP or service-DNS exposure for sandboxes.
