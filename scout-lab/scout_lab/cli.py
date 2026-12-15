"""CLI entrypoint for AgentInk Scout Research Lab."""

from __future__ import annotations

import argparse
import sys
from dataclasses import asdict
from pathlib import Path

import orjson

from scout_lab.models import ResearchSpec
from scout_lab.openshell import render_openshell_policy
from scout_lab.scaffold import scaffold_research_lab


def build_parser() -> argparse.ArgumentParser:
    """Construct the scout-lab CLI argument parser."""
    parser = argparse.ArgumentParser(
        prog="scout-lab",
        description="Scaffold and inspect OpenShell + Python 3.14 + Marimo research sandboxes.",
    )
    sub = parser.add_subparsers(dest="command", required=True)

    init_cmd = sub.add_parser("init", help="Scaffold a new research lab workspace.")
    init_cmd.add_argument("--dir", type=Path, required=True, help="Target workspace directory.")
    init_cmd.add_argument("--expedition-id", required=True, help="Scout expedition ID.")
    init_cmd.add_argument("--topic", required=True, help="Research topic.")
    init_cmd.add_argument("--objective", default="", help="Optional research objective.")
    init_cmd.add_argument("--port", type=int, default=2718, help="Marimo port (default: 2718).")
    init_cmd.add_argument("--json", action="store_true", help="Print JSON output.")

    policy_cmd = sub.add_parser("policy", help="Print an OpenShell v1 policy YAML.")
    policy_cmd.add_argument("--no-pypi", action="store_true", help="Disable PyPI read-only egress.")
    policy_cmd.add_argument(
        "--no-github", action="store_true", help="Disable GitHub API read-only egress."
    )
    policy_cmd.add_argument("--arxiv", action="store_true", help="Enable arXiv read-only egress.")

    return parser


def main(argv: list[str] | None = None) -> int:
    """Run the scout-lab CLI."""
    args = build_parser().parse_args(argv)

    if args.command == "policy":
        sys.stdout.write(
            render_openshell_policy(
                allow_pypi=not args.no_pypi,
                allow_github=not args.no_github,
                allow_arxiv=bool(args.arxiv),
            )
        )
        return 0

    if args.command == "init":
        spec = ResearchSpec(
            expedition_id=args.expedition_id,
            topic=args.topic,
            objective=args.objective,
            marimo_port=args.port,
        )
        cmds = scaffold_research_lab(args.dir, spec)
        if args.json:
            sys.stdout.write(orjson.dumps(asdict(cmds)).decode("utf-8") + "\n")
        else:
            sys.stdout.write(
                f"Scaffolded Scout Lab at {args.dir.resolve()}\n"
                f"Policy lint: {cmds.policy_lint_cmd}\n"
                f"OpenShell:   {cmds.create_cmd}\n"
                f"Marimo URL:  {cmds.marimo_url}\n"
            )
        return 0

    return 2


if __name__ == "__main__":
    raise SystemExit(main())
