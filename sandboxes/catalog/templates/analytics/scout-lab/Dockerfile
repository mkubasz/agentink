# AgentInk Scout Research Lab — Python 3.14 + uv + uv_build + Marimo + OpenShell
# Modeled after aiwatcher's Python 3.14 marimo notebook runtime.
# Launch inside an NVIDIA OpenShell sandbox:
#   docker build -t agentink/scout-lab:latest ./sandboxes/catalog/templates/analytics/scout-lab
#   openshell sandbox create --name scout-lab --from agentink/scout-lab:latest \
#     --policy ./sandboxes/catalog/templates/analytics/scout-lab/openshell-policy.yaml --forward 2718 -- \
#     marimo edit --headless --host 0.0.0.0 --port 2718 --no-token /sandbox/notebooks/research_lab.py
FROM ghcr.io/astral-sh/uv:0.14.0 AS uv
FROM python:3.14-slim-bookworm

COPY --from=uv /uv /uvx /bin/

WORKDIR /sandbox

ENV UV_LINK_MODE=copy \
    UV_COMPILE_BYTECODE=1 \
    UV_PYTHON_DOWNLOADS=never \
    UV_NO_CACHE=1 \
    UV_PROJECT_ENVIRONMENT=/app/.venv

COPY pyproject.toml README.md ./
COPY scout_lab ./scout_lab
RUN uv sync --no-dev

COPY notebooks ./notebooks
COPY openshell-policy.yaml ./openshell-policy.yaml

ENV PATH="/app/.venv/bin:$PATH" \
    HOME=/home/sandbox \
    PYTHONDONTWRITEBYTECODE=1 \
    OMP_NUM_THREADS=1 \
    OPENBLAS_NUM_THREADS=1 \
    MPLCONFIGDIR=/tmp/matplotlib

# Hardening from aiwatcher's marimo runtime: disable third-party plugin auto-discovery
# inside the sandbox kernel/server so installed experiment packages cannot hook startup.
ENV MARIMO_CELL_EXECUTOR_ALLOWLIST="" \
    MARIMO_CELL_EXECUTOR_DENYLIST="" \
    MARIMO_KERNEL_LIFESPAN_ALLOWLIST="" \
    MARIMO_KERNEL_LIFESPAN_DENYLIST="" \
    MARIMO_SERVER_ASGI_MIDDLEWARE_ALLOWLIST="" \
    MARIMO_SERVER_ASGI_MIDDLEWARE_DENYLIST="" \
    MARIMO_SERVER_ASGI_LIFESPAN_ALLOWLIST="" \
    MARIMO_SERVER_ASGI_LIFESPAN_DENYLIST="" \
    MARIMO_CACHE_STORE_ALLOWLIST="" \
    MARIMO_CACHE_STORE_DENYLIST=""

RUN groupadd -g 1500 sandbox && \
    useradd -u 1500 -g 1500 -m -s /bin/bash sandbox && \
    mkdir -p /sandbox/experiments /sandbox/artifacts && \
    chown -R 1500:1500 /sandbox /app

EXPOSE 2718
USER 1500:1500

CMD ["marimo", "edit", "--headless", "--host", "0.0.0.0", "--port", "2718", "--no-token", "--watch", "--skip-update-check", "/sandbox/notebooks/research_lab.py"]
