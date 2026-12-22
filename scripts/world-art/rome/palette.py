"""Writes palette.json (UI tokens) for the Rome world pack and checks WCAG AA contrast."""
import json, sys, pathlib

OUT = pathlib.Path(__file__).resolve().parents[3] / "internal/web/assets/worlds/rome/palette.json"

PALETTE = {
    "light": {
        "background": "#f3ead7",   # sun-bleached parchment
        "surface": "#fbf6ea",      # pale travertine
        "text": "#2a2018",         # umber ink
        "textMuted": "#5e4e3d",
        "primary": "#9c2f1b",      # imperial terracotta red, primary actions only
        "onPrimary": "#fff8ee",
        "accentMarble": "#d8d0bf",
        "accentBronze": "#7a4f1e",
        "onAccentBronze": "#fff8ee",
        "agentSurface": "#dbe8e6", # sea-glass teal, distinct from primary
        "onAgentSurface": "#14302f",
    },
    "dark": {
        "background": "#1c1713",
        "surface": "#2a231c",
        "text": "#f1e8d6",
        "textMuted": "#c4b69e",
        "primary": "#d9684c",
        "onPrimary": "#1c1713",
        "accentMarble": "#8d8575",
        "accentBronze": "#d6a35c",
        "onAccentBronze": "#1c1713",
        "agentSurface": "#1d3a3a",
        "onAgentSurface": "#e2f0ee",
    },
}
PAIRS = [("text", "background"), ("text", "surface"), ("textMuted", "surface"),
         ("onPrimary", "primary"), ("onAccentBronze", "accentBronze"),
         ("onAgentSurface", "agentSurface"), ("text", "agentSurface"), ("primary", "background")]

def lum(h):
    c = [int(h[i:i+2], 16)/255 for i in (1, 3, 5)]
    c = [x/12.92 if x <= .03928 else ((x+.055)/1.055)**2.4 for x in c]
    return .2126*c[0]+.7152*c[1]+.0722*c[2]

def ratio(a, b):
    la, lb = sorted((lum(a), lum(b)), reverse=True)
    return (la+.05)/(lb+.05)

def main():
    ok = True
    report = {}
    for mode, t in PALETTE.items():
        for fg, bg in PAIRS:
            if fg == "text" and bg == "agentSurface" and mode == "light":
                pass
            r = ratio(t[fg], t[bg])
            need = 4.5
            if fg == "primary":  # UI colour on background, non-text: 3:1
                need = 3.0
            report[f"{mode}:{fg}/{bg}"] = round(r, 2)
            if r < need:
                ok = False
                print("FAIL", mode, fg, bg, round(r, 2), file=sys.stderr)
    doc = {"id": "rome", "note": "Proposal. primary is for primary actions only; agentSurface is distinct from primary.",
           "tokens": PALETTE, "contrast": report}
    OUT.write_text(json.dumps(doc, indent=2) + "\n")
    print("palette.json written;", "AA ok" if ok else "AA FAILURES", min(report.values()))
    return 0 if ok else 1

if __name__ == "__main__":
    sys.exit(main())
