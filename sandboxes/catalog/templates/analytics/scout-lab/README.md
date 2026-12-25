# AgentInk Scout Research Lab (`scout-lab`)

Python **3.14** + **uv** + **uv_build** + interactive **marimo** research sandbox template isolated with **NVIDIA OpenShell** (`https://github.com/ai-openshell/openshell`).

For the `agentinkd`-managed, per-expedition workflow, see the [Scout Lab sandbox lifecycle](../docs/research/scout-sandbox-lifecycle.md).

## Local development

```bash
uv sync --project sandboxes/catalog/templates/analytics/scout-lab
uv run --project sandboxes/catalog/templates/analytics/scout-lab pytest
uv run --project sandboxes/catalog/templates/analytics/scout-lab ruff check sandboxes/catalog/templates/analytics/scout-lab
uv run --project sandboxes/catalog/templates/analytics/scout-lab mypy
```

## Run inside OpenShell sandbox

```bash
openshell policy lint sandboxes/catalog/templates/analytics/scout-lab/openshell-policy.yaml
docker build -t agentink/scout-lab:latest ./sandboxes/catalog/templates/analytics/scout-lab
openshell sandbox create \
  --detach \
  --name scout-lab \
  --from agentink/scout-lab:latest \
  --policy ./sandboxes/catalog/templates/analytics/scout-lab/openshell-policy.yaml \
  --forward 2718 -- \
  marimo edit --headless --host 0.0.0.0 --port 2718 --no-token /sandbox/notebooks/research_lab.py
```

Open the interactive notebook at `http://127.0.0.1:2718`.
