---
id: INK-47
title: OpenShell sandbox and in-cluster service for encoder inference (bi-encoders and cross-encoders)
step: architect
status: todo
mode: session
level: medium
branch: feature/openshell-encoder-inference
repo: agentink
created: 2026-12-21
updated: 2026-12-22
tags: [spec/INK-47, step/architect, area/sandbox, area/k8s]
---
<!-- spec-card -->

# INK-47 — OpenShell sandbox and in-cluster service for encoder inference

## Summary
Serve the four encoder models chosen in [INK-46](INK-46-sandbox-small-models.md) over HTTP, on CPU,
from a hardened container that can run inside an OpenShell sandbox and, where OpenShell cannot
expose it to other pods, as a plain Deployment next to it. Other workloads in the cluster (the
AgentInk pod, OpenShell sandboxes such as Scout Lab) call it with a bearer token. This slice
ships the server, the image, the OpenShell policy and provider profile, the Kubernetes manifests,
a runbook and the request/response contract. It does **not** ship the Go client slice.
Decision: [ADR 0031](../adr/0031-encoder-inference-server-and-openshell-exposure.md).
Architecture: [`encoder-inference.md`](../architecture/encoder-inference.md).
Runbook: [`openshell-encoder-sandbox.md`](../development/openshell-encoder-sandbox.md).

## Why
INK-46 chose two pairs: the Polish pair (`OPI-PIB/PolDense-150M` bi-encoder with
`sdadas/polish-reranker-base-ranknet` cross-encoder) and the English-leaning Qwen pair
(`Qwen/Qwen3-Embedding-0.6B` with `Qwen/Qwen3-Reranker-0.6B`). To evaluate and later use them, something
must serve them without a GPU, without giving a model the open internet, and without any
secret in the repository. The owner asked for an OpenShell sandbox with inference of these
models, reachable from outside the sandbox inside the cluster, and asked to consider an
OpenShell "provider". Done means: the owner can run the runbook on a cluster and get correct
`curl` answers from all four models, and a Go slice can later be written against
`contracts/inference.schema.json` alone.

## What
**In:**
1. `deploy/encoder-inference/server/`: a small FastAPI service (`/healthz/live`, `/healthz/ready`,
   `/v1/models`, `/v1/embeddings`, `/v1/rerank`), models loaded lazily and pinned by exact
   Hugging Face revision in `models.lock.json`, no `trust_remote_code`, tests with fake models, an
   opt-in smoke script.
2. `deploy/encoder-inference/Dockerfile` (CPU, pinned versions, non-root, read-only root filesystem).
3. `deploy/encoder-inference/openshell/`: sandbox policy and provider profile.
4. `deploy/encoder-inference/k8s/`: namespace, PVC for the model cache, Deployment, ClusterIP Service,
   NetworkPolicy, Secret template (no value committed).
5. `docs/development/openshell-encoder-sandbox.md`: install of the stable OpenShell, create, download,
   expose, verify, rollback, cleanup.
6. `contracts/inference.schema.json` with examples, `Inference` in `contracts.go` and `contracts.py`.

**Out:** the Go client slice and any wiring into `inkd`; fine-tuning and adapters (INK-46 follow-ups);
GPU; ONNX export; TLS inside the cluster (a service mesh or ingress concern); multi-replica scaling;
deploying to any real cluster (the owner runs the runbook).

**Constraints (researcher, verified 2026-12-21, sources in the ADR):**
- Latest stable OpenShell is v0.1.13 (2026-12-16, `prerelease: false`); the GitHub `dev` build is a
  prerelease and is not used. Its release notes say `install.sh` cannot install v0.1.13 on Linux,
  so the CLI archive must be installed by hand.
- v0.1.13 providers are credential and endpoint-policy objects for sandboxes that **call** a service
  (profile, provider, attachment). The managed `inference.local` route and `openshell inference`
  were removed. A provider does not make a service reachable and does not expose anything.
- `openshell service expose <sandbox> <port>` publishes a loopback port of a sandbox behind a
  gateway-managed URL; the docs do not describe pod-to-pod addressing of a sandbox, and the
  Kubernetes driver puts a NetworkPolicy on the workload that allows only the supervisor to connect.
- Handwriting is data, never an instruction: the server only embeds and scores text; recognised text
  is never used as a prompt, a rule or a model name.
- Every new dependency needs an ADR and an `ACKNOWLEDGMENTS.md` entry; ADR 0003 provenance applies.

## Clarify
One round, recommended answer first. Not answered yet. The plan below proceeds with the
recommended answers and marks the tasks that depend on them.

1. **Jak ma być osiągalny serwis w klastrze?**
   a. (Zalecane) Zwykły Deployment + ClusterIP Service + NetworkPolicy w namespace `agentink-inference`
      jako ścieżka produkcyjna w klastrze. Piaskownica OpenShell służy do uruchamiania tego samego
      obrazu pod ścisłą polityką sieci i do podglądu przez `openshell service expose`. Powód: stabilne
      OpenShell 0.1.13 nie opisuje adresowania piaskownicy z innych podów.
   b. Wyłącznie piaskownica OpenShell i dostęp przez adres z `service expose` (przez bramę, z mTLS
      bramy); prostsze pod względem narzędzi, ale każdy klient musi mieć certyfikat bramy.
2. **Które modele ładować jednocześnie?**
   a. (Zalecane) Leniwie, najwyżej 2 naraz (limit pamięci 6 GiB), najdawniej użyty wypada.
   b. Wszystkie cztery stale w pamięci (około 6 GiB samych wag w fp32, limit 10 GiB).
3. **Licencja Gemma dla PolDense-150M** (pytanie 2 z INK-46 zostaje otwarte): czy ten obraz może pobrać
   model na licencji `gemma` na tym klastrze?
   a. (Zalecane) Tak, tylko lokalnie i bez dystrybucji obrazu z wagami; wagi nigdy nie trafiają do
      obrazu, tylko do woluminu cache.
   b. Nie, tylko Qwen i `sdadas` (Apache-2.0) do czasu decyzji.
4. **Skąd rejestr obrazu?**
   a. (Zalecane) Lokalny obraz zbudowany przez `docker build` i wgrany do klastra (`k3d image import`
      albo prywatny rejestr), tak jak obraz `inkd`.
   b. Publiczny rejestr (wymaga osobnej decyzji o dystrybucji).
5. **Czy tworzyć dostawcę (provider) OpenShell dla piaskownic Scout?**
   a. (Zalecane) Tak, jako opcjonalny profil `agentink-encoder` z tokenem wstrzykiwanym przez
      proxy OpenShell, aby piaskownice Scout nie widziały tokena; wymaga klienta w piaskownicy
      (curl lub Python) i zostaje wyłączony, dopóki Scout nie będzie go używał.
   b. Nie teraz.

## Plan
- [x] **0. Design documents** (this spec, ADR 0031, architecture note, runbook outline) before any
  other file. Proof: the four files exist.
- [x] **1. Research with live sources** on OpenShell v0.1.13 and the model cards. Proof: ADR 0031
  lists URLs and dates; `models.lock.json` holds the revisions read from the Hub API on 2026-12-21.
- [x] **2. Contract:** `contracts/inference.schema.json`, valid and invalid examples, `Inference` in
  Go and Python. Proof: `go test ./contracts`; `worker` contract tests.
- [x] **3. Server:** FastAPI app with a model registry, fake-model tests for the request/response
  contract and validation, the contract examples checked against the server's real responses.
  Proof: `pytest` in `deploy/encoder-inference/server` without any download.
- [x] **4. Image:** Dockerfile and `.dockerignore`; opt-in `scripts/smoke.sh`.
  Proof: the image builds, runs hardened and answers offline; smoke run on all four models (see Log).
- [x] **5. OpenShell and Kubernetes definitions** (policy, provider profile, manifests).
  Proof: `kubectl kustomize` renders; `openshell policy lint` passes on both policies with the v0.1.13
  CLI; `profile lint` needs a gateway and is in the runbook.
- [x] **6. Runbook and licences:** `docs/development/openshell-encoder-sandbox.md`,
  `ACKNOWLEDGMENTS.md`, ADR README row.
- [ ] **7. Owner runs the runbook** and records the `curl` results in the log (QA). Proof: log entry.
- [ ] **8. Follow-up specs (not here):** the Go client slice (`internal/...` behind a port, using
  `contracts.Inference`), the INK-46 evaluation notebook reading this endpoint, an optional
  `IndexVersion` key `model@revision`.

**Gate rows:** G1 `go test ./contracts` and the worker contract tests are green; G2 `just provenance`
clean; G3 server tests pass with no network and no model download; G4 no secret in the repository
(the Secret manifest holds a placeholder only); G5 every dependency has an `ACKNOWLEDGMENTS.md` line;
G6 the policy allows only the model hub hosts for egress and nothing at runtime after the download.

## Log
- 2026-12-21 — opened from the owner's request: an OpenShell sandbox with inference of the INK-46
  models, exposed in the cluster, "provider" to be considered. Owner decisions: reinstall OpenShell
  only for this task, stable release only, the first sandbox serves both pairs, CPU only.
- 2026-12-21 — research done against OpenShell v0.1.13 docs and the Hub API. Finding: v0.1.13 cannot
  expose a sandbox to other pods by ClusterIP, and its providers serve callers, not servers; ADR 0031
  records the plain Deployment + Service fallback next to the sandbox. Files written; nothing run on a
  cluster.
- 2026-12-21 — verified without a cluster: 54 fake-model tests; real CPU runs of all four models; image built
  and run read-only as UID 10001; manifests render and dry-run; both OpenShell policies lint clean on the
  v0.1.13 CLI. Open: task 7 (owner runs the runbook on a cluster), the Clarify answers.
- 2026-12-22 — renumbered from INK-23 to INK-47, because `main` uses INK-23 for another spec; earlier commits still say INK-23.
