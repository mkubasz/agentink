"""img/empire-map.jpg (4096x2304) + empire-cities.json: the big Imperium map of Europe, North Africa and the
Near East under Rome (about 117 AD). Original, fully procedural (Pillow + numpy); no text in the image.
Equirectangular, longitude -12..48 E, latitude 27..60 N. The JSON gives every marker's lon/lat and its
pixel position computed by the very projection used for drawing.

Usage: python empire.py <pack-dir>   (writes <pack-dir>/img/empire-map.jpg and <pack-dir>/empire-cities.json)
Env:   EMPIRE_DEBUG=<png>  also writes a debug image with a dot at every place."""
import sys, json, math, pathlib, os, zlib
HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageChops
import empire_geo as G
from empire_places import PLACES

W, H = 4096, 2304
HW, HH = W // 2, H // 2
EXT = {"west": -12, "east": 48, "south": 27, "north": 60}
RNG = np.random.default_rng(117)


def proj(lon, lat):
    return ((lon + 12.0) * W / 60.0, (60.0 - lat) * H / 33.0)


def lerp(a, b, t):
    return a + (b - a) * t


# ------------------------------------------------------------------ geometry helpers
def catmull(pts, closed=True, step=8.0):
    n = len(pts)
    out = []
    for i in range(n if closed else n - 1):
        p1, p2 = pts[i], pts[(i + 1) % n]
        p0 = pts[(i - 1) % n] if closed else pts[max(i - 1, 0)]
        p3 = pts[(i + 2) % n] if closed else pts[min(i + 2, n - 1)]
        k = max(1, int(math.dist(p1, p2) / step))
        for j in range(k):
            t = j / k; t2 = t * t; t3 = t2 * t
            out.append(tuple(0.5 * ((2 * p1[c]) + (-p0[c] + p2[c]) * t + (2 * p0[c] - 5 * p1[c] + 4 * p2[c] - p3[c]) * t2
                                    + (-p0[c] + 3 * p1[c] - 3 * p2[c] + p3[c]) * t3) for c in (0, 1)))
    if not closed:
        out.append(tuple(pts[-1]))
    return out


def wobble(pts, amp, seed):
    """Fractal wobble along the local normal (three octaves, ~40/110/320 px wavelengths)."""
    if amp <= 0 or len(pts) < 6:
        return pts
    r = np.random.default_rng(seed)
    P = np.array(pts, dtype=np.float64)
    n = len(P)
    t = np.gradient(P, axis=0)
    nrm = np.stack([-t[:, 1], t[:, 0]], 1)
    nrm /= (np.linalg.norm(nrm, axis=1, keepdims=True) + 1e-9)
    idx = np.arange(n)
    disp = np.zeros(n)
    for per, a in ((40, 1.0), (14, 0.65), (5, 0.4)):
        knots = r.standard_normal(n // per + 3)
        disp += a * np.interp(idx / per, np.arange(len(knots)), knots)
    P += nrm * (disp * amp)[:, None]
    return [tuple(p) for p in P]


def chaikin(pts, it=2):
    for _ in range(it):
        out = []
        for i in range(len(pts)):
            a, b = pts[i], pts[(i + 1) % len(pts)]
            out += [(0.75 * a[0] + 0.25 * b[0], 0.75 * a[1] + 0.25 * b[1]), (0.25 * a[0] + 0.75 * b[0], 0.25 * a[1] + 0.75 * b[1])]
        pts = out
    return pts


def shape_px(lonlat, closed=True, amp=1.6, seed=0, step=8.0):
    px = [proj(*p) for p in lonlat]
    if closed and len(px) <= 8:
        px = chaikin(px, 2)
    sm = catmull(px, closed, step)
    perim = sum(math.dist(sm[i], sm[(i + 1) % len(sm)]) for i in range(len(sm)))
    a = amp * min(1.0, perim / 500.0)
    return wobble(sm, a, seed)


def gblur(a, s):
    pad = int(3 * s) + 2
    p = np.pad(a, pad, mode="edge")
    h, w = p.shape
    fy = np.fft.fftfreq(h)[:, None]
    fx = np.fft.rfftfreq(w)[None, :]
    g = np.exp(-2 * (math.pi * s) ** 2 * (fx ** 2 + fy ** 2))
    r = np.fft.irfft2(np.fft.rfft2(p) * g, s=(h, w))
    return r[pad:-pad, pad:-pad].astype(np.float32)


def noise(scale, seed, w=HW, h=HH):
    r = np.random.default_rng(seed)
    g = r.standard_normal((h // scale + 3, w // scale + 3)).astype(np.float32)
    im = Image.fromarray(g, "F").resize((w + 2 * scale, h + 2 * scale), Image.BICUBIC)
    return np.asarray(im)[scale:scale + h, scale:scale + w]


def half_mask(lonlat, sigma=0.0):
    im = Image.new("L", (HW, HH), 0)
    ImageDraw.Draw(im).polygon([(x / 2, y / 2) for x, y in (proj(*p) for p in lonlat)], fill=255)
    a = np.asarray(im, np.float32) / 255
    return gblur(a, sigma) if sigma else a


def line_mask(size, pts, width, scale=1.0):
    im = Image.new("L", size, 0)
    ImageDraw.Draw(im).line([(x * scale, y * scale) for x, y in pts], fill=255, width=max(1, int(round(width * scale))), joint="curve")
    return im


# ------------------------------------------------------------------ land and water masks
print("coasts ...", flush=True)
land = Image.new("L", (W, H), 0)
ld = ImageDraw.Draw(land)
ld.polygon(shape_px(G.MAINLAND, seed=1, amp=2.0), fill=255)
for k, (nm, pts) in enumerate([("bs", G.BLACK_SEA), ("mar", G.MARMARA), ("cor", G.CORINTH_GULF), ("amb", G.AMBRACIA),
                               ("red", G.RED_SEA), ("cas", G.CASPIAN), ("per", G.PERSIAN_GULF)]):
    ld.polygon(shape_px(pts, seed=20 + k, amp=1.6), fill=0)
def exaggerate(pts, k=1.5):
    """Small islands are enlarged around their centre so the Cyclades and friends stay readable at map scale."""
    xs, ys = [p[0] for p in pts], [p[1] for p in pts]
    if max(xs) - min(xs) > 0.7 or max(ys) - min(ys) > 0.7:
        return pts
    cx, cy = (max(xs) + min(xs)) / 2, (max(ys) + min(ys)) / 2
    return [(cx + (x - cx) * k, cy + (y - cy) * k) for x, y in pts]


for k, (nm, pts) in enumerate(G.ISLANDS.items()):
    pts = exaggerate(pts)
    ld.polygon(shape_px(pts, seed=100 + k, amp=1.5, step=6.0), fill=255)
for pts, wpx in G.STRAITS:
    ld.line(catmull([proj(*p) for p in pts], False, 4.0), fill=0, width=wpx, joint="curve")
for k, (nm, pts) in enumerate(G.LAKES.items()):
    ld.polygon(shape_px(pts, seed=300 + k, amp=1.0, step=5.0), fill=0)
land_bin = land.point(lambda v: 255 if v > 127 else 0)
land_aa = land.filter(ImageFilter.GaussianBlur(0.8))
LAND = np.asarray(land_bin) > 0
land_half = np.asarray(land.resize((HW, HH), Image.BOX), np.float32) / 255

# ------------------------------------------------------------------ terrain fields (half resolution)
print("terrain ...", flush=True)
lon = (-12 + (np.arange(HW)[None, :] + 0.5) / HW * 60).astype(np.float32) * np.ones((HH, 1), np.float32)
lat = (60 - (np.arange(HH)[:, None] + 0.5) / HH * 33).astype(np.float32) * np.ones((1, HW), np.float32)

height = np.zeros((HH, HW), np.float32)
snow_h = np.zeros((HH, HW), np.float32)
for nm, hgt, hw, snow, pts in G.RANGES:
    sm = catmull([proj(*p) for p in pts], False, 10.0)
    im = line_mask((HW, HH), sm, hw * 0.8, 0.5)
    a = gblur(np.asarray(im, np.float32) / 255, hw * 0.45)
    a /= max(float(a.max()), 1e-6)
    height = np.maximum(height, a * hgt)
    if snow:
        snow_h = np.maximum(snow_h, a * hgt)
for pts, hgt in G.PLATEAUS:
    if hgt > 0:
        height = np.maximum(height, half_mask(pts, 14) * hgt)
rough = noise(26, 5) * 0.6 + noise(11, 6) * 0.4
height = np.clip(height + 0.10 * rough * np.clip(height * 2.2, 0, 1) , 0, 1.2)

veg = np.clip((lat - 35.0) / 10.5, 0, 1) ** 0.9 * 0.95
east = np.clip((lon - 33.0) / 12.0, 0, 1) * np.clip((55.0 - lat) / 6.0, 0, 1)
veg = veg * (1 - 0.75 * east)
boost = np.zeros_like(veg)
for pts, s in G.GREEN_BOOST:
    boost = np.maximum(boost, half_mask(pts, 6) * s)
valley = np.zeros_like(veg)
for nm, w, pts in G.RIVERS:
    if nm in ("nile", "nile-rosetta", "nile-damietta", "euphrates", "tigris"):
        sm = catmull([proj(*p) for p in pts], False, 10.0)
        im = line_mask((HW, HH), sm, 34 if nm.startswith("nile") else 26, 0.5)
        valley = np.maximum(valley, gblur(np.asarray(im, np.float32) / 255, 5))
valley = np.clip(valley * 1.6, 0, 1)
desert = half_mask(G.SAHARA, 10)
desert = np.clip(desert * (1 - valley) * (1 - np.clip(boost * 1.6, 0, 1)), 0, 1)
veg = np.clip(veg + boost + valley * 0.8 + 0.16 * noise(60, 8) + 0.07 * noise(20, 9), 0, 1)
veg *= (1 - desert)
forest = np.zeros_like(veg)
for pts, s in G.FORESTS:
    forest = np.maximum(forest, half_mask(pts, 14) * s)
forest = np.clip(forest * (0.8 + 0.25 * noise(30, 10)) * (1 - desert) * (1 - np.clip((height - 0.45) * 3, 0, 1)), 0, 1)

OCHRE = np.array((230, 204, 143), np.float32)
GRASS = np.array((150, 173, 90), np.float32)
FOREST = np.array((100, 142, 72), np.float32)
SAND = np.array((239, 224, 176), np.float32)
ROCK = np.array((166, 146, 112), np.float32)
SNOW = np.array((238, 234, 224), np.float32)
TERRA = np.array((214, 94, 62), np.float32)

col = lerp(OCHRE, GRASS, np.clip(veg, 0, 1)[..., None])
col = lerp(col, FOREST, (forest * 0.6)[..., None])
col = lerp(col, SAND * (1 + 0.035 * noise(45, 13))[..., None], np.clip(desert * 1.1, 0, 1)[..., None])
col = lerp(col, np.array((126, 160, 80), np.float32), np.clip(valley * 0.9, 0, 1)[..., None])
mt = np.clip((height - 0.2) / 0.55, 0, 1) * 0.5
col = lerp(col, ROCK, mt[..., None])
sn = np.clip((snow_h - 0.78) / 0.15, 0, 1) * np.clip(height - 0.7, 0, 1) * 3
col = lerp(col, SNOW, np.clip(sn, 0, 0.55)[..., None])

print("empire ...", flush=True)
em = half_mask(G.EMPIRE, 1.3)
et = half_mask(G.EMPIRE_TRAJAN, 1.3)
lum = (0.3 * col[..., 0] + 0.59 * col[..., 1] + 0.11 * col[..., 2])[..., None]
inside = np.clip(em + 0.5 * et * (1 - em), 0, 1)[..., None]
col = lerp(col, lerp(col, lum, 0.5), inside)
keep = 1 - 0.75 * valley - 0.4 * desert          # the Nile and Mesopotamian river valleys stay green inside the tint
a = np.clip((0.5 * em + 0.3 * et * (1 - em)) * keep, 0, 1)
col = lerp(col, TERRA, a[..., None])

# hillshade (light from the north-west)
Z = 8.0
gy, gx = np.gradient(height)
nx, ny = -Z * gx, -Z * gy
inv = 1.0 / np.sqrt(nx * nx + ny * ny + 1)
lx, ly, lz = -0.55, -0.55, 0.63
shade = (nx * lx + ny * ly + lz) * inv / 0.63
col = col * (1 + 0.8 * np.clip(shade - 1, -0.45, 0.5))[..., None]
col = np.clip(col, 0, 255)
land_img = Image.fromarray(col.astype(np.uint8), "RGB").resize((W, H), Image.BICUBIC)

# ------------------------------------------------------------------ sea (half resolution, then up)
print("sea ...", flush=True)
m1 = gblur(land_half, 5)
m2 = gblur(land_half, 22)
m3 = gblur(land_half, 70)
shallow = np.clip(m1 * 2.2, 0, 1) * 0.42 + np.clip(m2 * 1.7, 0, 1) * 0.36 + np.clip(m3 * 1.4, 0, 1) * 0.22
shallow = np.clip(shallow + 0.05 * noise(70, 11), 0, 1)
DEEP = np.array((44, 104, 146), np.float32)
SHAL = np.array((120, 184, 200), np.float32)
sea = lerp(DEEP, SHAL, (shallow ** 0.85)[..., None])
for lev, s, wd, al in ((0.2, 5, 0.03, 0.55), (0.2, 12, 0.03, 0.4)):
    mm = gblur(land_half, s)
    ring = np.exp(-(((mm - lev) / wd) ** 2)) * (1 - land_half)
    sea = lerp(sea, np.array((205, 230, 232), np.float32), (ring * al)[..., None])
sea_img = Image.fromarray(np.clip(sea, 0, 255).astype(np.uint8), "RGB").resize((W, H), Image.BICUBIC)
sd = ImageDraw.Draw(sea_img)
SHALLOW_FULL = np.asarray(Image.fromarray((shallow * 255).astype(np.uint8)).resize((W, H), Image.BILINEAR))
rr = np.random.default_rng(4)
n_wave = 0
while n_wave < 2600:
    x, y = int(rr.integers(60, W - 60)), int(rr.integers(60, H - 60))
    if LAND[y - 6:y + 6:3, x - 10:x + 28:6].any() or SHALLOW_FULL[y, x] > 140:
        continue
    L = int(rr.integers(14, 26))
    pts = [(x + i, y + 2.2 * math.sin(i / L * 2 * math.pi * 1.5)) for i in range(0, L + 1, 3)]
    sd.line(pts, fill=(150, 200, 216), width=1)
    n_wave += 1

# triremes
def trireme(d, x, y, s=1.0):
    hull = [(x - 18 * s, y), (x + 20 * s, y - 2 * s), (x + 24 * s, y - 7 * s), (x + 17 * s, y + 5 * s), (x - 14 * s, y + 6 * s)]
    d.polygon([(x + 3, y + 8 * s + 1) for x, y in [(x - 20 * s, y - 1), (x + 20 * s, y - 1), (x + 12 * s, y + 1), (x - 12 * s, y + 1)]], fill=(40, 96, 130))
    d.polygon(hull, fill=(118, 74, 42), outline=(72, 46, 28))
    d.line([(x - 14 * s, y + 3 * s), (x + 17 * s, y + 2 * s)], fill=(220, 190, 120), width=1)
    d.line([(x + 1 * s, y), (x + 1 * s, y - 26 * s)], fill=(72, 46, 28), width=2)
    d.polygon([(x - 9 * s, y - 24 * s), (x + 11 * s, y - 24 * s), (x + 9 * s, y - 5 * s), (x - 7 * s, y - 5 * s)], fill=(170, 40, 42), outline=(110, 24, 26))
    d.line([(x - 8 * s, y - 15 * s), (x + 10 * s, y - 15 * s)], fill=(214, 168, 96), width=2)


for lo, la, s in [(14.5, 35.0, 1.0), (4.5, 38.6, 1.0), (21.0, 36.0, 1.0), (31.5, 33.3, 1.0), (25.0, 38.2, 0.85), (15.7, 42.7, 0.85),
                  (-8.6, 45.5, 1.1), (3.6, 54.6, 1.0), (34.2, 43.0, 0.9), (11.2, 39.6, 0.9), (7.0, 40.4, 0.9), (-3.5, 36.2, 0.85),
                  (24.5, 33.8, 0.9), (17.5, 38.5, 0.9), (19.6, 55.8, 0.85)]:
    x, y = proj(lo, la)
    if not LAND[int(y) - 30:int(y) + 12:6, int(x) - 30:int(x) + 30:6].any():
        trireme(sd, x, y, s)

# ------------------------------------------------------------------ land details: hills, trees, rivers, roads, dunes
print("details ...", flush=True)
ld = ImageDraw.Draw(land_img)
rr = np.random.default_rng(5)


def on_land(x, y, r=3):
    xi, yi = int(x), int(y)
    return 8 < xi < W - 8 and 8 < yi < H - 8 and LAND[yi - r:yi + r + 1:max(r, 1), xi - r:xi + r + 1:max(r, 1)].all()


def hill(d, x, y, w, h, snow):
    ax, ay = x + w * 0.06, y - h
    d.ellipse([x - w * 0.55, y - h * 0.12, x + w * 0.6, y + h * 0.12], fill=(184, 158, 108))
    d.polygon([(x - w / 2, y), (ax, ay), (x + w * 0.1, y)], fill=(206, 184, 138))
    d.polygon([(ax, ay), (x + w / 2, y), (x + w * 0.1, y)], fill=(150, 124, 88))
    d.line([(x - w / 2, y), (ax, ay), (x + w / 2, y)], fill=(104, 78, 50), width=1)
    if snow:
        d.polygon([(ax, ay), (ax - w * 0.13, ay + h * 0.3), (ax - w * 0.02, ay + h * 0.22), (ax + w * 0.06, ay + h * 0.34), (ax + w * 0.14, ay + h * 0.28)],
                  fill=(246, 244, 236))


glyphs = []
for nm, hgt, hw, snow, pts in G.RANGES:
    sm = catmull([proj(*p) for p in pts], False, 4.0)
    rows = max(1, int(round(hw / 9)))
    w0 = 14 + 12 * hgt
    spacing = w0 * 0.78
    acc = 0.0
    for i in range(1, len(sm)):
        seg = math.dist(sm[i - 1], sm[i])
        acc += seg
        if acc < spacing * rr.uniform(0.7, 1.35):
            continue
        acc = 0.0
        tx, ty = sm[i][0] - sm[i - 1][0], sm[i][1] - sm[i - 1][1]
        nl = math.hypot(tx, ty) or 1
        nxn, nyn = -ty / nl, tx / nl
        for r_ in range(rows):
            off = (r_ - (rows - 1) / 2) * 11 + rr.normal(0, 2.5)
            gx_, gy_ = sm[i][0] + nxn * off + rr.normal(0, 3), sm[i][1] + nyn * off + rr.normal(0, 3)
            sc = float(rr.uniform(0.8, 1.2)) * (1.0 - 0.1 * abs(off) / max(hw, 1))
            if on_land(gx_, gy_, 4):
                glyphs.append((gy_, gx_, w0 * sc, w0 * sc * (0.55 + 0.3 * hgt), snow and hgt > 0.8 and abs(off) < hw * 0.5))
glyphs.sort()
for gy_, gx_, w_, h_, sn_ in glyphs:
    hill(ld, gx_, gy_, w_, h_, sn_)

# trees
forest_full = np.asarray(Image.fromarray((forest * 255).astype(np.uint8)).resize((W, H), Image.BILINEAR))
tree_pts = []
step = 17
for yy in range(40, H - 40, step):
    for xx in range(40, W - 40, step):
        x = xx + rr.uniform(-7, 7)
        y = yy + rr.uniform(-7, 7)
        f = forest_full[int(y), int(x)] / 255
        if f > 0.18 and rr.random() < f * 0.85 and on_land(x, y, 5):
            tree_pts.append((y, x))
tree_pts.sort()
for y, x in tree_pts:
    la = 60 - y / H * 33
    s = rr.uniform(0.85, 1.25)
    if la > 47.5 or rr.random() < 0.35:   # conifer
        ld.polygon([(x - 5 * s, y), (x, y - 11 * s), (x + 5 * s, y)], fill=(56, 96, 52))
        ld.polygon([(x - 4 * s, y - 4 * s), (x, y - 13 * s), (x + 4 * s, y - 4 * s)], fill=(70, 112, 60))
        ld.line([(x, y), (x, y + 2)], fill=(80, 56, 34))
    else:                                  # broadleaf
        ld.ellipse([x - 5 * s, y - 9 * s, x + 5 * s, y], fill=(74, 122, 58))
        ld.ellipse([x - 3.5 * s, y - 8 * s, x + 1 * s, y - 4 * s], fill=(96, 144, 70))
        ld.line([(x, y), (x, y + 2)], fill=(80, 56, 34))

# olive groves and cypresses on the warm Mediterranean lowlands
for yy in range(40, H - 40, 34):
    for xx in range(40, W - 40, 34):
        x = xx + rr.uniform(-14, 14)
        y = yy + rr.uniform(-14, 14)
        hx_, hy_ = int(x) // 2, int(y) // 2
        la_ = 60 - y / H * 33
        if la_ > 44.5 or desert[hy_, hx_] > 0.25 or forest[hy_, hx_] > 0.3 or height[hy_, hx_] > 0.3 or veg[hy_, hx_] < 0.12:
            continue
        if rr.random() < 0.55 and on_land(x, y, 5):
            if rr.random() < 0.25:
                ld.polygon([(x - 2.2, y), (x, y - 11), (x + 2.2, y)], fill=(48, 84, 52))
            else:
                ld.ellipse([x - 5, y - 6, x + 5, y + 1], fill=(132, 152, 92))
                ld.ellipse([x - 3, y - 5, x + 1, y - 2], fill=(160, 176, 112))
                ld.line([(x, y + 1), (x, y + 3)], fill=(92, 66, 40))

# dunes
desert_full = np.asarray(Image.fromarray((desert * 255).astype(np.uint8)).resize((W, H), Image.BILINEAR))
for _ in range(900):
    x, y = float(rr.uniform(40, W - 40)), float(rr.uniform(40, H - 40))
    if desert_full[int(y), int(x)] > 200 and on_land(x, y, 6):
        L = float(rr.uniform(16, 30))
        pts = [(x + i, y - 3 * math.sin(i / L * math.pi)) for i in range(0, int(L) + 1, 4)]
        ld.line(pts, fill=(212, 188, 134), width=2)
        ld.line([(px_, py_ + 3) for px_, py_ in pts], fill=(246, 234, 196), width=1)

# rivers and lakes outline
river_mask = Image.new("L", (W, H), 0)
river_ol = Image.new("L", (W, H), 0)
rmd, rod = ImageDraw.Draw(river_mask), ImageDraw.Draw(river_ol)
for nm, w, pts in G.RIVERS:
    sm = catmull([proj(*p) for p in pts], False, 6.0)
    sm = wobble(sm, 1.2, zlib.crc32(nm.encode()) % 1000)
    n = len(sm)
    for i in range(1, n):
        wd = max(2.0, w * (0.22 + 0.25 * i / n))
        rod.line([sm[i - 1], sm[i]], fill=255, width=int(wd + 2))
        rmd.line([sm[i - 1], sm[i]], fill=255, width=int(round(wd)))
        r_ = wd / 2
        rod.ellipse([sm[i][0] - r_ - 1, sm[i][1] - r_ - 1, sm[i][0] + r_ + 1, sm[i][1] + r_ + 1], fill=255)
        rmd.ellipse([sm[i][0] - r_, sm[i][1] - r_, sm[i][0] + r_, sm[i][1] + r_], fill=255)
land_soft = land_bin.filter(ImageFilter.MinFilter(3))
land_img.paste(Image.new("RGB", (W, H), (86, 138, 160)), mask=ImageChops.multiply(river_ol.filter(ImageFilter.GaussianBlur(0.6)), land_soft))
land_img.paste(Image.new("RGB", (W, H), (112, 176, 204)), mask=ImageChops.multiply(river_mask.filter(ImageFilter.GaussianBlur(0.6)), land_soft))

# roads
POS = {p[0]: proj(p[3], p[4]) for p in PLACES}
road_dark = Image.new("L", (W, H), 0)
road_lite = Image.new("L", (W, H), 0)
rdd, rld = ImageDraw.Draw(road_dark), ImageDraw.Draw(road_lite)
WAY = {("hierosolyma", "pelusium"): [(34.5, 31.2), (33.8, 30.98)],
       ("leptis-magna", "berenice"): [(16.6, 31.05), (18.0, 30.55), (19.2, 30.4), (19.9, 31.1)],
       ("hadrumetum", "sabratha"): [(10.2, 34.6), (9.9, 33.85), (10.8, 33.2)],
       ("cirta", "caesarea-mauretaniae"): [],
       ("caesarea-mauretaniae", "tingis"): [(-0.6, 35.4), (-3.0, 34.9), (-5.1, 35.2)],
       ("ravenna", "aquileia"): [(11.88, 45.41)]}
for chain in G.ROADS:
    pts = []
    for k, it in enumerate(chain):
        if k > 0 and isinstance(it, str) and isinstance(chain[k - 1], str):
            for wp in WAY.get((chain[k - 1], it), []):
                pts.append(proj(*wp))
        pts.append(proj(*it) if isinstance(it, tuple) else POS[it])
    sm = wobble(catmull(pts, False, 6.0), 1.0, zlib.crc32('|'.join(map(str, chain)).encode()) % 1000)
    rdd.line([(x + 1, y + 1.5) for x, y in sm], fill=255, width=4, joint="curve")
    rld.line(sm, fill=255, width=3, joint="curve")
land_img.paste(Image.new("RGB", (W, H), (140, 108, 76)), mask=ImageChops.multiply(road_dark.filter(ImageFilter.GaussianBlur(0.7)), land_soft).point(lambda v: int(v * 0.55)))
land_img.paste(Image.new("RGB", (W, H), (238, 230, 206)), mask=ImageChops.multiply(road_lite.filter(ImageFilter.GaussianBlur(0.5)), land_soft).point(lambda v: int(v * 0.95)))

# ------------------------------------------------------------------ combine land and sea, coast, empire border
print("compose ...", flush=True)
out = Image.composite(land_img, sea_img, land_aa)
edge = ImageChops.subtract(land_bin.filter(ImageFilter.MaxFilter(3)), land_bin.filter(ImageFilter.MinFilter(3)))
edge = edge.filter(ImageFilter.GaussianBlur(0.5)).point(lambda v: min(255, int(v * 1.3 * 0.78)))
out.paste(Image.new("RGB", (W, H), (98, 68, 40)), mask=edge)

emp_mask = Image.new("L", (W, H), 0)
ImageDraw.Draw(emp_mask).line(shape_px(G.EMPIRE, amp=1.2, seed=7, step=6.0) + [shape_px(G.EMPIRE, amp=1.2, seed=7, step=6.0)[0]], fill=255, width=4, joint="curve")
land_in = land_bin.filter(ImageFilter.MinFilter(5))
border = ImageChops.multiply(emp_mask.filter(ImageFilter.GaussianBlur(0.6)), land_in)
out.paste(Image.new("RGB", (W, H), (120, 34, 30)), mask=border.point(lambda v: int(v * 0.85)))
tr_mask = Image.new("L", (W, H), 0)
trp = shape_px(G.EMPIRE_TRAJAN, amp=1.2, seed=8, step=6.0)
ImageDraw.Draw(tr_mask).line(trp + [trp[0]], fill=255, width=3, joint="curve")
e1_fill = Image.new("L", (W, H), 0)
ImageDraw.Draw(e1_fill).polygon(shape_px(G.EMPIRE, amp=1.2, seed=7, step=6.0), fill=255)
e1_fill = e1_fill.filter(ImageFilter.MaxFilter(9))
tr_line = ImageChops.multiply(ImageChops.multiply(tr_mask.filter(ImageFilter.GaussianBlur(0.6)), land_in), ImageChops.invert(e1_fill))
out.paste(Image.new("RGB", (W, H), (140, 56, 40)), mask=tr_line.point(lambda v: int(v * 0.6)))

# ------------------------------------------------------------------ parchment vignette and thin frame (no text)
arr = np.asarray(out, np.float32)
xs = np.minimum(np.arange(W), W - 1 - np.arange(W))[None, :]
ys = np.minimum(np.arange(H), H - 1 - np.arange(H))[:, None]
dist = np.minimum(xs, ys).astype(np.float32)
f = np.clip(dist / 280.0, 0, 1)
vig = 1 - f * f * (3 - 2 * f)
PARCH = np.array((104, 74, 40), np.float32)
blot = noise(40, 12, W // 8, H // 8)
blot = np.asarray(Image.fromarray(blot, "F").resize((W, H), Image.BICUBIC))
al = np.clip(0.62 * vig ** 1.3 * (1 + 0.12 * blot), 0, 0.85)
arr = arr * (1 - al[..., None]) + PARCH * al[..., None] * 0.85 + arr * al[..., None] * 0.15
img = Image.fromarray(np.clip(arr, 0, 255).astype(np.uint8), "RGB")
fd = ImageDraw.Draw(img)
fr = Image.new("RGB", (W, H), (230, 212, 168))
mask = Image.new("L", (W, H), 255)
ImageDraw.Draw(mask).rectangle([30, 30, W - 31, H - 31], fill=0)
fr_arr = np.asarray(fr, np.float32) * (1 + 0.03 * np.sign(blot[..., None]) * np.minimum(1, np.abs(blot[..., None])))
img.paste(Image.fromarray(np.clip(fr_arr, 0, 255).astype(np.uint8), "RGB"), mask=mask)
fd = ImageDraw.Draw(img)
fd.rectangle([30, 30, W - 31, H - 31], outline=(86, 56, 32), width=3)
fd.rectangle([24, 24, W - 25, H - 25], outline=(150, 108, 60), width=1)
fd.rectangle([8, 8, W - 9, H - 9], outline=(176, 140, 90), width=1)
for cx, cy in ((19, 19), (W - 20, 19), (19, H - 20), (W - 20, H - 20)):
    fd.rectangle([cx - 5, cy - 5, cx + 5, cy + 5], fill=(150, 36, 36), outline=(86, 56, 32))

# ------------------------------------------------------------------ write files
pack = pathlib.Path(sys.argv[1])
(pack / "img").mkdir(parents=True, exist_ok=True)
jpg = pack / "img" / "empire-map.jpg"
LIMIT = 1_400_000 - 6_000
for q in range(80, 40, -2):
    img.save(jpg, "JPEG", quality=q, optimize=True, progressive=True, subsampling=2)
    if jpg.stat().st_size <= LIMIT:
        break
print(f"jpeg quality {q}: {jpg.stat().st_size} B", flush=True)

places = []
for pid, en, pl, lo, la, kind, tier in PLACES:
    x, y = proj(lo, la)
    assert 0 <= x < W and 0 <= y < H, pid
    places.append({"id": pid, "name": {"en": en, "pl": pl}, "lon": lo, "lat": la, "kind": kind, "tier": tier,
                   "x": round(x, 1), "y": round(y, 1)})
doc = {"image": "/assets/worlds/rome/img/empire-map.jpg", "width": W, "height": H, "extent": EXT, "places": places}
(pack / "empire-cities.json").write_text(json.dumps(doc, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
print(f"{len(places)} places; tiers:", {t: sum(1 for p in places if p['tier'] == t) for t in (1, 2, 3)})

dbg = os.environ.get("EMPIRE_DEBUG")
if dbg:
    from PIL import ImageFont
    d = img.copy()
    dd = ImageDraw.Draw(d)
    font = ImageFont.load_default()
    for p in places:
        x, y = p["x"], p["y"]
        dd.ellipse([x - 5, y - 5, x + 5, y + 5], fill=(255, 0, 255) if p["tier"] == 1 else (0, 0, 0) if p["tier"] == 2 else (255, 255, 0), outline=(255, 255, 255))
        dd.text((x + 7, y - 6), p["id"], fill=(0, 0, 0), font=font)
    d.save(dbg)
