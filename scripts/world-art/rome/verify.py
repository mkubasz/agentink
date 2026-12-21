"""Opens every Rome asset, checks dimensions and alpha, prints total size (budget 2 MB)."""
import sys, pathlib
from PIL import Image
ROOT = pathlib.Path(__file__).resolve().parents[3] / "internal/web/assets/worlds/rome"
ROLES = "forge garrison gate guildboard library oak posthouse watchtower windmill".split()
GROUND = "grass grass-alt dirt plaza road water bridge".split()
PROPS = "cypress umbrella-pine olive rock statue column-ruin".split()
exp = {}
for r in ROLES: exp[f"sprites/{r}.webp"] = ((210, 210), True)
exp["sprites/character.webp"] = ((210, 210), True)
for g in GROUND: exp[f"tiles/{g}.webp"] = ((240, 260), True)
for p in PROPS: exp[f"tiles/{p}.webp"] = ((200, 220), True)
for i in ("expeditions", "conquests", "forum"): exp[f"icons/{i}.webp"] = ((64, 64), True)
exp["img/island-empty.jpg"] = ((1344, 756), False)
exp["img/world-map.jpg"] = ((1344, 756), False)
CHARS = "caesar cleopatra hannibal marcus-aurelius centurion legionary carthaginian gaul".split()
for ch in CHARS:
    exp[f"characters/portrait-{ch}.webp"] = ((256, 256), True)
    exp[f"characters/figure-{ch}.webp"] = ((210, 210), True)
exp["characters.json"] = (None, False)
exp["palette.json"] = (None, False)
bad = 0; total = 0
for rel, (size, alpha) in sorted(exp.items()):
    p = ROOT / rel
    if not p.exists():
        print("MISSING", rel); bad += 1; continue
    n = p.stat().st_size; total += n
    if size is None:
        print(f"ok   {rel:34} {n:>8} B"); continue
    im = Image.open(p); im.load()
    msg = []
    if im.size != size: msg.append(f"size {im.size} != {size}")
    if alpha:
        if im.mode != "RGBA": msg.append(f"mode {im.mode} has no alpha")
        else:
            a = im.getchannel("A"); lo, hi = a.getextrema()
            frac = a.histogram()[0] / (im.width * im.height)
            if lo != 0 or hi != 255: msg.append(f"alpha range {lo}-{hi}")
            if frac < 0.05: msg.append(f"only {frac:.0%} transparent")
            if a.getpixel((0, 0)) != 0: msg.append("corner not transparent")
    elif im.mode != "RGB": msg.append(f"mode {im.mode}")
    print(("FAIL " if msg else "ok   ") + f"{rel:34} {im.size[0]}x{im.size[1]} {im.mode:5} {n:>8} B " + "; ".join(msg))
    bad += bool(msg)
print(f"files: {len(exp)}  total: {total} B = {total/1048576:.2f} MiB (budget 2 MiB)  {'OK' if total < 2*1048576 else 'OVER BUDGET'}")
extra = [str(p.relative_to(ROOT)) for p in ROOT.rglob('*') if p.is_file() and str(p.relative_to(ROOT)) not in exp and p.name != 'PROVENANCE.md']
if extra: print("unlisted files:", extra)
sys.exit(1 if bad or total >= 2*1048576 else 0)
