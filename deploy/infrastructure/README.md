# Infrastructure

This directory contains service definitions for local and system installations.
The scripts that build, install, and start AgentInk remain in
[`deploy/`](../README.md).

| File | Purpose |
| --- | --- |
| [`agentinkd.service`](agentinkd.service) | Systemd unit for the system-wide hub. Installed by [`deploy/install-systemd.sh`](../install-systemd.sh). |
| [`compose.sonar.yml`](compose.sonar.yml) | Optional local SonarQube server and scanner. Use `just sonar-up`, `just sonar-scan`, and `just sonar-down` from the repository root. See the [Go quality guide](../../docs/development/go-quality.md#optional-sonarqube-community). |

The Scout Lab Dockerfile and OpenShell policy stay in
[`sandboxes/templates/analytics/scout-lab/`](../../sandboxes/templates/analytics/scout-lab/README.md), their build context.
