"""Interactive Marimo notebook generator for Scout research implementations."""

from __future__ import annotations

import json

from scout_lab.models import ResearchSpec


def render_marimo_notebook(spec: ResearchSpec) -> str:
    """Render an executable interactive Marimo notebook for a Scout expedition."""
    waypoints_data = [
        {
            "id": wp.id,
            "title": wp.title,
            "status": wp.status,
            "sources": wp.sources_count,
            "goal": wp.goal,
            "note": wp.note,
        }
        for wp in spec.waypoints
    ]
    topic_lit = json.dumps(spec.topic, ensure_ascii=False)
    objective_lit = json.dumps(spec.objective, ensure_ascii=False)
    exp_id_lit = json.dumps(spec.expedition_id, ensure_ascii=False)
    waypoints_lit = json.dumps(waypoints_data, ensure_ascii=False, indent=2)

    return f'''import marimo

__generated_with = "0.26.1"
app = marimo.App(width="medium", app_title={topic_lit})


@app.cell
def _():
    from pathlib import Path
    import marimo as mo

    return Path, mo


@app.cell
def _(mo):
    EXPEDITION_ID = {exp_id_lit}
    TOPIC = {topic_lit}
    OBJECTIVE = {objective_lit}
    WAYPOINTS = {waypoints_lit}

    header = f"""
# Scout Research Lab: {{TOPIC}}

- **Expedition:** `{{EXPEDITION_ID}}`
- **Objective:** {{OBJECTIVE or "Interactive research implementation & verification"}}
- **Sandbox:** NVIDIA OpenShell + Python 3.14 + `uv` / `uv_build` + Marimo
"""
    mo.md(header)
    return EXPEDITION_ID, OBJECTIVE, TOPIC, WAYPOINTS


@app.cell
def _(WAYPOINTS, mo):
    rows = []
    for wp in WAYPOINTS:
        detail = wp["note"] or wp["goal"]
        rows.append(
            f"| `{{wp['id']}}` | **{{wp['title']}}** | `{{wp['status']}}` "
            f"| {{wp['sources']}} | {{detail}} |"
        )
    table_md = (
        "## Expedition Waypoints\\n\\n"
        "| ID | Etap | Status | Źródła | Notatka / Cel |\\n"
        "| --- | --- | --- | ---: | --- |\\n"
        + ("\\n".join(rows) if rows else "| - | Brak etapów | - | 0 | - |")
    )
    mo.md(table_md)
    return


@app.cell
def _(Path, mo):
    report_path = Path(__file__).resolve().parent.parent / "report.md"
    show_report = mo.ui.switch(value=True, label="Pokaż aktualny raport Markdown (report.md)")
    show_report
    return report_path, show_report


@app.cell
def _(mo, report_path, show_report):
    if show_report.value:
        if report_path.exists():
            mo.md(report_path.read_text(encoding="utf-8"))
        else:
            mo.callout(
                mo.md(
                    "Brak pliku `report.md` w tym sandboxie — zapisz raport z panelu Scout, "
                    "aby zsynchronizować go tutaj."
                ),
                kind="info",
            )
    return


@app.cell
def _(mo):
    iterations = mo.ui.slider(
        start=10,
        stop=500,
        step=10,
        value=100,
        label="Liczba iteracji eksperymentu",
    )
    sample_input = mo.ui.text(
        value="AgentInk Scout · OpenShell + Marimo",
        label="Przykładowe wejście",
    )
    mo.vstack(
        [mo.md("## Interaktywny plac zabaw (implementacja researchu)"), iterations, sample_input]
    )
    return iterations, sample_input


@app.cell
def _(iterations, mo, sample_input):
    tokens = sample_input.value.split()
    summary = (
        f"### Wynik próbki\\n\\n"
        f"- Wejście: `{{sample_input.value}}`\\n"
        f"- Liczba tokenów (whitespace): **{{len(tokens)}}**\\n"
        f"- Iteracje parametru: **{{iterations.value}}**\\n\\n"
        "Edytuj komórki poniżej lub importuj moduły z `experiments/` "
        "aby prototypować rozwiązanie w izolowanym sandboxie OpenShell."
    )
    mo.md(summary)
    return


if __name__ == "__main__":
    app.run()
'''
