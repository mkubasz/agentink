"""Draws the cities, countries and provinces of empire-cities.json onto the Imperium map and writes a
labelled copy (for sharing outside the panel, which draws its own live markers).

Usage: python empire_label.py <pack-dir> <out.jpg> [max-tier]   (max-tier defaults to 2)

Greedy declutter like the panel: capitals first, then lower tiers; a label that would overlap one already
placed is skipped. Original work, AgentInk. Needs Pillow; uses DejaVu Sans if installed, else the Pillow default.
"""
import json
import pathlib
import sys

from PIL import Image, ImageDraw, ImageFont

pack = pathlib.Path(sys.argv[1])
out = pathlib.Path(sys.argv[2])
max_tier = int(sys.argv[3]) if len(sys.argv) > 3 else 2

doc = json.loads((pack / "empire-cities.json").read_text(encoding="utf-8"))
img = Image.open(pack / "img" / "empire-map.jpg").convert("RGB")
W, H = img.size

FONT_DIRS = ["/usr/share/fonts/truetype/dejavu", "/usr/share/fonts/dejavu", "/usr/share/fonts/TTF"]


def font(name, size):
    for d in FONT_DIRS:
        p = pathlib.Path(d) / name
        if p.exists():
            return ImageFont.truetype(str(p), size)
    return ImageFont.load_default()


F_CITY = font("DejaVuSans-Bold.ttf", 26)
F_REGION = font("DejaVuSans-BoldOblique.ttf", 30) if (pathlib.Path(FONT_DIRS[0]) / "DejaVuSans-BoldOblique.ttf").exists() else font("DejaVuSans-Bold.ttf", 30)
F_CAP = font("DejaVuSans-Bold.ttf", 32)

layer = Image.new("RGBA", (W, H), (0, 0, 0, 0))
d = ImageDraw.Draw(layer)


def priority(p):
    if p["kind"] == "capital":
        return 0
    if p["kind"] == "region":  # provinces come right after same-tier cities and slide to free space
        return p["tier"] * 10 + 1
    return p["tier"] * 10 + (6 if p["kind"] == "battle" else 0)


placed = []
drawn = 0
for p in sorted((q for q in doc["places"] if q["tier"] <= max_tier), key=priority):
    label = p["name"]["pl"].upper() if p["kind"] == "region" else p["name"]["pl"]
    if p["kind"] == "region":
        label = " ".join(label)  # letter-spaced, like province names on printed maps
    f = F_REGION if p["kind"] == "region" else (F_CAP if p["kind"] == "capital" else F_CITY)
    x, y = p["x"], p["y"]
    tw = d.textlength(label, font=f)
    if p["kind"] == "region":  # keep long names inside the frame
        x = min(max(x, 36 + tw / 2), W - 36 - tw / 2)
    th = f.size
    def make_box(dy):
        if p["kind"] == "region":
            return (x - tw / 2 - 6, y + dy - th / 2 - 4, x + tw / 2 + 6, y + dy + th / 2 + 4)
        return (x - 12, y - th / 2 - 4, x + 18 + tw + 6, y + th / 2 + 4)

    def clashes(b):
        return any(b[0] < o[2] and b[2] > o[0] and b[1] < o[3] and b[3] > o[1] for o in placed)

    # provinces may slide up or down a little to find free space; cities stay on their dot
    dys = (0, -34, 34, -68, 68) if p["kind"] == "region" else (0,)
    dy = next((v for v in dys if not clashes(make_box(v))), None)
    if dy is None:
        continue
    box = make_box(dy)
    y_label = y + dy
    placed.append(box)
    drawn += 1
    if p["kind"] == "region":
        d.text((x - tw / 2, y_label - th / 2), label, font=f, fill=(250, 244, 226, 235), stroke_width=4, stroke_fill=(58, 38, 20, 235))
    else:
        r = 9 if p["kind"] == "capital" else 6
        colour = (120, 60, 20, 255) if p["kind"] == "capital" else (170, 40, 30, 255)
        if p["kind"] == "battle":
            d.polygon([(x, y - r - 2), (x + r + 2, y), (x, y + r + 2), (x - r - 2, y)], fill=(40, 30, 24, 255), outline=(250, 244, 226, 255))
        else:
            d.ellipse([x - r, y - r, x + r, y + r], fill=colour, outline=(250, 244, 226, 255), width=3)
        d.text((x + r + 8, y - th / 2 - 1), label, font=f, fill=(34, 22, 12, 255), stroke_width=4, stroke_fill=(250, 244, 226, 230))

out.parent.mkdir(parents=True, exist_ok=True)
Image.alpha_composite(img.convert("RGBA"), layer).convert("RGB").save(out, "JPEG", quality=88, optimize=True, progressive=True)
print(f"{drawn} of {sum(1 for q in doc['places'] if q['tier'] <= max_tier)} labels drawn -> {out} ({out.stat().st_size} B)")
