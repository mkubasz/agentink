"""Workspace scaffolding for per-expedition Python 3.14 + uv_build + Marimo labs."""

from __future__ import annotations

from pathlib import Path

from scout_lab.models import OpenShellCommands, ResearchSpec
from scout_lab.notebook import render_marimo_notebook
from scout_lab.openshell import build_openshell_commands, render_openshell_policy


def render_pyproject_toml(package_name: str, topic: str) -> str:
    """Render a Python 3.14 + uv + uv_build pyproject.toml following aiwatcher conventions."""
    safe_pkg = package_name.replace("-", "_")
    safe_desc = topic.replace('"', "'").strip() or "Scout research implementation lab"
    return f'''[project]
name = "{package_name}"
version = "0.1.0"
description = "Scout Research Lab: {safe_desc}"
readme = "README.md"
requires-python = ">=3.14"
license = "MIT"
dependencies = [
  "marimo>=0.26.1,<0.27",
  "orjson>=3.13,<4",
  "pydantic>=2.14,<3",
  "structlog>=26.1,<27",
]

[dependency-groups]
dev = [
  "mypy>=2.4,<3",
  "pytest>=9.2,<10",
  "ruff>=0.17.5,<0.18",
]
data = [
  "matplotlib>=3.11,<4",
  "numpy>=2.5,<3",
  "polars>=2.1,<2.2",
]

[build-system]
requires = ["uv_build>=0.13.9,<0.15.0"]
build-backend = "uv_build"

[tool.uv]
required-version = ">=0.13.9,<0.15.0"
default-groups = ["dev"]

[tool.uv.build-backend]
module-name = "{safe_pkg}"
module-root = ""

[tool.marimo.experimental]
isolate_apps = true

[tool.marimo.runtime]
auto_instantiate = true

[tool.ruff]
target-version = "py314"
line-length = 100
extend-exclude = ["notebooks"]

[tool.ruff.lint]
select = ["E", "F", "I", "UP", "B", "C4", "SIM", "RUF", "ASYNC", "PTH", "BLE", "N", "S"]

[tool.ruff.lint.per-file-ignores]
"tests/*" = ["S101", "S104", "S105", "S106", "S603"]

[tool.mypy]
python_version = "3.14"
strict = true
files = ["{safe_pkg}", "tests"]

[tool.pytest.ini_options]
testpaths = ["tests"]
'''


def render_dockerfile(marimo_port: int = 2718) -> str:
    """Render an OpenShell-compatible Python 3.14 + uv + Marimo Dockerfile."""
    port = marimo_port if 1024 <= marimo_port <= 65535 else 2718
    cmd_line = (
        'CMD ["marimo", "edit", "--headless", "--host", "0.0.0.0", '
        f'"--port", "{port}", "--no-token", "/sandbox/notebooks/research_lab.py"]'
    )
    return f"""# AgentInk Scout Research Lab — Python 3.14 + uv + uv_build + Marimo + OpenShell
FROM ghcr.io/astral-sh/uv:0.14.0 AS uv
FROM python:3.14-slim-bookworm

COPY --from=uv /uv /uvx /bin/

WORKDIR /sandbox

ENV UV_LINK_MODE=copy \\
    UV_COMPILE_BYTECODE=1 \\
    UV_PYTHON_DOWNLOADS=never \\
    UV_NO_CACHE=1 \\
    UV_PROJECT_ENVIRONMENT=/app/.venv

COPY pyproject.toml README.md ./
COPY experiments ./experiments
RUN uv sync --no-dev

COPY . ./

ENV PATH="/app/.venv/bin:$PATH" \\
    HOME=/home/sandbox \\
    PYTHONDONTWRITEBYTECODE=1 \\
    OMP_NUM_THREADS=1 \\
    OPENBLAS_NUM_THREADS=1 \\
    MPLCONFIGDIR=/tmp/matplotlib

ENV MARIMO_CELL_EXECUTOR_ALLOWLIST="" \\
    MARIMO_CELL_EXECUTOR_DENYLIST="" \\
    MARIMO_KERNEL_LIFESPAN_ALLOWLIST="" \\
    MARIMO_KERNEL_LIFESPAN_DENYLIST="" \\
    MARIMO_SERVER_ASGI_MIDDLEWARE_ALLOWLIST="" \\
    MARIMO_SERVER_ASGI_MIDDLEWARE_DENYLIST="" \\
    MARIMO_SERVER_ASGI_LIFESPAN_ALLOWLIST="" \\
    MARIMO_SERVER_ASGI_LIFESPAN_DENYLIST="" \\
    MARIMO_CACHE_STORE_ALLOWLIST="" \\
    MARIMO_CACHE_STORE_DENYLIST=""

RUN groupadd -g 1500 sandbox && \\
    useradd -u 1500 -g 1500 -m -s /bin/bash sandbox && \\
    mkdir -p /sandbox/artifacts && \\
    chown -R 1500:1500 /sandbox /app

EXPOSE {port}
USER 1500:1500

{cmd_line}
"""


def scaffold_research_lab(target_dir: Path, spec: ResearchSpec) -> OpenShellCommands:
    """Materialize a Python 3.14 + uv_build + Marimo + OpenShell workspace at target_dir."""
    root = target_dir.resolve()
    (root / "experiments").mkdir(parents=True, exist_ok=True)
    (root / "notebooks").mkdir(parents=True, exist_ok=True)
    (root / "tests").mkdir(parents=True, exist_ok=True)

    sandbox_name = spec.resolved_sandbox_name()
    policy_path = root / "openshell-policy.yaml"

    (root / ".dockerignore").write_text(
        ".venv\n__pycache__\n*.pyc\n.pytest_cache\n.ruff_cache\n.mypy_cache\n",
        encoding="utf-8",
    )
    (root / "pyproject.toml").write_text(
        render_pyproject_toml("experiments", spec.topic), encoding="utf-8"
    )
    (root / "Dockerfile").write_text(render_dockerfile(spec.marimo_port), encoding="utf-8")
    policy_path.write_text(render_openshell_policy(), encoding="utf-8")
    (root / "experiments" / "__init__.py").write_text(
        '"""Research implementation modules for this Scout expedition."""\n',
        encoding="utf-8",
    )
    (root / "experiments" / "py.typed").write_text("", encoding="utf-8")
    (root / "notebooks" / "research_lab.py").write_text(
        render_marimo_notebook(spec), encoding="utf-8"
    )
    (root / "tests" / "test_smoke.py").write_text(
        "import experiments\n\n\ndef test_package_imports() -> None:\n"
        "    assert experiments.__doc__ is not None\n",
        encoding="utf-8",
    )
    (root / "README.md").write_text(
        f"# Scout Research Lab: {spec.topic}\n\n"
        f"- Expedition ID: `{spec.expedition_id}`\n"
        f"- Sandbox: `{sandbox_name}` (NVIDIA OpenShell + Python 3.14 + uv_build + Marimo)\n",
        encoding="utf-8",
    )

    if spec.report_markdown.strip():
        (root / "report.md").write_text(spec.report_markdown, encoding="utf-8")

    return build_openshell_commands(
        sandbox_name=sandbox_name,
        workspace_dir=root,
        policy_path=policy_path,
        marimo_port=spec.marimo_port,
    )
