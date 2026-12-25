"""Domain value objects for Scout research implementation sandboxes."""

from __future__ import annotations

from dataclasses import dataclass, field


@dataclass(frozen=True, slots=True)
class WaypointSummary:
    """One formatted waypoint from a Scout expedition plan."""

    id: str
    title: str
    status: str = "pending"
    goal: str = ""
    note: str = ""
    sources_count: int = 0


@dataclass(frozen=True, slots=True)
class ResearchSpec:
    """Metadata used to scaffold a Python 3.14 + Marimo + OpenShell research lab."""

    expedition_id: str
    topic: str
    objective: str = ""
    sandbox_name: str = ""
    marimo_port: int = 2718
    waypoints: tuple[WaypointSummary, ...] = field(default_factory=tuple)
    report_markdown: str = ""

    def resolved_sandbox_name(self) -> str:
        """Return a safe lowercase OpenShell sandbox name (<= 19 chars)."""
        if self.sandbox_name.strip():
            return _slugify(self.sandbox_name)[:19].strip("-") or "scout-lab"
        base = _slugify(self.topic)[:9].strip("-")
        suffix = _slugify(self.expedition_id)[-6:].strip("-")
        if base and suffix:
            return f"sc-{base}-{suffix}"[:19].strip("-")
        if base:
            return f"sc-{base}"[:19].strip("-")
        return f"sc-{suffix}"[:19].strip("-") or "scout-lab"


@dataclass(frozen=True, slots=True)
class OpenShellCommands:
    """Copy-ready and executable CLI commands for an OpenShell Marimo sandbox."""

    sandbox_name: str
    image_tag: str
    marimo_port: int
    marimo_url: str
    policy_lint_cmd: str
    build_image_cmd: str
    create_cmd: str
    marimo_cmd: str
    forward_cmd: str
    connect_cmd: str
    logs_cmd: str


def _slugify(raw: str) -> str:
    out: list[str] = []
    prev_dash = False
    for ch in raw.strip().lower():
        if ch.isascii() and (ch.isalnum()):
            out.append(ch)
            prev_dash = False
        elif not prev_dash and out:
            out.append("-")
            prev_dash = True
    cleaned = "".join(out).strip("-")
    return cleaned or "research-lab"
