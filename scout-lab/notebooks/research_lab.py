import marimo

__generated_with = "0.26.1"
app = marimo.App(width="medium", app_title="AgentInk Scout Research Lab")


@app.cell
def _():
    from pathlib import Path
    import marimo as mo

    return Path, mo


@app.cell
def _(mo):
    mo.md("""
    # AgentInk Scout Research Lab

    Interaktywny notebook **Marimo** działający w izolowanym sandboxie **NVIDIA OpenShell** (`Python 3.14` + `uv` + `uv_build`).

    Użyj tego szablonu do prototypowania hipotez z raportu Zwiadowcy, uruchamiania benchmarków oraz weryfikacji implementacji bez dostępu do systemu hosta.
    """)


@app.cell
def _(Path, mo):
    report_path = Path(__file__).resolve().parent.parent / "report.md"
    show_report = mo.ui.switch(value=True, label="Pokaż raport z wyprawy (report.md)")
    show_report
    return report_path, show_report


@app.cell
def _(mo, report_path, show_report):
    if show_report.value:
        if report_path.exists():
            mo.md(report_path.read_text(encoding="utf-8"))
        else:
            mo.callout(
                mo.md("Brak pliku `report.md` — zapisz raport z wyprawy Scout lub wklej go do katalogu roboczego sandboxu."),
                kind="info",
            )


@app.cell
def _(mo):
    sample_text = mo.ui.text(
        value="Tokenizer from scratch — BPE vs Unigram",
        label="Próbka wejściowa eksperymentu",
    )
    vocab_size = mo.ui.slider(start=64, stop=4096, step=64, value=512, label="Rozmiar słownika")
    mo.vstack([mo.md("## Interaktywny eksperyment"), sample_text, vocab_size])
    return sample_text, vocab_size


@app.cell
def _(mo, sample_text, vocab_size):
    words = sample_text.value.split()
    unique_chars = sorted(set(sample_text.value))
    mo.md(
        f"""
        ### Podsumowanie próbki

        - Liczba słów: **{len(words)}**
        - Unikalne znaki: **{len(unique_chars)}**
        - Docelowy rozmiar słownika: **{vocab_size.value}**
        """
    )


if __name__ == "__main__":
    app.run()
