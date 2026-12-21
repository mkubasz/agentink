# Encoder inference service

Spec: [INK-23](../specs/INK-23-openshell-encoder-inference-sandbox.md). Decision:
[ADR 0031](../adr/0031-encoder-inference-server-and-openshell-exposure.md). Models:
[INK-22](../specs/INK-22-sandbox-small-models.md). Runbook:
[`openshell-encoder-sandbox.md`](../development/openshell-encoder-sandbox.md).

## Purpose

A CPU-only HTTP service that turns text into vectors (bi-encoders) and scores query-document
pairs (cross-encoders) for four pinned Hub models. It is infrastructure, not a bounded context:
no `internal/` code changes. A later Go slice calls it through a port and the contract
`contracts/inference.schema.json` (ADR 0008).

## Components and boundaries

```
 AgentInk pod (ns agentink)            OpenShell sandbox (Scout Lab, optional)
   label agentink.io/client=true          attached provider "agentink-encoder"
          |                                        | proxy injects the bearer token
          | Bearer token (Secret)                  |
          v                                        v
   Service encoder-inference.agentink-inference.svc:8080  (ClusterIP)
          |  NetworkPolicy: ingress only from ns agentink, pods labelled as clients
          v
   Deployment encoder-inference  (1 replica, non-root, read-only rootfs)
     FastAPI app -> ModelRegistry (lazy, LRU, max 2 loaded) -> sentence-transformers (CPU)
          |  HF_HUB_OFFLINE=1 at runtime
          v
   PVC encoder-models (Hub cache, filled once by the download Job)

   Same image under OpenShell: sandbox "encoder", policy-download.yaml for the one-time download,
   then policy-runtime.yaml (no network rules); `openshell service expose encoder 8080`.
```

| Part | Responsibility | Does not do |
|---|---|---|
| `server/encoder_server/app.py` | HTTP surface, validation, auth, error shape | load models itself |
| `server/encoder_server/registry.py` | lock file, lazy load, LRU eviction, per-model lock | network access beyond the pinned Hub download |
| `server/encoder_server/backends.py` | the only importer of `sentence_transformers` and `torch` | HTTP |
| `models.lock.json` | model id, commit SHA, licence, kind, prefixes, score activation | secrets |
| `openshell/*.yaml` | sandbox policy (download, runtime) and the optional provider profile | expose anything |
| `k8s/*.yaml` | namespace, PVC, Deployment, Service, NetworkPolicy, download Job, Secret template | contain a token |

## Contract (summary; the schema is authoritative)

- `POST /v1/embeddings` `{model, input: string | string[], input_type?: "query"|"document",
  encoding_format?: "float"}` returns `{object:"list", data:[{object:"embedding", index,
  embedding:number[]}], model, usage:{prompt_tokens,total_tokens}}`. Embeddings are L2-normalised.
  `input_type` is an extension: PolDense prefixes `[query]: `, Qwen3-Embedding uses its `query` prompt.
- `POST /v1/rerank` `{model, query, documents: string[], top_n?, return_documents?}` returns
  `{model, results:[{index, relevance_score, document?}], usage}` sorted by score, descending.
  The Polish reranker returns raw logits; Qwen3-Reranker returns a 0-1 probability.
- `GET /v1/models`, `GET /healthz/live` (process up), `GET /healthz/ready` (lock file valid, cache
  volume readable; it never loads a model, so a cold start is ready at once).
- Errors use the OpenAI shape `{"error":{"message","type","code"}}`: 400 invalid body or wrong model
  kind, 401 missing or bad token, 404 unknown model, 413 payload over the limits, 503 model cannot be
  loaded (for example, not downloaded under `HF_HUB_OFFLINE=1`).

## Security

- Handwriting is data: the service embeds and scores text and never interprets it; model ids come only
  from the lock file; unknown ids are 404.
- No `trust_remote_code`; revisions are 40-character SHAs; loading logs the licence.
- Bearer token compared in constant time; `/v1/*` only. Logs carry the route pattern and status,
  never bodies, queries or tokens.
- Egress: download phase to `huggingface.co`, `*.huggingface.co`, `*.hf.co` only; runtime none.
- Limits: at most 64 texts per embeddings call, 256 documents per rerank call, 32 000 characters per
  text, 1 MiB body; truncation to the model's `max_seq_length` (512 for the Polish reranker).
- Pod Security `restricted` compatible: non-root, no privilege escalation, capabilities dropped,
  seccomp `RuntimeDefault`, read-only root filesystem.

## Failure and rollback

A model that fails to load returns 503 for that model only. Rollback is `kubectl delete -k` (cache PVC
kept unless `--wait` cleanup in the runbook is run) or `openshell sandbox delete encoder`.
Changing a model means changing its SHA in `models.lock.json` and rebuilding; vectors carry
`model@revision` in the later index versioning (INK-22 follow-up) so an old index is never mixed with a new model.

## Open

OpenShell v0.1.13 documents no ClusterIP or service-DNS addressing for a sandbox; if a later stable
release does, the Deployment path can become optional (ADR 0031 Consequences).
