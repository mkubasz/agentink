---
status: proposed
date: 2026-12-24
---

# 0046 — `agentink-web` is the Kubernetes-only web application; the local web package goes

> **Amended by [ADR 0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md) (2026-12-27):** there is no
> browser edition any more. The Kubernetes hub serves the API only; its clients are the desktop and tablet
> applications, and the WebGPU gate below is moot.

## Context
ADR 0045 named four UI editions. The name `agentink-web` was already taken by a local Linux package
(DEB, AppImage, curl archive) that ran `agentinkd` as a systemd service on one machine, so the name
described a deployment on a single host, not a web application. The owner's intent is different:
`agentink-web` is the application that runs only in a Kubernetes cluster (ADR 0027, INK-40), and the
client is a browser that must support WebGPU.

## Decision
- **`agentink-web`** names the web application: `agentinkd` and its panel running as the cluster
  workload (`deploy/k8s`), used through a browser. It is not installed on a workstation.
- The browser must support **WebGPU** (`navigator.gpu`). A browser without it is unsupported; the
  panel will say so instead of degrading silently. The capability check applies to this edition only,
  because the desktop WebViews (WebKitGTK) do not offer WebGPU. It needs a cluster-mode switch in the
  hub and is tracked as a follow-up under INK-40, not built here.
- The **local web package is removed**: no `agentink-web` DEB, AppImage or curl archive, no
  `agentink-web-cli`, no `agentinkd.service` user or system unit shipped by the installers, no
  `agentink.env` template. The Linux installers build the Tauri edition only (`agentink-tauri` DEB,
  AppImage, archive, Arch package). Desktop editions embed the hub and never need a service.
- A single-machine daemon stays possible for operators through `deploy/install-systemd.sh` and the
  container image; it is a deployment of `agentinkd`, not a separate edition.
- Clean cut as in ADRs 0044 and 0045: no migration of data or units. Whoever installed the old
  `agentink-web` package removes it with the package manager.

Alternatives considered: rename the local package (keeps a fifth thing to build and document for no
owner-stated need); keep both under one name (the name would mean two deployments with different
requirements, only one of which needs WebGPU).

## Consequences
- Installers, README, `docs/architecture/installers.md` and ADR 0042 lose the web edition.
  ADR 0042 is amended.
- `agentink-web` data directories and the `agentink-web.service` unit-name migration in the installers
  disappear with the package.
- The Kubernetes manifests and image are unchanged; INK-40 owns the WebGPU gate and the cluster-mode
  switch.
