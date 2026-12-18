"""Tests for the Python 3.14 + uv_build + Marimo + OpenShell Scout Lab template."""

from __future__ import annotations

import ast
from pathlib import Path

import orjson
import pytest

from scout_lab import (
    ResearchSpec,
    WaypointSummary,
    build_openshell_commands,
    render_marimo_notebook,
    render_openshell_policy,
    scaffold_research_lab,
)
from scout_lab.cli import main as cli_main


def test_openshell_policy_default_and_airgapped() -> None:
    policy = render_openshell_policy()
    assert "version: 1" in policy
    assert "filesystem_policy:" in policy
    assert "pypi_readonly:" in policy
    assert "github_readonly:" in policy
    assert "    - /dev/shm" in policy
    assert "    - /home/sandbox" in policy
    assert 'run_as_user: "1500"' in policy

    airgapped = render_openshell_policy(allow_pypi=False, allow_github=False, allow_arxiv=False)
    assert "network_policies: {}" in airgapped


def test_openshell_commands_quote_paths_and_forward_marimo(tmp_path: Path) -> None:
    lab_dir = tmp_path / "scout lab" / "exp 1"
    cmds = build_openshell_commands(
        sandbox_name="scout-tokenizer-01",
        workspace_dir=lab_dir,
        policy_path=lab_dir / "openshell-policy.yaml",
        marimo_port=2718,
    )
    assert cmds.marimo_url == "http://127.0.0.1:2718"
    assert cmds.image_tag == "agentink/scout-tokenizer-01:latest"
    assert f"docker build -t agentink/scout-tokenizer-01:latest '{lab_dir}'" == cmds.build_image_cmd
    assert (
        "openshell sandbox create --detach --name scout-tokenizer-01 "
        "--from agentink/scout-tokenizer-01:latest" in cmds.create_cmd
    )
    assert "--forward 2718 -- marimo edit --headless --host 0.0.0.0 --port 2718" in cmds.create_cmd
    assert cmds.forward_cmd == "openshell forward start 2718 scout-tokenizer-01"
    assert cmds.connect_cmd == "openshell sandbox connect scout-tokenizer-01"


def test_generated_marimo_notebook_is_valid_python() -> None:
    spec = ResearchSpec(
        expedition_id="01JTESTEXP001",
        topic="Tokenizer from scratch",
        objective="Compare BPE and Unigram",
        waypoints=(
            WaypointSummary(
                id="wp-1",
                title="Zakres",
                status="done",
                goal="Zdefiniuj pojęcia",
                note="Sprawdzono GPT-2 i SentencePiece",
                sources_count=4,
            ),
        ),
    )
    code = render_marimo_notebook(spec)
    tree = ast.parse(code)
    assert tree is not None
    assert "marimo.App" in code
    assert "Tokenizer from scratch" in code


def test_scaffold_research_lab_materializes_complete_workspace(tmp_path: Path) -> None:
    spec = ResearchSpec(
        expedition_id="01JTESTEXP002",
        topic="BPE in Python 3.14",
        objective="Benchmark byte-level merges",
        report_markdown="# Raport\n\n- Wynik 1\n",
    )
    cmds = scaffold_research_lab(tmp_path, spec)

    expected = [
        "pyproject.toml",
        "Dockerfile",
        "openshell-policy.yaml",
        "README.md",
        "report.md",
        "experiments/__init__.py",
        "experiments/py.typed",
        "notebooks/research_lab.py",
        "tests/test_smoke.py",
    ]
    for rel in expected:
        assert (tmp_path / rel).is_file(), f"missing {rel}"

    pyproject = (tmp_path / "pyproject.toml").read_text(encoding="utf-8")
    assert 'requires-python = ">=3.14"' in pyproject
    assert 'build-backend = "uv_build"' in pyproject
    assert 'requires = ["uv_build>=0.13.9,<0.15.0"]' in pyproject
    assert 'required-version = ">=0.13.9,<0.15.0"' in pyproject
    assert "marimo>=0.26.1,<0.27" in pyproject

    dockerfile = (tmp_path / "Dockerfile").read_text(encoding="utf-8")
    assert "FROM ghcr.io/astral-sh/uv:0.14.0 AS uv" in dockerfile
    assert "FROM python:3.14-slim-bookworm" in dockerfile
    assert "MARIMO_CELL_EXECUTOR_ALLOWLIST" in dockerfile

    assert cmds.sandbox_name.startswith("sc-bpe-in-py")
    assert len(cmds.sandbox_name) <= 19


def test_cli_init_json(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    out_dir = tmp_path / "lab"
    code = cli_main(
        [
            "init",
            "--dir",
            str(out_dir),
            "--expedition-id",
            "01JCLI001",
            "--topic",
            "Graph RAG",
            "--json",
        ]
    )
    assert code == 0
    assert (out_dir / "notebooks" / "research_lab.py").is_file()
    captured = capsys.readouterr()
    payload = orjson.loads(captured.out)
    assert payload["marimo_url"] == "http://127.0.0.1:2718"
    assert "openshell sandbox create" in payload["create_cmd"]
