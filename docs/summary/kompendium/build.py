#!/usr/bin/env python3
"""AgentInk compendium: every document under docs/ as one Polish PDF (machine translated, local).

  python3 docs/summary/kompendium/build.py [translate|html|pdf|all]

Needs: pandoc, the Argos Translate venv (KOMPENDIUM_PY, default python3 with argostranslate and the en->pl
model), mermaid.min.js (KOMPENDIUM_MERMAID) and Chrome (KOMPENDIUM_CHROME, default the Flatpak one).
Work files go to KOMPENDIUM_WORK (default .bin/kompendium). See README.md in this folder.
"""
import html as H, json, os, re, shlex, subprocess, sys
from datetime import date
from multiprocessing import Pool
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
DOCS = ROOT / "docs"
WORK = Path(os.environ.get("KOMPENDIUM_WORK", ROOT / ".bin" / "kompendium"))
MERMAID = os.environ.get("KOMPENDIUM_MERMAID", str(WORK / "mermaid.min.js"))
CHROME = shlex.split(os.environ.get("KOMPENDIUM_CHROME", "flatpak run --filesystem={work} com.google.Chrome").format(work=WORK))
OUT = DOCS / "summary" / "AgentInk-Kompendium-PL.pdf"
sys.path.insert(0, str(HERE))
import translate as T  # noqa: E402


def srt(p):
    m = re.match(r"(?:INK-)?(\d+)", p.name)
    return (0, 0, p.name) if p.name == "README.md" else (1, int(m.group(1)) if m else 9999, p.name)


def files(d, pat="*.md"):
    return sorted((p for p in (DOCS / d).glob(pat) if p.is_file()), key=srt)


CHAPTERS = [
    ("01", "PRZEWODNIK", "Co robi AgentInk", [DOCS / "summary/README.md", DOCS / "summary/functional.md"]),
    ("02", "ARCHITEKTURA", "Jak to jest zbudowane", [DOCS / "summary/technical.md"]),
    ("03", "MAPA DROGOWA", "Co dalej", [DOCS / "summary/roadmap.md"]),
    ("04", "ATLAS", "Atlas diagramów", "diagrams"),
    ("05", "NOTATKI", "Notatki architektoniczne", [p for p in files("architecture")]),
    ("06", "ADR", "Rejestr i pełne dokumenty ADR", files("adr")),
    ("07", "SPECYFIKACJE", "Specyfikacje w toku", files("specs")),
    ("08", "ARCHIWUM", "Archiwum zamkniętych specyfikacji", files("specs/archive")),
    ("09", "PLANY", "Plany i narzędzia deweloperskie", files("plans") + files("development")),
]
FM = re.compile(r"\A---\n(.*?)\n---\n", re.S)


def sh(cmd, **kw):
    return subprocess.run(cmd, check=True, capture_output=True, text=True, **kw).stdout


def load(p):
    text = p.read_text()
    meta = {}
    m = FM.match(text)
    if m:
        for line in m.group(1).splitlines():
            k, _, v = line.partition(":")
            if k in ("id", "title", "status", "step", "level", "created", "updated"): meta[k] = v.strip()
        text = text[m.end():]
    text = re.sub(r"<!--.*?-->", "", text, flags=re.S)
    ast = json.loads(sh(["pandoc", "-f", "gfm-yaml_metadata_block", "-t", "json"], input=text))
    return meta, ast


LABELS = [re.compile(x, re.M) for x in (
    r'"([^"\n]+)"', r'\|([^|\n]+)\|',
    r'^\s*(?:[\w\[\]*]+)\s*(?:-->>|->>|-->|->|--x)\s*[\w\[\]*]+:\s*(.+)$',
    r'^\s*participant\s+\S+\s+as\s+(.+)$', r'^\s*Note [^:\n]+:\s*(.+)$',
    r'^\s*(?:alt|opt|loop|else|rect|par|and)\s+(.+)$', r'^\s*title\s+(.+)$')]


def mmd_translate(text, tr):
    """Translate the labels of a Mermaid source (quoted, edge, message, participant, note, block labels)."""
    def one(label):
        parts = label.split("<br/>")
        out = "<br/>".join(T.title(x, tr) if re.search(r"[A-Za-z]{3,}", x) else x for x in parts)
        return out.replace('"', "'").replace(";", ",").replace("#", "")
    for rx in LABELS:
        text = rx.sub(lambda m: m.group(0)[:m.start(1) - m.start(0)] + one(m.group(1)) + m.group(0)[m.end(1) - m.start(0):], text)
    return text


def diagrams():
    rows = {}
    for line in (DOCS / "architecture/diagrams/README.md").read_text().splitlines():
        m = re.match(r"\|\s*([^|]+?)\s*\|\s*\[mmd\]\(([^)]+\.mmd)\)", line)
        if m: rows[m.group(2)] = m.group(1)
    return [(f, rows.get(f.name, f.stem)) for f in sorted((DOCS / "architecture/diagrams").glob("*.mmd"))]


def all_docs():
    for num, key, title, src in CHAPTERS:
        if src == "diagrams": continue
        for p in src: yield p


UI = ["Źródło", "Diagram", "Stan", "Plik"]


def ordered_segments():
    """Every prose segment, once, in document order (neighbours stay together in a batch)."""
    segs = {}
    def rec(s): segs.setdefault(s, None); return s
    for p in all_docs():
        meta, ast = load(p)
        T.walk(ast, rec)
        if "title" in meta: T.title(meta["title"], rec)
    for _, t in diagrams(): T.title(t, rec)
    for f, _ in diagrams(): mmd_translate(f.read_text(), rec)
    return list(segs)


def export(outdir, limit=22000):
    """Write batches in-NN.json ({id: text}) for an LLM translator, plus index.json (batch -> id -> text)."""
    out = Path(outdir); out.mkdir(parents=True, exist_ok=True)
    cache = T.Cache(WORK / "cache.json")
    todo = [s for s in ordered_segments() if cache.key(s) not in cache.d]
    batches, cur, size = [], {}, 0
    for s in todo:
        if cur and size + len(s) > limit: batches.append(cur); cur, size = {}, 0
        cur[str(len(cur))] = s; size += len(s)
    if cur: batches.append(cur)
    for i, b in enumerate(batches, 1): (out / f"in-{i:02d}.json").write_text(json.dumps(b, ensure_ascii=False, indent=0))
    print(f"{len(todo)} segments in {len(batches)} batches")


def ingest(outdir):
    """Read out-NN.json beside each in-NN.json; keep translations whose [n] masks match the source."""
    out = Path(outdir); cache = T.Cache(WORK / "cache.json"); ok = bad = 0; failed = {}
    for f in sorted(out.glob("in-*.json")):
        src = json.loads(f.read_text()); res = out / f.name.replace("in-", "out-")
        got = json.loads(res.read_text()) if res.exists() else {}
        for i, s in src.items():
            t = got.get(i)
            if isinstance(t, str) and t.strip() and sorted(T.TOKEN.findall(t)) == sorted(T.TOKEN.findall(s)):
                cache.d[cache.key(s)] = T.TOKEN.sub(lambda m: f"[{m.group(1)}]", t.strip()); ok += 1
            else: bad += 1; failed.setdefault(f.name, {})[i] = s
    cache.save(); print(f"accepted {ok}, rejected or missing {bad}")
    if failed:
        retry = out / "retry"; retry.mkdir(exist_ok=True)
        for n, (name, b) in enumerate(failed.items(), 1): (retry / name).write_text(json.dumps(b, ensure_ascii=False))
        print(f"retry batches in {retry}")


def translate_all():
    WORK.mkdir(parents=True, exist_ok=True)
    cache = T.Cache(WORK / "cache.json")
    segs = set()
    def rec(s): segs.add(s); return s
    for p in all_docs():
        meta, ast = load(p)
        T.walk(ast, rec)
        if "title" in meta: T.title(meta["title"], rec)
    for _, t in diagrams(): T.title(t, rec)
    todo = sorted((s for s in segs if cache.key(s) not in cache.d), key=len, reverse=True)
    print(f"segments: {len(segs)}, to translate: {len(todo)}", flush=True)
    if todo:
        env = dict(os.environ, OMP_NUM_THREADS="2")
        os.environ.update(env)
        done = 0
        with Pool(int(os.environ.get("KOMPENDIUM_PROCS", "4"))) as pool:
            for s, out in zip(todo, pool.imap(T._tr_worker, todo, chunksize=4)):
                cache.d[cache.key(s)] = out; done += 1
                if done % 300 == 0: cache.save(); print(f"  {done}/{len(todo)}", flush=True)
        cache.save()
    return cache


def build_html(cache):
    tr = lambda s: cache.d.get(cache.key(s), s)
    commit = sh(["git", "-C", str(ROOT), "rev-parse", "--short", "HEAD"]).strip()
    today = date.today().strftime("%d.%m.%Y")
    body, toc, counts = [], [], {"adr": 0, "spec": 0}
    for num, key, title, src in CHAPTERS:
        sec = [f'<section class="chapter" id="ch{num}"><div class="kicker">{num}   /   {key}</div><h1>{H.escape(title)}</h1>']
        if src == "diagrams":
            n = 0
            for f, t in diagrams():
                n += 1
                sec.append(f'<section class="doc dia"><h2>{H.escape(T.title(t, tr))}</h2><div class="src">docs/architecture/diagrams/{f.name}</div>'
                           f'<pre class="mermaid">{H.escape(mmd_translate(f.read_text(), tr))}</pre></section>')
            title = f"{title} • {n} diagramów"
            sec[0] = sec[0].replace(f"<h1>{H.escape(CHAPTERS[3][2])}</h1>", f"<h1>{H.escape(title)}</h1>")
        else:
            for p in src:
                meta, ast = load(p)
                ast = T.walk(ast, tr)
                frag = sh(["pandoc", "-f", "json", "-t", "html", "--no-highlight", "--shift-heading-level-by=1",
                           f"--id-prefix={p.stem[:12]}-"], input=json.dumps(ast))
                frag = re.sub(r'<pre class="mermaid"><code>(.*?)</code></pre>', r'<pre class="mermaid">\1</pre>', frag, flags=re.S)
                if key == "ADR" and p.name != "README.md": counts["adr"] += 1
                if key in ("SPECYFIKACJE", "ARCHIWUM") and p.name != "README.md": counts["spec"] += 1
                card = ""
                if meta:
                    cells = "".join(f"<td><b>{k}</b> {H.escape(v)}</td>" for k, v in meta.items() if k not in ("title",))
                    card = f'<table class="card"><tr>{cells}</tr></table>'
                sec.append(f'<section class="doc"><div class="src">docs/{p.relative_to(DOCS)}</div>{card}{frag}</section>')
        sec.append("</section>")
        body.append("\n".join(sec)); toc.append((num, key, title))
    pages = json.loads((WORK / "pages.json").read_text()) if (WORK / "pages.json").exists() else {}
    toc_html = "".join(f'<tr><td class="n">{n}</td><td>{H.escape(t)}</td><td class="p">{pages.get(n, "")}</td></tr>' for n, k, t in toc)
    css = (HERE / "style.css").read_text().replace("@DATE@", today).replace("@COMMIT@", commit)
    cover = f"""<section class="cover"><div class="band">AGENTINK   /   KOMPENDIUM TECHNICZNE      {today}</div>
<div class="mark">agentink.</div><h1 class="ct">Od pytania do odpowiedzi</h1><p class="sub">Architektura, obsługa i kierunki rozwoju</p>
<div class="stats"><span><b>{counts['spec']}</b> specyfikacji</span><span><b>{counts['adr']}</b> decyzji ADR</span><span><b>22</b> diagramy</span></div>
<div class="edition">WYDANIE POLSKIE   /   DOKUMENTACJA Z KATALOGU docs/</div></section>"""
    note = f"""<section class="front"><div class="kicker">WYDANIE {today}   /   NAWIGACJA</div><h1>Spis treści</h1>
<table class="toc">{toc_html}</table>
<p class="note">Stan roboczy na bazie {commit} • {today}. Przekład maszynowy EN → PL: Claude Haiku 5.5, z maskowaniem kodu, identyfikatorów i terminów technicznych oraz kontrolą znaczników.
W razie wątpliwości rozstrzyga źródłowy plik specyfikacji lub ADR. Kod, nazwy techniczne, identyfikatory i statusy pozostawiono w oryginale.</p>
<p class="note">Każdy dokument zaczyna się od ścieżki źródła w repozytorium. Treść dokumentów w katalogu <code>docs/</code> jest po angielsku i to ona jest zapisem obowiązującym.</p></section>"""
    page = f"""<!doctype html><html lang="pl"><head><meta charset="utf-8"><title>AgentInk • Kompendium techniczne • {today}</title>
<style>{css}</style></head><body>{cover}{note}{''.join(body)}
<script src="mermaid.min.js"></script><script>mermaid.initialize({{startOnLoad:true,theme:"neutral",securityLevel:"strict",flowchart:{{useMaxWidth:true,htmlLabels:true}},fontFamily:"Fira Sans"}});</script></body></html>"""
    (WORK / "kompendium.html").write_text(page)
    if Path(MERMAID).exists() and Path(MERMAID) != WORK / "mermaid.min.js":
        (WORK / "mermaid.min.js").write_bytes(Path(MERMAID).read_bytes())
    return toc


def pdf(toc):
    out = WORK / "kompendium.pdf"
    cmd = CHROME + ["--headless=new", "--no-sandbox", "--disable-gpu", "--no-pdf-header-footer", "--generate-pdf-document-outline",
                    "--virtual-time-budget=60000", f"--print-to-pdf={out}", f"file://{WORK}/kompendium.html"]
    subprocess.run(cmd, check=True, capture_output=True)
    return out


def find_pages(pdfp):
    n = int(re.search(r"Pages:\s+(\d+)", sh(["pdfinfo", str(pdfp)])).group(1))
    txt = sh(["pdftotext", "-layout", str(pdfp), "-"]).split("\f")
    pages = {}
    for num, key, title, _ in CHAPTERS:
        pat = re.compile(rf"^\s*(?:{num}\s+/\s+{re.escape(key)}|{re.escape(title)}(?:\s+•.*)?)\s*$", re.M)
        for i, t in enumerate(txt[2:], start=3):
            if pat.search(t): pages[num] = i; break
    (WORK / "pages.json").write_text(json.dumps(pages))
    return n, pages


def main(step):
    WORK.mkdir(parents=True, exist_ok=True)
    if step == "export": return export(sys.argv[2])
    if step == "ingest": return ingest(sys.argv[2])
    cache = T.Cache(WORK / "cache.json")
    if step == "translate": cache = translate_all()
    if step in ("html", "pdf", "all"):
        if step == "all" or not (WORK / "pages.json").exists(): (WORK / "pages.json").write_text("{}")
        toc = build_html(cache)
    if step in ("pdf", "all"):
        p = pdf(toc); n, pages = find_pages(p)
        toc = build_html(cache); p = pdf(toc)
        OUT.write_bytes(p.read_bytes()); print(f"{OUT} ({n} stron) {pages}")


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "all")
