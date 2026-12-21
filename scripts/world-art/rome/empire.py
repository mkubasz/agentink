"""img/empire-map.jpg (cropped to 12W-41.5E, 24.8N-58N) + empire-cities.json: the big Imperium map of Europe, North Africa and the
Near East under Rome (about 117 AD). Original, fully procedural (Pillow + numpy); no text in the image.
Painterly rendering: layered multi-octave terrain, brush-stroke texture, noise-driven relief and canopy,
dunes and steppe, patchwork fields, river deltas, foam and shallow-water gradients (see map_paint.py).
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
import map_paint as P_
from map_paint import smoothstep, gblur, fbm, brush, warp, hillshade, up, mix
from empire_places import PLACES

LATSPAN = 41.0   # generated 20N..61N; the delivered map is cropped from this (east only)
LATTOP = 61.0
W, H = 4096, 2864
HW, HH = W // 2, H // 2
EXT = {"west": -12, "east": 48, "south": 22, "north": 61}
RNG = np.random.default_rng(117)


def proj(lon, lat):
    return ((lon + 12.0) * W / 60.0, (LATTOP - lat) * H / LATSPAN)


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
DELTA_LOBES = {   # extra land where the great rivers push their deltas into the sea (lon, lat polygons)
    "po": G.P("12.2,44.98 12.45,45.12 12.62,44.98 12.72,44.82 12.55,44.68 12.35,44.75"),
    "rhone": G.P("4.5,43.5 4.6,43.62 4.85,43.58 5.0,43.42 4.9,43.33 4.7,43.3 4.55,43.38"),
    "danube": G.P("28.75,45.2 28.9,45.45 29.45,45.5 29.85,45.38 29.9,45.1 29.6,44.9 29.1,44.95"),
    "nile": G.P("29.9,31.3 30.4,31.55 31.0,31.62 31.8,31.58 32.2,31.4 32.35,31.2 31.8,31.0 31.0,30.9 30.4,30.95"),
}
land = Image.new("L", (W, H), 0)
ld = ImageDraw.Draw(land)
ld.polygon(shape_px(G.MAINLAND, seed=1, amp=2.0), fill=255)
for k, (nm, pts) in enumerate([("bs", G.BLACK_SEA), ("mar", G.MARMARA), ("cor", G.CORINTH_GULF), ("amb", G.AMBRACIA),
                               ("red", G.RED_SEA), ("cas", G.CASPIAN), ("per", G.PERSIAN_GULF)]):
    ld.polygon(shape_px(pts, seed=20 + k, amp=1.6), fill=0)


def exaggerate(pts, k=1.5):
    """Small islands are enlarged around their centre so the Cyclades and friends stay readable at map scale."""
    xs, ys = [p[0] for p in pts], [p[1] for p in pts]
    span = max(max(xs) - min(xs), max(ys) - min(ys))
    if span > 0.7:
        return pts
    k = 1.5 if span < 0.3 else 1.3 if span < 0.5 else 1.1
    cx, cy = (max(xs) + min(xs)) / 2, (max(ys) + min(ys)) / 2
    return [(cx + (x - cx) * k, cy + (y - cy) * k) for x, y in pts]


for k, (nm, pts) in enumerate(G.ISLANDS.items()):
    pts = exaggerate(pts)
    ld.polygon(shape_px(pts, seed=100 + k, amp=1.5, step=6.0), fill=255)
for pts, wpx in G.STRAITS:
    ld.line(catmull([proj(*p) for p in pts], False, 4.0), fill=0, width=wpx, joint="curve")
for k, (nm, pts) in enumerate(G.LAKES.items()):
    ld.polygon(shape_px(pts, seed=300 + k, amp=1.0, step=5.0), fill=255 if nm in ("mareotis",) else 0)
for k, (nm, pts) in enumerate(DELTA_LOBES.items()):
    ld.polygon(shape_px(pts, seed=400 + k, amp=2.5, step=5.0), fill=255)

# richer coast: the whole mask is domain-warped by fine multi-octave noise (a few pixels), then re-thresholded
LAND0 = np.asarray(land, np.float32) / 255
m = gblur(LAND0, 1.0)
wdx = 2.4 * fbm(W, H, 61, [44, 18, 8, 4], [.7, .8, .55, .28])
wdy = 2.4 * fbm(W, H, 62, [44, 18, 8, 4], [.7, .8, .55, .28])
mw = warp(m, wdx, wdy)
mw = gblur(mw, 0.7)
# harbours: a place the hand-drawn coast leaves more than ~2 px out at sea gets a small headland under it, so a
# port always sits on the shore (the places themselves never move)
n_anchor = 0
for _p in PLACES:
    if _p[5] == "region":
        continue
    _x, _y = proj(_p[3], _p[4])
    _xi, _yi = int(_x), int(_y)
    if not (mw[_yi - 2:_yi + 3, _xi - 2:_xi + 3] > 0.5).any():
        _yy, _xx = np.mgrid[_yi - 12:_yi + 13, _xi - 12:_xi + 13].astype(np.float32)
        _d = np.hypot((_xx - _x) / 8.0, (_yy - _y) / 6.0)
        mw[_yi - 12:_yi + 13, _xi - 12:_xi + 13] = np.maximum(mw[_yi - 12:_yi + 13, _xi - 12:_xi + 13], smoothstep(1.0 - _d, 0.0, 0.25))
        n_anchor += 1
print(f"  {n_anchor} harbour headlands", flush=True)
LAND = mw > 0.5
land_a = smoothstep(mw, 0.42, 0.58)                  # anti-aliased land alpha
land_bin = Image.fromarray((LAND * 255).astype(np.uint8))
land_half = np.asarray(Image.fromarray((LAND * 255).astype(np.uint8)).resize((HW, HH), Image.BOX), np.float32) / 255
del m, wdx, wdy

# ------------------------------------------------------------------ terrain fields (half resolution)
print("terrain ...", flush=True)
lon = (-12 + (np.arange(HW)[None, :] + 0.5) / HW * 60).astype(np.float32) * np.ones((HH, 1), np.float32)
lat = (LATTOP - (np.arange(HH)[:, None] + 0.5) / HH * LATSPAN).astype(np.float32) * np.ones((1, HW), np.float32)


def hnoise(scale, seed):
    return noise(scale, seed)


height = np.zeros((HH, HW), np.float32)
snow_h = np.zeros((HH, HW), np.float32)
SNOWC = np.zeros((H, W), np.float32)
CREST = np.zeros((H, W), np.float32)      # full-resolution painted crest lines (deliberate ridges, spurs, passes)


def ridge_system(pts, hw, seed):
    """A range as a painter would draw it: a meandering spine plus tapering spurs that fan out on both flanks.
    Returns a uint8 raster (spine 255, spurs fading) cropped to its bounding box: (array, x0, y0)."""
    hw = hw * 2.0
    r = np.random.default_rng(seed)
    sm = wobble(catmull([proj(*p) for p in pts], False, 5.0), hw * 0.16, seed)
    A = np.array(sm)
    pad = int(hw * 3.2) + 24
    x0, y0 = int(max(0, A[:, 0].min() - pad)), int(max(0, A[:, 1].min() - pad))
    x1, y1 = int(min(W, A[:, 0].max() + pad)), int(min(H, A[:, 1].max() + pad))
    im = Image.new("L", (x1 - x0, y1 - y0), 0)
    d = ImageDraw.Draw(im)
    tan = np.gradient(A, axis=0)
    tan /= (np.linalg.norm(tan, axis=1, keepdims=True) + 1e-9)
    step = max(8, int(hw * 0.42))
    i = 3
    side = 1
    while i < len(A) - 3:
        t = tan[i]
        nrm = np.array((-t[1], t[0])) * side
        L = hw * r.uniform(0.9, 2.1) * (1.15 if side > 0 else 1.0)
        ang = math.radians(r.uniform(28, 62))
        dirv = nrm * math.sin(ang) + t * math.cos(ang) * r.choice((-1, 1)) * 0.6
        dirv /= np.linalg.norm(dirv)
        p = A[i].copy() - (x0, y0)
        nseg = 6
        for k in range(nseg):
            dirv = dirv + np.array((-dirv[1], dirv[0])) * r.normal(0, 0.16)
            dirv /= np.linalg.norm(dirv)
            q = p + dirv * (L / nseg)
            f = 1 - k / nseg
            d.line([tuple(p), tuple(q)], fill=int(250 * (0.30 + 0.62 * f * f)), width=max(4, int(hw * 0.17 * (0.45 + f))))
            p = q
        side = -side
        i += max(2, int(step * r.uniform(0.6, 1.25)))
    # parallel sub-chains on either flank (broken, fainter): the massif reads as several ridges, not one worm
    if hw > 24:
        nrmA = np.stack([-tan[:, 1], tan[:, 0]], 1)
        for off, inten in ((-0.62, 0.78), (0.58, 0.72)):
            B = A + nrmA * hw * off
            B = np.array(wobble([tuple(p) for p in B], hw * 0.14, seed + int(off * 10)))
            j = 0
            while j < len(B) - 6:
                n_ = int(r.integers(int(hw * 0.5 / 5), int(hw * 1.8 / 5) + 2))
                seg = [(x - x0, y - y0) for x, y in B[j:j + n_]]
                if len(seg) > 2:
                    d.line(seg, fill=int(255 * inten * r.uniform(0.75, 1.0)), width=max(4, int(hw * 0.13)), joint="curve")
                j += n_ + int(r.integers(1, 7))
    d.line([(x - x0, y - y0) for x, y in sm], fill=255, width=max(4, int(hw * 0.12)), joint="curve")
    return np.asarray(im, np.float32) / 255, x0, y0


for ri, (nm, hgt, hw, snow, pts) in enumerate(G.RANGES):
    raster, x0, y0 = ridge_system(pts, hw, 900 + ri)
    hw = hw * 2.0
    hh_, ww_ = raster.shape
    def lvl(sig):
        g = np.clip(gblur(raster, max(1.5, sig)), 0, None)
        return g / max(float(g.max()), 1e-6)
    prof = np.clip(0.40 * lvl(hw * 0.6) ** 0.8 + 0.55 * lvl(hw * 0.17) + 0.22 * lvl(hw * 0.06), 0, 1) * hgt
    CREST[y0:y0 + hh_, x0:x0 + ww_] = np.maximum(CREST[y0:y0 + hh_, x0:x0 + ww_], prof)
    if snow:
        SNOWC[y0:y0 + hh_, x0:x0 + ww_] = np.maximum(SNOWC[y0:y0 + hh_, x0:x0 + ww_], prof)
height = np.zeros((HH, HW), np.float32)
for pts, hgt in G.PLATEAUS:
    if hgt > 0:
        height = np.maximum(height, half_mask(pts, 14) * hgt)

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
forest = np.clip(forest * (0.8 + 0.25 * noise(30, 10)) * (1 - desert), 0, 1)

# ---- full-resolution fields
hgt0 = np.maximum(up(height, W, H), CREST)
veg_f = np.clip(up(veg, W, H), 0, 1)
desert_f = np.clip(up(desert, W, H), 0, 1)
valley_f = np.clip(up(valley, W, H), 0, 1)
forest_f = np.clip(up(forest, W, H), 0, 1)
snow_f = SNOWC
LATF = (LATTOP - (np.arange(H, dtype=np.float32)[:, None] + 0.5) / H * LATSPAN) * np.ones((1, W), np.float32)
LONF = (-12 + (np.arange(W, dtype=np.float32)[None, :] + 0.5) / W * 60) * np.ones((H, 1), np.float32)

print("relief ...", flush=True)
roll = fbm(W, H, 72, [180, 80, 36, 16], [1, .7, .5, .3])
mt = np.clip(hgt0 * 2.4, 0, 1)
crumb = fbm(W, H, 74, [20, 9, 4], [1, .6, .35])
ridge = np.clip(CREST * 1.4, 0, 1)                       # 1 along the painted crest lines, soft toward the foot
relief = hgt0 * (1.0 + 0.10 * crumb * mt) + 0.030 * roll * (1 - mt * 0.6) + 0.012 * fbm(W, H, 73, [22, 9])
relief = np.clip(relief, -0.05, 1.4)
shade = hillshade(gblur(relief, 1.8), z=30.0)
slope = np.hypot(*np.gradient(relief)) * 30.0

# ------------------------------------------------------------------ colour of the land
print("colour ...", flush=True)
n_a = fbm(W, H, 81, [320, 150, 70], [1, .7, .4])
n_b = fbm(W, H, 82, [60, 26, 12, 6], [1, .7, .5, .35])
n_c = fbm(W, H, 83, [18, 8, 4], [1, .7, .5])
st = brush(W, H, 84, 28, 46, 5) * 0.35 + brush(W, H, 85, -35, 30, 4) * 0.25      # brush strokes
C = lambda r, g, b: np.array((r, g, b), np.float32)
DRY, MED, LUSH = C(212, 188, 122), C(166, 176, 92), C(104, 150, 66)
MEDI = C(196, 170, 104)            # sun-baked Mediterranean ochre
STEPPE = C(190, 180, 106)
vv = np.clip(veg_f + 0.10 * n_a + 0.05 * n_b, 0, 1)
col = mix(np.broadcast_to(DRY, (H, W, 3)).copy(), np.broadcast_to(MED, (H, W, 3)), smoothstep(vv, 0.12, 0.55))
col = mix(col, np.broadcast_to(LUSH, (H, W, 3)), smoothstep(vv, 0.55, 1.0) * 0.85)
medz = np.clip((46.0 - LATF) / 9.0, 0, 1) * (1 - desert_f) * (1 - np.clip(forest_f * 1.5, 0, 1))
col = mix(col, np.broadcast_to(MEDI, (H, W, 3)), medz * 0.45 * smoothstep(n_a, -0.8, 0.8))
col = mix(col, np.broadcast_to(C(138, 154, 80), (H, W, 3)), medz * 0.22 * smoothstep(n_a, 0.2, 1.4))
steppe = np.clip((LONF - 30.0) / 6.0, 0, 1) * np.clip((53.0 - LATF) / 4.0, 0, 1) * (1 - desert_f)
col = mix(col, np.broadcast_to(STEPPE, (H, W, 3)), steppe * 0.55)
col *= (1 + 0.075 * n_b + 0.05 * n_c + 0.05 * st)[..., None]
col += (n_a * 5.0)[..., None] * np.array((1.0, 0.6, -0.8), np.float32)            # gentle hue drift

# ---- desert: dunes, hamada gravel, wadis, scrub
warpn = fbm(W, H, 92, [90, 38, 16], [1, .7, .4])
XX = np.arange(W, dtype=np.float32)[None, :]
YY = np.arange(H, dtype=np.float32)[:, None]


def dune_layer(a_deg, per, wamp):
    a_ = math.radians(a_deg)
    ph = (XX * math.cos(a_) + YY * math.sin(a_)) / per * 6.2832 + wamp * warpn
    return np.sin(ph) + 0.45 * np.sin(2 * ph + 1.3), np.cos(ph) + 0.9 * np.cos(2 * ph + 1.3)


d1, s1 = dune_layer(33, 34.0, 2.2)
d2, s2 = dune_layer(-28, 42.0, 2.6)
lay = smoothstep(fbm(W, H, 97, [380, 160], [1, .6]), -0.3, 0.3)
dune = d1 * (1 - lay) + d2 * lay
dslope = s1 * (1 - lay) + s2 * lay
erg = smoothstep(fbm(W, H, 93, [300, 120], [1, .6]), -0.25, 0.55)
SAND_L, SAND_M, SAND_D = C(244, 228, 178), C(228, 204, 148), C(190, 154, 100)
dcol = mix(np.broadcast_to(SAND_M, (H, W, 3)).copy(), np.broadcast_to(SAND_L, (H, W, 3)), smoothstep(dune, 0.2, 1.4) * 0.45)
dcol = mix(dcol, np.broadcast_to(SAND_D, (H, W, 3)), smoothstep(-dslope, 0.6, 1.8) * 0.32 * erg)
grav = fbm(W, H, 94, [5, 2.5], [1, .8])
hamada = mix(np.broadcast_to(C(214, 184, 128), (H, W, 3)).copy(), np.broadcast_to(C(176, 146, 104), (H, W, 3)), smoothstep(grav, 0.6, 1.8) * 0.5)
hamada = mix(hamada, np.broadcast_to(C(198, 160, 108), (H, W, 3)), smoothstep(n_b, 0.2, 1.4) * 0.5)
wad = np.abs(fbm(W, H, 95, [90, 40, 18], [1, .7, .5]))
wadi = (1 - smoothstep(wad, 0.0, 0.03)) * 0.18
dfull = mix(hamada, dcol, erg * 0.92)
dfull = mix(dfull, np.broadcast_to(C(150, 118, 78), (H, W, 3)), wadi * (1 - erg * 0.7))
scrub_n = fbm(W, H, 96, [7, 3.5], [1, .8])
scrub = smoothstep(scrub_n, 1.5, 2.2) * (1 - smoothstep(desert_f, 0.5, 0.97)) * smoothstep(desert_f, 0.05, 0.3)
dfull = mix(dfull, np.broadcast_to(C(112, 118, 72), (H, W, 3)), scrub * 0.8)
dmask = smoothstep(desert_f, 0.12, 0.85)
col = mix(col, dfull, dmask)

# ---- rock and snow on the heights
ROCK_L, ROCK_D, SNOW = C(176, 160, 132), C(128, 112, 92), C(240, 240, 238)
rockn = smoothstep(fbm(W, H, 101, [12, 5], [1, .7]), -0.6, 1.2)
rk = smoothstep(relief * 1.0 + 0.04 * rockn, 0.22, 0.55) * 0.75 + smoothstep(slope, 0.25, 0.8) * 0.32 * smoothstep(hgt0, 0.2, 0.6)
rk = np.clip(rk, 0, 1)
rockc = mix(np.broadcast_to(ROCK_L, (H, W, 3)).copy(), np.broadcast_to(ROCK_D, (H, W, 3)), smoothstep(ridge, 0.3, 1.0) * 0.30 + 0.25 * rockn)
col = mix(col, rockc, rk * (1 - 0.35 * dmask))
snow_a = smoothstep(relief + 0.10 * rockn + 0.05 * crumb + 0.15 * (snow_f - 0.9), 0.60, 0.80) * (snow_f > 0.6)
snow_a = np.clip(snow_a, 0, 1) * (0.55 + 0.45 * ridge)
col = mix(col, np.broadcast_to(SNOW, (H, W, 3)), snow_a * 0.92)

# ---- woodland canopy: painted tree clumps, lit from the north-west, with soft cast shadows
print("canopy ...", flush=True)
low = 1 - smoothstep(relief, 0.30, 0.52)
wooded_hill = smoothstep(hgt0, 0.07, 0.28) * (1 - smoothstep(hgt0, 0.42, 0.62)) * smoothstep(veg_f, 0.25, 0.6)
medi_tree = np.clip((46.0 - LATF) / 8.0, 0, 1) * smoothstep(veg_f, 0.2, 0.7) * (1 - desert_f) * 0.30
dens = np.clip(forest_f * 0.95 + wooded_hill * 0.55 + medi_tree, 0, 1) * low * (1 - dmask)
tn = fbm(W, H, 111, [26, 11, 6, 3], [1, .9, .8, .55])
thr = 0.95 - 2.1 * dens
blob = smoothstep(tn, thr, thr + 0.55)
blob *= (dens > 0.04)
hb = gblur(blob, 1.7)
gy_, gx_ = np.gradient(hb)
lit = np.clip((gx_ + gy_) * 4.2, -1, 1)
shad = np.clip(np.roll(blob, (3, 3), (0, 1)) - blob, 0, 1)
conif = smoothstep(LATF, 47.0, 51.5) * 0.8 + smoothstep(relief, 0.25, 0.5) * 0.5
TD, TM, TL = C(40, 80, 44), C(72, 120, 54), C(132, 168, 84)
CD, CM, CL = C(34, 70, 56), C(58, 102, 66), C(106, 142, 98)
cc_d = mix(np.broadcast_to(TD, (H, W, 3)).copy(), np.broadcast_to(CD, (H, W, 3)), np.clip(conif, 0, 1))
cc_m = mix(np.broadcast_to(TM, (H, W, 3)).copy(), np.broadcast_to(CM, (H, W, 3)), np.clip(conif, 0, 1))
cc_l = mix(np.broadcast_to(TL, (H, W, 3)).copy(), np.broadcast_to(CL, (H, W, 3)), np.clip(conif, 0, 1))
cano = mix(cc_m, cc_l, np.clip(lit, 0, 1) * 0.9 + 0.1 * smoothstep(n_c, 0.3, 1.2))
cano = mix(cano, cc_d, np.clip(-lit, 0, 1) * 0.85)
cano *= (1 + 0.08 * n_c)[..., None]
col = col * (1 - 0.32 * shad)[..., None]
col = mix(col, cano, blob * np.clip(dens * 2.2, 0, 1) * 0.96)
# a soft green underlay so dense woods read as a unified mass
col = mix(col, np.broadcast_to(C(88, 128, 66), (H, W, 3)), np.clip(forest_f * 0.42, 0, 0.42) * low * (1 - blob) * (1 - dmask))

# ---- marsh, deltas and the green river valleys
marsh_n = fbm(W, H, 121, [30, 12, 5], [1, .8, .5])
DELTAS = {   # name: (apex lon/lat, [mouth lon/lat ...], marsh polygon)
    "nile": ((31.2, 30.25), [(30.2, 31.4), (30.4, 31.5), (30.72, 31.52), (31.0, 31.57), (31.3, 31.58), (31.55, 31.55), (31.85, 31.45), (32.1, 31.33), (32.25, 31.25)],
             G.P("29.9,30.7 30.2,31.35 30.8,31.55 31.6,31.55 32.2,31.35 32.3,31.0 31.8,30.6 31.2,30.3 30.5,30.4")),
    "rhone": ((4.63, 43.68), [(4.58, 43.45), (4.75, 43.38), (4.92, 43.4)],
              G.P("4.3,43.7 4.45,43.55 4.7,43.35 5.0,43.45 4.95,43.65 4.75,43.8 4.5,43.78")),
    "po": ((11.95, 44.95), [(12.3, 45.0), (12.45, 44.9), (12.55, 44.78), (12.5, 44.62)],
           G.P("11.7,45.0 12.1,45.1 12.5,45.0 12.62,44.8 12.5,44.55 12.2,44.6 11.9,44.75")),
    "danube": ((28.95, 45.2), [(29.55, 45.42), (29.65, 45.17), (29.8, 44.95)],
               G.P("28.7,45.1 28.95,45.45 29.5,45.48 29.85,45.2 29.7,44.9 29.2,44.95 28.8,44.95")),
}
mar_mask = np.zeros((H, W), np.float32)
for nm, (apex, mouths, mpoly) in DELTAS.items():
    im = Image.new("L", (W, H), 0)
    ImageDraw.Draw(im).polygon([proj(*p) for p in mpoly], fill=255)
    mar_mask = np.maximum(mar_mask, gblur(np.asarray(im, np.float32) / 255, 8))
mar_mask *= LAND
marsh = mar_mask * smoothstep(marsh_n, -0.9, 0.5)
col = mix(col, np.broadcast_to(C(104, 144, 104), (H, W, 3)), marsh * 0.75)
reeds = smoothstep(fbm(W, H, 122, [4, 2], [1, .8]), 0.9, 1.7) * mar_mask
col = mix(col, np.broadcast_to(C(150, 164, 88), (H, W, 3)), reeds * 0.7)
lag = smoothstep(fbm(W, H, 123, [20, 9], [1, .7]), 0.8, 1.4) * mar_mask * mar_mask      # lagoons in the marsh
col = mix(col, np.broadcast_to(C(104, 172, 190), (H, W, 3)), lag * 0.9)
riv_green = smoothstep(valley_f, 0.25, 0.8) * (1 - 0.3 * dmask)
col = mix(col, np.broadcast_to(C(98, 150, 70), (H, W, 3)), riv_green * 0.45 * (0.7 + 0.3 * smoothstep(n_b, -0.5, 0.8)))

# ---- fields, vineyards and olive groves around the cities (painted patchwork)
print("fields ...", flush=True)
arable = (smoothstep(veg_f, 0.2, 0.55) * (1 - smoothstep(desert_f, 0.1, 0.5)) * (1 - smoothstep(relief, 0.08, 0.2)) *
          (1 - smoothstep(forest_f, 0.3, 0.7)) * (1 - smoothstep(slope, 0.12, 0.3)))
arable = np.maximum(arable, 0.9 * smoothstep(valley_f, 0.3, 0.7) * (1 - smoothstep(relief, 0.1, 0.25)))
arable *= (1 - mar_mask) * smoothstep(up(half_mask(G.EMPIRE, 1.3), W, H), 0.3, 0.7)
POS_ALL = [(p, proj(p[3], p[4])) for p in PLACES if p[5] in ("city", "port", "capital")]
rf = np.random.default_rng(31)
FIELD_COLS = [C(176, 188, 96), C(206, 190, 112), C(142, 168, 82), C(190, 160, 96), C(168, 128, 84), C(122, 156, 74),
              C(214, 200, 130), C(158, 178, 92)]
OLIVE_C, VINE_C = C(124, 140, 84), C(150, 150, 84)


def field_patch(cx, cy, w, h, angd, kind, k):
    """One plot: wavy hedged edges, rounded corners, a brightness gradient, grain and curved furrows, blended into the
    land colour so no plot reads as a flat tile."""
    a = math.radians(angd)
    ca, sa = math.cos(a), math.sin(a)
    r = int(math.hypot(w, h) / 2) + 6
    x0, y0 = int(cx) - r, int(cy) - r
    if x0 < 8 or y0 < 8 or x0 + 2 * r > W - 8 or y0 + 2 * r > H - 8:
        return
    yy_, xx_ = np.mgrid[y0:y0 + 2 * r, x0:x0 + 2 * r].astype(np.float32)
    u0 = (xx_ - cx) * ca + (yy_ - cy) * sa
    v0 = -(xx_ - cx) * sa + (yy_ - cy) * ca
    ph1, ph2 = rf.uniform(0, 6.28), rf.uniform(0, 6.28)
    wv = 0.05 + 0.04 * rf.random()
    u = u0 + 2.6 * np.sin(v0 * wv * 2 + ph1) + 0.10 * v0 * rf.normal(0, 0.4)          # wavy, slightly skewed hedges
    v = v0 + 2.2 * np.sin(u0 * wv * 2 + ph2)
    pw = 3.0 + 2.0 * rf.random()                                                        # rounded or squarish corners
    dist = (np.abs(u) / (w / 2)) ** pw + (np.abs(v) / (h / 2)) ** pw
    inside = smoothstep(1.0 - dist, 0.0, 0.10)
    inside = inside * (arable[y0:y0 + 2 * r, x0:x0 + 2 * r] > 0.2) * LAND[y0:y0 + 2 * r, x0:x0 + 2 * r]
    if inside.max() <= 0:
        return
    sub = col[y0:y0 + 2 * r, x0:x0 + 2 * r]
    gr = n_c[y0:y0 + 2 * r, x0:x0 + 2 * r]
    gb = n_b[y0:y0 + 2 * r, x0:x0 + 2 * r]
    if kind == 0:     # ploughed or ripening field with furrows (they bend a little)
        base = FIELD_COLS[k % len(FIELD_COLS)] * (0.92 + 0.14 * rf.random())
        base = base * 0.62 + sub.mean(axis=(0, 1)) * 0.38                                # echo the surrounding land
        per = 2.6 + 1.2 * (k % 3)
        fur = 0.5 + 0.5 * np.sin((v + 0.5 * np.sin(u / 23.0 + ph1)) / per * 6.2832)
        grad = 0.5 + 0.5 * np.tanh((u * math.cos(ph2) + v * math.sin(ph2)) / max(w, h) * 2.6)
        pc = base[None, None, :] * ((0.90 + 0.16 * fur) * (0.90 + 0.20 * grad) * (1 + 0.05 * gr + 0.04 * gb))[..., None]
        pc[..., 1] *= (1 + 0.05 * gb)
    elif kind == 1:   # vineyard rows
        row = 0.5 + 0.5 * np.sin((v + 1.2 * np.sin(u / 13.0 + ph1)) / 5.0 * 6.2832)
        pc = np.broadcast_to(VINE_C, sub.shape).copy() * (0.80 + 0.30 * smoothstep(row, 0.4, 0.9) + 0.06 * gr)[..., None]
        pc += np.array((14, -4, -2), np.float32) * (row[..., None] > 0.85)
    else:             # olive grove, dotted
        gx = np.sin(u / 7.0 * 6.2832) * np.sin(v / 7.0 * 6.2832)
        dots = smoothstep(gx, 0.45, 0.8)
        pc = mix(np.broadcast_to(C(188, 176, 112), sub.shape).copy() * (1 + 0.05 * gr)[..., None], np.broadcast_to(OLIVE_C * 0.88, sub.shape), dots * 0.9)
    edge = smoothstep(1.0 - dist, 0.0, 0.22)
    pc = pc * (0.84 + 0.16 * edge[..., None])                 # darker hedgerow rim
    col[y0:y0 + 2 * r, x0:x0 + 2 * r] = sub + (pc - sub) * (inside * 0.74)[..., None]


nfield = 0
for p, (px_, py_) in POS_ALL:
    tier = p[6]
    nrad = (150 if tier == 1 else 110 if tier == 2 else 80)
    ncount = (34 if tier == 1 else 22 if tier == 2 else 12)
    base_ang = rf.uniform(-30, 30)
    for _ in range(ncount):
        rr_ = nrad * math.sqrt(rf.random()) + 14
        th = rf.uniform(0, 6.283)
        cx, cy = px_ + rr_ * math.cos(th), py_ + rr_ * math.sin(th) * 0.8
        if not (8 < cx < W - 8 and 8 < cy < H - 8) or arable[int(cy), int(cx)] < 0.3:
            continue
        kind = rf.choice([0, 0, 0, 1, 2], p=None) if LATF[int(cy), int(cx)] < 44 else 0
        if rr_ < 30:
            continue
        field_patch(cx, cy, rf.uniform(14, 52), rf.uniform(9, 34), base_ang + rf.choice([0, 0, 90, 20, -25]) + rf.normal(0, 6), int(kind), int(rf.integers(0, 99)))
        nfield += 1
# the broad valleys (Po, Nile, Rhone, Guadalquivir ...) get a faint patchwork of their own
for _ in range(1500):
    cx, cy = rf.uniform(30, W - 30), rf.uniform(30, H - 30)
    if arable[int(cy), int(cx)] < 0.55:
        continue
    field_patch(cx, cy, rf.uniform(12, 54), rf.uniform(9, 36), rf.uniform(-55, 55), int(rf.choice([0, 0, 0, 1, 2])), int(rf.integers(0, 99)))
    nfield += 1
print(f"  {nfield} field patches", flush=True)

# ---- lighting: hillshade over everything painted so far, plus a gentle valley-warmth
sh = np.clip(shade - 1.0, -0.6, 0.55)
col = col * (1 + 0.95 * sh)[..., None]
col += 5.0 * (sh * (sh > 0))[..., None] * np.array((1.0, 0.85, 0.5), np.float32)         # warm sunlit slopes
mtw = smoothstep(relief, 0.10, 0.38)
col = mix(col, np.broadcast_to(C(236, 218, 176), col.shape), np.clip(sh * 2.2, 0, 1) * mtw * 0.45)       # sunlit flank
col = mix(col, np.broadcast_to(C(86, 74, 88), col.shape), np.clip(-sh * 1.5, 0, 1) * mtw * (0.14 + 0.18 * smoothstep(hgt0, 0.3, 0.8)))           # shaded flank
col = np.clip(col, 0, 255)

# ---- the empire: a clear but painterly tint, a soft glow along the frontier, a cooler dimmer outside
print("empire ...", flush=True)
em = up(half_mask(G.EMPIRE, 1.3), W, H)
et = up(half_mask(G.EMPIRE_TRAJAN, 1.3), W, H)
inside = np.clip(em + 0.55 * et * (1 - em), 0, 1)
lum = (0.3 * col[..., 0] + 0.59 * col[..., 1] + 0.11 * col[..., 2])[..., None]
col = col + (lerp_ := (col * 0 + lum - col)) * (0.30 * inside)[..., None]             # slight desaturation inside
keep = (1 - 0.75 * valley_f - 0.35 * dmask) * (1 - 0.65 * smoothstep(relief, 0.15, 0.5))
tintn = 0.8 + 0.2 * smoothstep(fbm(W, H, 131, [140, 60], [1, .6]), -1, 1)
RED = C(206, 84, 62)
a = np.clip(0.30 * inside * keep * tintn, 0, 1)
col = mix(col, np.broadcast_to(RED, col.shape), a)
col = col * (1 + 0.04 * inside)[..., None]
outside = 1 - inside
col *= (1 - 0.07 * outside)[..., None] * np.array((0.98, 1.0, 1.03), np.float32)
g1 = gblur(np.clip(em + 0.55 * et * (1 - em), 0, 1)[::2, ::2], 14)
glow = np.clip((1 - g1 * 1.0) * 2.0, 0, 1) * np.clip(g1 * 2.2, 0, 1)   # peaks right at the border
glow = up(glow * 1.0, W, H)
glow_in = glow * inside
col = mix(col, np.broadcast_to(C(232, 120, 70), col.shape), np.clip(glow_in * 0.50, 0, 0.5) * (0.6 + 0.4 * keep))
col = mix(col, np.broadcast_to(C(250, 214, 140), col.shape), np.clip(glow_in ** 2 * 0.22, 0, 0.2))
col = np.clip(col, 0, 255)

# ---- rivers (tapering, soft banks, deltas with distributaries)
print("rivers ...", flush=True)
river_mask = Image.new("L", (W, H), 0)
river_ol = Image.new("L", (W, H), 0)
rmd, rod = ImageDraw.Draw(river_mask), ImageDraw.Draw(river_ol)


def river_line(sm, w, taper=True):
    n = len(sm)
    for i in range(1, n):
        wd = max(2.0, w * (0.2 + 0.28 * i / n)) if taper else w
        rod.line([sm[i - 1], sm[i]], fill=255, width=int(wd + 3))
        rmd.line([sm[i - 1], sm[i]], fill=255, width=int(round(wd)))
        r_ = wd / 2
        rod.ellipse([sm[i][0] - r_ - 1.5, sm[i][1] - r_ - 1.5, sm[i][0] + r_ + 1.5, sm[i][1] + r_ + 1.5], fill=255)
        rmd.ellipse([sm[i][0] - r_, sm[i][1] - r_, sm[i][0] + r_, sm[i][1] + r_], fill=255)


for nm, w, pts in G.RIVERS:
    sm = catmull([proj(*p) for p in pts], False, 6.0)
    river_line(wobble(sm, 1.4, zlib.crc32(nm.encode()) % 1000), w)
def bez(a0, a1, bow, n=24, wob=0.0):
    """Quadratic bezier from a0 to a1 bowed sideways by `bow` pixels (a meandering channel)."""
    a0, a1 = np.array(a0), np.array(a1)
    mid = (a0 + a1) / 2
    dv = a1 - a0
    nrm = np.array((-dv[1], dv[0])) / (np.linalg.norm(dv) + 1e-9)
    c = mid + nrm * bow
    return [tuple((1 - t) ** 2 * a0 + 2 * (1 - t) * t * c + t * t * a1) for t in np.linspace(0, 1, n)]


for nm, (apex, mouths, mpoly) in DELTAS.items():
    rr = np.random.default_rng(500 + len(mouths))
    a0 = proj(*apex)
    mpx = [proj(*mo) for mo in mouths]
    for k, mo in enumerate(mpx):
        main = k in (1, len(mpx) - 2) if nm == "nile" else True
        # the trunk leaves the apex, bows, then fans: S-shaped channels instead of straight rays
        dd_ = math.dist(a0, mo)
        bow = (-1) ** k * rr.uniform(0.10, 0.22) * dd_
        pts = bez(a0, mo, bow)
        river_line(wobble(pts, 2.2, 500 + k), 4.2 if main else 2.2, taper=False)
        if nm == "nile":                                  # each channel splits again just before the sea
            t = int(rr.integers(17, 20))
            river_line(wobble(bez(pts[t], (mo[0] + rr.uniform(-12, 12), mo[1] - 1), rr.uniform(-4, 4), 8), 0.8, 800 + k), 1.3, taper=False)
        # a fork part-way down feeds the neighbouring mouth, and a thin canal runs off the side
        if k + 1 < len(mpx) and rr.random() < 0.85 and dd_ > 60:
            t = int(rr.integers(9, 15))
            fk = bez(pts[t], mpx[k + 1], -bow * 0.5, 14)
            river_line(wobble(fk, 1.2, 600 + k), 2.0, taper=False)
        if nm == "nile":
            for q in range(2):
                t = int(rr.integers(8, 18))
                tgt = (pts[t][0] + rr.uniform(-34, 34), min(pts[t][1] + rr.uniform(14, 34), mo[1] - 2))
                river_line(wobble(bez(pts[t], tgt, rr.uniform(-6, 6), 10), 1.0, 700 + k * 3 + q), 1.4, taper=False)
rm = np.asarray(river_mask.filter(ImageFilter.GaussianBlur(0.7)), np.float32) / 255
ro = np.asarray(river_ol.filter(ImageFilter.GaussianBlur(1.6)), np.float32) / 255
RIV_BANK, RIV_BODY, RIV_HI = C(70, 118, 86), C(74, 142, 184), C(142, 200, 222)
col = mix(col, np.broadcast_to(RIV_BANK, col.shape), ro * 0.55 * (1 - 0.6 * dmask) * LAND)
col = mix(col, np.broadcast_to(RIV_BODY, col.shape), rm * LAND)
core = np.asarray(river_mask.filter(ImageFilter.MinFilter(5)).filter(ImageFilter.GaussianBlur(1.0)), np.float32) / 255
col = mix(col, np.broadcast_to(RIV_HI, col.shape), core * 0.45 * LAND)

# ---- roads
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
    rdd.line([(x + 1, y + 1.5) for x, y in sm], fill=255, width=5, joint="curve")
    rld.line(sm, fill=255, width=3, joint="curve")
rdk = np.asarray(road_dark.filter(ImageFilter.GaussianBlur(1.1)), np.float32) / 255
rlt = np.asarray(road_lite.filter(ImageFilter.GaussianBlur(0.7)), np.float32) / 255
col = mix(col, np.broadcast_to(C(104, 78, 52), col.shape), rdk * 0.42 * LAND * (1 - rlt))
col = mix(col, np.broadcast_to(C(236, 224, 188), col.shape), rlt * 0.80 * LAND * (1 - 0.3 * dmask))

# ---- coast: wet sand, a soft dark rim
b_l = gblur(mw, 2.4)
beach = (1 - smoothstep(b_l, 0.6, 0.97)) * 0.55
col = mix(col, np.broadcast_to(C(240, 224, 176), col.shape), beach * (1 - 0.3 * marsh))
rim = np.clip((1 - smoothstep(gblur(mw, 1.3), 0.52, 0.92)), 0, 1) * land_a
col = mix(col, np.broadcast_to(C(92, 70, 44), col.shape), rim * 0.55)

# ------------------------------------------------------------------ sea
print("sea ...", flush=True)
lh = np.asarray(Image.fromarray((mw * 255).clip(0, 255).astype(np.uint8)).resize((HW, HH), Image.BOX), np.float32) / 255
b2 = up(gblur(lh, 9), W, H)
b3 = up(gblur(lh, 30), W, H)
b4 = up(gblur(lh, 90), W, H)
b1 = gblur(mw, 5.0)
shallow = np.clip(b1 * 2.2, 0, 1) * 0.34 + np.clip(b2 * 2.0, 0, 1) * 0.34 + np.clip(b3 * 1.6, 0, 1) * 0.22 + np.clip(b4 * 1.2, 0, 1) * 0.10
sw = fbm(W, H, 141, [260, 110, 50], [1, .7, .4])
shallow = np.clip(shallow + 0.05 * sw, 0, 1)
DEEP, MID, SHAL, LAG = C(22, 66, 112), C(36, 108, 156), C(84, 182, 196), C(150, 218, 204)
t = (shallow ** 0.9)
sea = mix(np.broadcast_to(DEEP, (H, W, 3)).copy(), np.broadcast_to(MID, (H, W, 3)), smoothstep(t, 0.0, 0.42))
sea = mix(sea, np.broadcast_to(SHAL, (H, W, 3)), smoothstep(t, 0.30, 0.78))
sea = mix(sea, np.broadcast_to(LAG, (H, W, 3)), smoothstep(t, 0.74, 1.0) * 0.7)
sea *= (1 + 0.045 * sw + 0.03 * fbm(W, H, 142, [24, 10], [1, .6]))[..., None]
# swell: faint long bands, and short choppy crests
swl = brush(W, H, 143, 12, 120, 9)
sea = mix(sea, np.broadcast_to(C(120, 176, 204), sea.shape), smoothstep(swl, 1.0, 2.2) * 0.16 * (1 - t))
cr = brush(W, H, 144, 0, 12, 4)
crest = smoothstep(cr, 1.35, 2.3) * (1 - 0.55 * t)
sea = mix(sea, np.broadcast_to(C(188, 224, 236), sea.shape), crest * 0.13)
# caustic-like lace in the shallows
lace = np.abs(fbm(W, H, 145, [26, 12], [1, .7]))
sea = mix(sea, np.broadcast_to(C(190, 238, 226), sea.shape), (1 - smoothstep(lace, 0.0, 0.10)) * 0.20 * smoothstep(t, 0.55, 0.95))
# coast foam: a broken white wash plus a second, fainter line
fn = fbm(W, H, 146, [10, 4, 2], [1, .8, .5])
bw = gblur(mw, 2.0)
wash = smoothstep(bw, 0.03, 0.32) * (1 - land_a)
foam1 = wash * np.clip(0.55 + 0.55 * fn, 0, 1)
sea = mix(sea, np.broadcast_to(C(246, 252, 250), sea.shape), np.clip(foam1, 0, 1) * 0.78)
b7 = gblur(mw, 8.0)
ring = np.exp(-(((b7 - 0.2) / 0.035) ** 2)) * (1 - land_a)
sea = mix(sea, np.broadcast_to(C(224, 242, 244), sea.shape), ring * np.clip(0.3 + 0.6 * fn, 0, 1) * 0.5)
ring2 = np.exp(-(((gblur(lh, 7)[::1, ::1].repeat(2, 0).repeat(2, 1) if False else b2) - 0.2) / 0.03) ** 2) * (1 - land_a)
sea = np.clip(sea, 0, 255)

# ------------------------------------------------------------------ combine
print("compose ...", flush=True)
out = sea * (1 - land_a)[..., None] + col * land_a[..., None]
# empire frontier line
emp_mask = Image.new("L", (W, H), 0)
epx = shape_px(G.EMPIRE, amp=1.2, seed=7, step=6.0)
ImageDraw.Draw(emp_mask).line(epx + [epx[0]], fill=255, width=4, joint="curve")
land_in = np.asarray(land_bin.filter(ImageFilter.MinFilter(5)), np.float32) / 255
border = np.asarray(emp_mask.filter(ImageFilter.GaussianBlur(0.8)), np.float32) / 255 * land_in
out = mix(out, np.broadcast_to(C(128, 34, 30), out.shape), border * 0.78)
tr_mask = Image.new("L", (W, H), 0)
trp = shape_px(G.EMPIRE_TRAJAN, amp=1.2, seed=8, step=6.0)
ImageDraw.Draw(tr_mask).line(trp + [trp[0]], fill=255, width=3, joint="curve")
e1_fill = Image.new("L", (W, H), 0)
ImageDraw.Draw(e1_fill).polygon(epx, fill=255)
e1_fill = np.asarray(e1_fill.filter(ImageFilter.MaxFilter(9)), np.float32) / 255
tr_line = np.asarray(tr_mask.filter(ImageFilter.GaussianBlur(0.8)), np.float32) / 255 * land_in * (1 - e1_fill)
out = mix(out, np.broadcast_to(C(150, 60, 42), out.shape), tr_line * 0.6)
img = Image.fromarray(np.clip(out, 0, 255).astype(np.uint8), "RGB")

# ------------------------------------------------------------------ ships and caravans (sparse, varied)
print("ships ...", flush=True)
SS = 3


def ship_tile(s, flip, sail_col, seed):
    """A Roman merchantman / bireme with oars, a striped square sail, a curved hull with an up-swept stern, a ram,
    a shadow and a foamy wake, drawn at 4x and shrunk (RGBA tile)."""
    SSx = 4
    w_, h_ = int(190 * s), int(130 * s)
    t = Image.new("RGBA", (w_ * SSx, h_ * SSx), (0, 0, 0, 0))
    d = ImageDraw.Draw(t)
    k = SSx * s * 1.6
    cx, cy = w_ * SSx * 0.5, h_ * SSx * 0.64
    P2 = lambda u, v: (cx + u * k, cy + v * k)
    L = lambda pts: [P2(*p) for p in pts]
    d.polygon(L([(-34, 6), (-6, 10), (30, 6), (40, 3), (22, 12), (-20, 13)]), fill=(24, 70, 104, 95))          # shadow on the water
    hull = [(-27, -5.5), (-30, -9), (-29, -13), (-26, -9), (-20, -1.5), (-8, 2.8), (10, 2.8), (22, -0.5), (29, -3), (33, -2.4), (30, -5), (27, -5.5)]
    d.polygon(L(hull), fill=(116, 70, 40, 255), outline=(52, 32, 20, 255))
    d.polygon(L([(-26, -5.5), (27, -5.5), (22, -0.5), (10, 2.8), (-8, 2.8), (-20, -1.5)]), fill=(84, 50, 30, 255))     # lower hull in shade
    d.line(L([(-27, -5.2), (28, -5.2)]), fill=(222, 178, 100, 255), width=max(1, int(k * 0.9)))                  # gunwale
    d.line(L([(-24, -3.4), (22, -3.4)]), fill=(168, 38, 36, 255), width=max(1, int(k * 0.7)))                    # painted band
    d.line(L([(-30, -9), (-31, -15)]), fill=(70, 44, 26, 255), width=max(1, int(k * 1.1)))                         # up-swept stern post
    d.ellipse([cx + (-33 * k), cy + (-17.5 * k), cx + (-29 * k), cy + (-13.5 * k)], fill=(226, 190, 96, 255))   # stern ornament
    d.polygon(L([(29, -3), (35, -1.4), (29, -1.2)]), fill=(200, 168, 96, 255))                                  # ram
    for q in range(-4, 4):                                                                                       # oars
        x = q * 6.0 - 2
        d.line(L([(x, -2.5), (x - 4.5, 8.5)]), fill=(214, 184, 128, 255), width=max(1, int(k * 0.55)))
    d.line(L([(-1, -5.5), (-1, -36)]), fill=(76, 50, 30, 255), width=max(1, int(k * 1.2)))                         # mast
    d.line(L([(-15, -33), (13, -33)]), fill=(76, 50, 30, 255), width=max(1, int(k * 1.0)))                         # yard
    sail = [(-14, -32.5), (12.5, -32.5), (14.5, -11), (-16, -11)]
    d.polygon(L(sail), fill=sail_col + (255,), outline=(96, 50, 40, 255))
    for yy in (-26, -19):                                                                                         # reef bands / stripes
        d.line(L([(-15, yy), (13.5, yy)]), fill=(240, 226, 184, 255), width=max(1, int(k * 1.3)))
    d.line(L([(-1, -32), (-1, -11.5)]), fill=(120, 70, 56, 200), width=max(1, int(k * 0.5)))
    d.line(L([(13, -32.5), (24, -6)]), fill=(70, 46, 28, 255), width=max(1, int(k * 0.4)))                          # forestay
    for u in (-38, -50, -62):                                                                                    # wake
        d.arc([cx + (u - 11) * k, cy + 1 * k, cx + (u + 11) * k, cy + 9 * k], 200, 340, fill=(240, 250, 250, 190), width=max(1, int(k * 0.8)))
    d.arc([cx + 30 * k, cy + 0 * k, cx + 44 * k, cy + 9 * k], 200, 330, fill=(240, 250, 250, 190), width=max(1, int(k * 0.8)))
    t = t.resize((w_, h_), Image.LANCZOS)
    return t.transpose(Image.FLIP_LEFT_RIGHT) if flip else t


SHIPS = [(14.5, 35.0, 1.0, 0), (4.5, 38.6, 0.9, 1), (21.0, 36.0, 1.1, 0), (31.5, 33.3, 1.0, 1), (25.0, 38.2, 0.8, 0),
         (15.7, 42.7, 0.8, 1), (-8.6, 45.5, 1.1, 0), (3.6, 54.6, 1.0, 1), (34.2, 43.0, 0.9, 0), (-3.5, 36.2, 0.8, 1),
         (24.5, 33.8, 0.9, 0), (19.6, 55.8, 0.85, 1), (11.2, 39.6, 0.85, 0)]
sail_cols = [(176, 44, 44), (214, 200, 160), (176, 44, 44), (196, 150, 70)]
for i, (lo, la, s, fl) in enumerate(SHIPS):
    x, y = proj(lo, la)
    xi, yi = int(x), int(y)
    if LAND[yi - 60:yi + 20:6, xi - 70:xi + 70:6].any():
        continue
    tile = ship_tile(s, fl, sail_cols[i % len(sail_cols)], i)
    img.paste(tile, (int(x - tile.width / 2), int(y - tile.height * 0.64)), tile)

def camel_tile(s, flip, load, k0):
    """A dromedary in profile (hump, curved neck, jointed legs, tail, optional pack), drawn at 4x and shrunk."""
    SSx = 4
    w_, h_ = int(40 * s), int(34 * s)
    t = Image.new("RGBA", (w_ * SSx, h_ * SSx), (0, 0, 0, 0))
    d = ImageDraw.Draw(t)
    k = SSx * s * 1.55
    cx, cy = w_ * SSx * 0.46, h_ * SSx * 0.80
    P2 = lambda u, v: (cx + u * k, cy + v * k)
    L = lambda pts: [P2(*p) for p in pts]
    fur, dark, light = (150, 104, 62, 255), (104, 70, 40, 255), (190, 144, 92, 255)
    d.ellipse([*P2(-11, 3.2), *P2(10, 6.2)], fill=(150, 118, 76, 150))                                            # ground shadow
    for (hx, kx, fx, ph) in ((-6.5, -7.2, -8.2, 0), (-4.4, -4.6, -5.0, 1), (3.4, 3.8, 3.2, 1), (5.6, 6.4, 6.9, 0)):
        col_ = dark if ph else fur
        d.line(L([(hx, -1.5), (kx, 2.2), (fx, 5.0)]), fill=col_, width=max(1, int(k * 1.25)), joint="curve")
        d.ellipse([*P2(fx - 0.9, 4.3), *P2(fx + 1.0, 5.4)], fill=dark)
    body = [(-9.2, -2.6), (-8.6, -5.4), (-6.6, -6.7), (-4.6, -9.0), (-3.0, -10.3), (-1.8, -8.6), (-0.4, -6.9), (2.6, -6.6), (4.6, -7.4),
            (5.6, -9.6), (6.8, -12.4), (7.6, -14.2), (8.6, -14.6), (11.4, -13.4), (11.9, -12.3), (10.6, -11.6), (8.8, -11.3), (7.6, -9.4),
            (6.6, -6.8), (6.4, -3.8), (4.8, -1.3), (-2.0, -1.0), (-7.4, -1.2)]
    d.polygon(L(body), fill=fur, outline=(80, 52, 30, 255))
    d.polygon(L([(-8.6, -5.4), (-6.6, -6.7), (-4.6, -9.0), (-3.0, -10.3), (-2.4, -8.0), (-5.0, -5.4)]), fill=light)    # sunlit hump
    d.polygon(L([(-7.4, -1.2), (-2.0, -1.0), (4.8, -1.3), (6.4, -3.8), (-1, -3.2), (-8.4, -2.8)]), fill=dark)           # belly in shade
    d.line(L([(-9.0, -3.0), (-10.4, -0.4), (-10.0, 1.8)]), fill=dark, width=max(1, int(k * 0.8)), joint="curve")           # tail
    d.ellipse([*P2(10.0, -13.9), *P2(10.9, -13.0)], fill=(30, 20, 14, 255))                                              # eye
    if load:
        d.polygon(L([(-5.6, -9.6), (-0.6, -9.2), (-0.6, -5.6), (-5.8, -6.0)]), fill=(168, 52, 44, 255), outline=(80, 30, 26, 255))
        d.line(L([(-5.6, -8.0), (-0.6, -7.6)]), fill=(232, 214, 168, 255), width=max(1, int(k * 0.8)))
    t = t.resize((w_, h_), Image.LANCZOS)
    return t.transpose(Image.FLIP_LEFT_RIGHT) if flip else t


def caravan(img, pts, s=1.0):
    for i, (x, y) in enumerate(pts):
        tile = camel_tile(s, False, i % 2 == 0, i)
        img.paste(tile, (int(x - tile.width * 0.46), int(y - tile.height * 0.80)), tile)


for lo, la, lo2, la2, n in [(14.0, 29.4, 18.5, 29.0, 6), (-1.0, 29.0, 2.5, 29.8, 5), (36.8, 30.4, 40.5, 29.4, 6), (22.0, 28.0, 26.0, 28.8, 5)]:
    (x0, y0), (x1, y1) = proj(lo, la), proj(lo2, la2)
    pts = [(x0 + (x1 - x0) * i / (n - 1) + 4 * math.sin(i * 1.7), y0 + (y1 - y0) * i / (n - 1) + 3 * math.cos(i * 1.3)) for i in range(n)]
    pts = [p for p in pts if LAND[int(p[1]), int(p[0])] and desert_f[int(p[1]), int(p[0])] > 0.5]
    if pts:
        caravan(img, pts, 1.2)

# ------------------------------------------------------------------ light grading, vignette and thin frame (no text)
print("finish ...", flush=True)
arr = np.asarray(img, np.float32)
sunx = np.linspace(1.06, 0.95, W, dtype=np.float32)[None, :]
suny = np.linspace(1.05, 0.95, H, dtype=np.float32)[:, None]
arr *= (sunx * suny)[..., None]
bl = gblur(arr.mean(axis=2), 22.0)
arr += ((bl - bl.mean()) * 0.10)[..., None]
arr = (arr - 128) * 1.06 + 128
grain = fbm(W, H, 151, [2.0, 1.1], [1, .8])
arr *= (1 + 0.010 * grain)[..., None]
# Crop to the campaign area (the owner does not want campaigns beyond ~41.5E, south of ~24.8N or north of 58N).
W0, H0 = W, H
CROP_X0, CROP_Y0 = 0, int(round((LATTOP - 58.0) * H0 / LATSPAN))
CROP_X1, CROP_Y1 = int(round((41.5 + 12.0) * W0 / 60.0)), int(round((LATTOP - 24.8) * H0 / LATSPAN))
arr = arr[CROP_Y0:CROP_Y1, CROP_X0:CROP_X1]
W, H = arr.shape[1], arr.shape[0]
EXT = {"west": -12, "east": 41.5, "south": 24.8, "north": 58}


def proj(lon, lat):
    return ((lon + 12.0) * W0 / 60.0 - CROP_X0, (LATTOP - lat) * H0 / LATSPAN - CROP_Y0)


xs = np.minimum(np.arange(W), W - 1 - np.arange(W))[None, :]
ys = np.minimum(np.arange(H), H - 1 - np.arange(H))[:, None]
dist = np.minimum(xs, ys).astype(np.float32)
f = np.clip(dist / 300.0, 0, 1)
vig = 1 - f * f * (3 - 2 * f)
blot = fbm(W, H, 152, [320, 90], [1, .5])
PARCH = np.array((104, 74, 40), np.float32)
al = np.clip(0.50 * vig ** 1.3 * (1 + 0.12 * blot), 0, 0.8)
arr = arr * (1 - al[..., None]) + (PARCH * 0.85 + arr * 0.15) * al[..., None]
img = Image.fromarray(np.clip(arr, 0, 255).astype(np.uint8), "RGB")
fr = Image.new("RGB", (W, H), (226, 206, 160))
mask = Image.new("L", (W, H), 255)
ImageDraw.Draw(mask).rectangle([30, 30, W - 31, H - 31], fill=0)
fr_arr = np.asarray(fr, np.float32) * (1 + 0.04 * np.clip(blot[..., None], -1, 1))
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
LIMIT = 2_600_000 - 20_000
for q in range(90, 40, -2):
    img.save(jpg, "JPEG", quality=q, optimize=True, progressive=True, subsampling=2)
    if jpg.stat().st_size <= LIMIT:
        break
print(f"jpeg quality {q}: {jpg.stat().st_size} B", flush=True)

places = []
for pid, en, pl, lo, la, kind, tier in PLACES:
    x, y = proj(lo, la)
    if not (50 <= x < W - 50 and 50 <= y < H - 50):
        print(f"  dropped (outside the cropped map): {pid}", flush=True)
        continue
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
if os.environ.get("EMPIRE_LANDDUMP"):
    np.save(os.environ["EMPIRE_LANDDUMP"], LAND)
