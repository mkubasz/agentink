"""Pandoc-AST translation EN -> PL with local Argos Translate (nothing leaves this machine).

Code, identifiers, paths and glossary terms are masked as [n] before translation and restored after,
so the model only sees prose. Results are cached by text hash, so a rerun only translates what changed.
"""
import hashlib, json, os, re, sys
from multiprocessing import Pool
from pathlib import Path

KEEP = r"""hub|outbox|sandbox(?:es)?|slices?|worktrees?|daemon|runner|inbox|decider|upcasters?|spec[- ]flow|world packs?|
event sourcing|projections? worker|Wails|Tauri|GPUI|DuckDB|e-ink|OpenShell|Obsidian|mission chat|read model|fan-out|dispatch"""
MAP = {"append-only": "tylko do dopisywania", "bounded contexts": "konteksty ograniczone",
       "bounded context": "kontekst ograniczony", "event log": "log zdarzeń", "event store": "magazyn zdarzeń"}
GLOSS = re.compile(r"\b(" + "|".join([KEEP.replace("\n", "")] + [re.escape(k) for k in MAP]) + r")\b", re.I)
WORD = [re.compile(p) for p in (
    r"[\w.-]*_[\w.-]*", r"\S*/\S*", r"\S*::\S*", r"\S*\.\w{1,6}\S*[a-z0-9]$", r"^-{1,2}[A-Za-z]\S*", r"\S*[A-Za-z]+-\d+\S*",
    r"\S*\d+[A-Za-z]+\S*", r"[A-Z][a-z]+[A-Z]\w*\S*", r"https?://\S+", r"\[\d+\]\S*", r"@\w+", r"\S*[A-Za-z]\([^)]*\)\S*")]
TOKEN = re.compile(r"\[\s*(\d+)\s*\]")
UNITS = {"Emph", "Strong", "Strikeout", "Superscript", "Subscript", "SmallCaps", "Span", "Quoted"}
OPAQUE = {"Code", "Image", "RawInline", "Math", "Note", "Cite"}


def proc_inlines(inls, tr):
    """Return new inlines with the prose translated through tr(text)."""
    flat = []
    for x in inls:  # internal links lose their target (the compendium has no cross-file links)
        if x["t"] == "Link" and not re.match(r"(https?|mailto):", x["c"][2][0]):
            flat.extend(x["c"][1])
        elif x["t"] == "Image":
            flat.extend(x["c"][1])
        else:
            flat.append(x)
    masks, parts = [], []

    def mask(node):
        masks.append([node]); return "[%d]" % (len(masks) - 1)

    for x in flat:
        t = x["t"]
        if t == "Str":
            parts.append(mask(x) if any(p.search(x["c"]) for p in WORD) else x["c"])
        elif t in ("Space", "SoftBreak", "LineBreak"):
            parts.append(" ")
        elif t in OPAQUE:
            parts.append(mask(x))
        elif t == "Link":
            node = dict(x); node["c"] = [x["c"][0], proc_inlines(x["c"][1], tr), x["c"][2]]
            parts.append(mask(node))
        elif t in UNITS:
            node = dict(x)
            if t == "Quoted": node["c"] = [x["c"][0], proc_inlines(x["c"][1], tr)]
            elif t == "Span": node["c"] = [x["c"][0], proc_inlines(x["c"][1], tr)]
            else: node["c"] = proc_inlines(x["c"], tr)
            parts.append(mask(node))
        else:
            parts.append(mask(x))
    text = "".join(parts)

    def gl(m):
        out = MAP.get(m.group(1).lower(), m.group(1))
        masks.append([{"t": "Str", "c": out}]); return "[%d]" % (len(masks) - 1)
    text = GLOSS.sub(gl, text)
    if not re.search(r"[A-Za-z]{3,}", TOKEN.sub("", text)):
        return flat if not any(x["t"] in ("Link",) for x in flat) else _rebuild(text, masks)
    out = _rebuild(tr(text.strip()), masks, text)
    first = next((x for x in flat if x["t"] == "Str"), None)
    if first and out and out[0]["t"] == "Str" and first["c"][:1].isupper() and out[0]["c"][:1].islower():
        out[0] = {"t": "Str", "c": out[0]["c"][:1].upper() + out[0]["c"][1:]}  # a glossary term opened the sentence
    return out


def _rebuild(s, masks, orig=None):
    out = []
    pieces = re.split(r"(\[\s*\d+\s*\])", s)
    for p in pieces:
        m = TOKEN.fullmatch(p)
        if m and int(m.group(1)) < len(masks):
            out.extend(masks[int(m.group(1))])
        else:
            for w in re.split(r"(\s+)", p):
                if not w: continue
                out.append({"t": "Space"} if w.isspace() else {"t": "Str", "c": w})
    return out


def plain(inls):
    return "".join(x["c"] if x["t"] == "Str" else " " if x["t"] in ("Space", "SoftBreak") else x["c"][1] if x["t"] == "Code" else "" for x in inls)


def title(s, tr):
    """Translate a bare string (a title) with the same masking as body text."""
    words = [{"t": "Space"} if w.isspace() else {"t": "Str", "c": w} for w in re.split(r"(\s+)", s) if w]
    return plain(proc_inlines(words, tr))


def walk(node, tr):
    if isinstance(node, dict) and "blocks" in node:
        return {**node, "blocks": walk(node["blocks"], tr)}
    if isinstance(node, list):
        return [walk(x, tr) for x in node]
    if not isinstance(node, dict):
        return node
    t = node.get("t")
    if t in ("Para", "Plain"):
        return {"t": t, "c": proc_inlines(node["c"], tr)}
    if t == "Header":
        c = node["c"]; return {"t": t, "c": [c[0], c[1], proc_inlines(c[2], tr)]}
    if t in ("CodeBlock", "RawBlock"):
        return node
    if "c" in node:
        return {**node, "c": walk(node["c"], tr)}
    return node


_model = None
def _tr_worker(text):
    global _model
    if _model is None:
        os.environ["ARGOS_CHUNK_TYPE"] = "MINISBD"
        import argostranslate.translate as m; _model = m
    toks = sorted(TOKEN.findall(text))
    try:
        out = _model.translate(text, "en", "pl")
    except Exception as e:
        return text
    if sorted(TOKEN.findall(out)) != toks:  # a mask was lost: translate the prose fragments alone
        frag = re.split(r"(\[\d+\])", text)
        out = "".join(f if TOKEN.fullmatch(f) or not re.search(r"[A-Za-z]{3,}", f) else _model.translate(f, "en", "pl") for f in frag)
    return out


class Cache:
    def __init__(self, path): self.p = Path(path); self.d = json.loads(self.p.read_text()) if self.p.exists() else {}
    def key(self, s): return hashlib.sha1(s.encode()).hexdigest()
    def save(self): self.p.write_text(json.dumps(self.d, ensure_ascii=False))
