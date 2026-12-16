"""OpenShell policy YAML renderer and CLI command builder."""

from __future__ import annotations

import shlex
from pathlib import Path

from scout_lab.models import OpenShellCommands


def render_openshell_policy(
    *,
    allow_pypi: bool = True,
    allow_github: bool = True,
    allow_arxiv: bool = False,
) -> str:
    """Render an NVIDIA OpenShell v1 declarative security policy YAML."""
    lines = [
        "# NVIDIA OpenShell declarative security policy for AgentInk Scout Research Lab.",
        "# Docs: https://github.com/ai-openshell/openshell",
        "version: 1",
        "",
        "filesystem_policy:",
        "  include_workdir: false",
        "  read_only:",
        "    - /usr",
        "    - /lib",
        "    - /lib64",
        "    - /etc",
        "    - /app",
        "  read_write:",
        "    - /sandbox",
        "    - /home/sandbox",
        "    - /tmp",
        "    - /dev/shm",
        "",
        "process:",
        '  run_as_user: "1500"',
        '  run_as_group: "1500"',
        "",
        "landlock:",
        "  compatibility: best_effort",
        "",
    ]

    if not (allow_pypi or allow_github or allow_arxiv):
        lines.append("network_policies: {}")
        return "\n".join(lines) + "\n"

    lines.append("network_policies:")
    if allow_pypi:
        lines.extend(
            [
                "  pypi_readonly:",
                "    name: pypi_readonly",
                "    endpoints:",
                "      - host: pypi.org",
                "        port: 443",
                "        protocol: rest",
                "        enforcement: enforce",
                "        access: read-only",
                "      - host: files.pythonhosted.org",
                "        port: 443",
                "        protocol: rest",
                "        enforcement: enforce",
                "        access: read-only",
                "    binaries:",
                "      - path: /bin/uv",
                "      - path: /app/.venv/bin/python",
            ]
        )
    if allow_github:
        lines.extend(
            [
                "  github_readonly:",
                "    name: github_readonly",
                "    endpoints:",
                "      - host: api.github.com",
                "        port: 443",
                "        protocol: rest",
                "        enforcement: enforce",
                "        access: read-only",
                "    binaries:",
                "      - path: /app/.venv/bin/python",
                "      - path: /usr/bin/curl",
            ]
        )
    if allow_arxiv:
        lines.extend(
            [
                "  arxiv_readonly:",
                "    name: arxiv_readonly",
                "    endpoints:",
                "      - host: export.arxiv.org",
                "        port: 443",
                "        protocol: rest",
                "        enforcement: enforce",
                "        access: read-only",
                "    binaries:",
                "      - path: /app/.venv/bin/python",
            ]
        )

    return "\n".join(lines) + "\n"


def build_openshell_commands(
    *,
    sandbox_name: str,
    workspace_dir: Path,
    policy_path: Path,
    marimo_port: int = 2718,
    notebook_rel: str = "notebooks/research_lab.py",
) -> OpenShellCommands:
    """Build copy-ready NVIDIA OpenShell CLI commands for an interactive Marimo lab."""
    port = marimo_port if 1024 <= marimo_port <= 65535 else 2718
    image_tag = f"agentink/{sandbox_name}:latest"
    q_name = shlex.quote(sandbox_name)
    q_img = shlex.quote(image_tag)
    q_dir = shlex.quote(str(workspace_dir))
    q_policy = shlex.quote(str(policy_path))
    q_nb = shlex.quote(f"/sandbox/{notebook_rel.lstrip('/')}")

    build_image_cmd = f"docker build -t {q_img} {q_dir}"
    marimo_inner = f"marimo edit --headless --host 0.0.0.0 --port {port} --no-token {q_nb}"
    create_cmd = (
        f"{build_image_cmd} && openshell sandbox create --detach --name {q_name} --from {q_img} "
        f"--policy {q_policy} --forward {port} -- {marimo_inner}"
    )

    return OpenShellCommands(
        sandbox_name=sandbox_name,
        image_tag=image_tag,
        marimo_port=port,
        marimo_url=f"http://127.0.0.1:{port}",
        policy_lint_cmd=f"openshell policy lint {q_policy}",
        build_image_cmd=build_image_cmd,
        create_cmd=create_cmd,
        marimo_cmd=marimo_inner,
        forward_cmd=f"openshell forward start {port} {q_name}",
        connect_cmd=f"openshell sandbox connect {q_name}",
        logs_cmd=f"openshell logs {q_name} --since 5m --source sandbox",
    )
