"""img/empire-map.jpg (4096x2304) + empire-cities.json: the big Imperium map of Europe, North Africa and the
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
    ld.polygon(shape_px(pts, seed=300 + k, amp=1.0, step=5.0), fill=255 if nm in ("mareotis",) else 0)
for k, (nm, pts) in enumerate(DELTA_LOBES.items()):
    ld.polygon(shape_px(pts, seed=400 + k, amp=2.5, step=5.0), fill=255)

# richer coast: the whole mask is domain-warped by fine multi-octave noise (a few pixels), then re-thresholded
LAND0 = np.asarray(land, np.float32) / 255
m = gblur(LAND0, 1.0)
wdx = 2.2 * fbm(W, H, 61, [30, 13, 6, 3], [.6, .8, .7, .5])
wdy = 2.2 * fbm(W, H, 62, [30, 13, 6, 3], [.6, .8, .7, .5])
mw = warp(m, wdx, wdy)
mw = gblur(mw, 0.7)
LAND = mw > 0.5
land_a = smoothstep(mw, 0.42, 0.58)                  # anti-aliased land alpha
land_bin = Image.fromarray((LAND * 255).astype(np.uint8))
land_half = np.asarray(Image.fromarray((LAND * 255).astype(np.uint8)).resize((HW, HH), Image.BOX), np.float32) / 255
del m, wdx, wdy

# ------------------------------------------------------------------ terrain fields (half resolution)
print("terrain ...", flush=True)
lon = (-12 + (np.arange(HW)[None, :] + 0.5) / HW * 60).astype(np.float32) * np.ones((HH, 1), np.float32)
lat = (60 - (np.arange(HH)[:, None] + 0.5) / HH * 33).astype(np.float32) * np.ones((1, HW), np.float32)


def hnoise(scale, seed):
    return noise(scale, seed)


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
hgt0 = up(height, W, H)
veg_f = np.clip(up(veg, W, H), 0, 1)
desert_f = np.clip(up(desert, W, H), 0, 1)
valley_f = np.clip(up(valley, W, H), 0, 1)
forest_f = np.clip(up(forest, W, H), 0, 1)
snow_f = up(snow_h, W, H)
LATF = (60 - (np.arange(H, dtype=np.float32)[:, None] + 0.5) / H * 33) * np.ones((1, W), np.float32)
LONF = (-12 + (np.arange(W, dtype=np.float32)[None, :] + 0.5) / W * 60) * np.ones((H, 1), np.float32)

print("relief ...", flush=True)
rid = np.abs(fbm(W, H, 71, [150, 66, 30, 14, 7], [1, .8, .6, .4, .25]))
ridge = np.clip(1.0 - rid * 1.15, 0, 1) ** 1.7                      # sharp branching crests
roll = fbm(W, H, 72, [180, 80, 36, 16], [1, .7, .5, .3])
mt = np.clip(hgt0 * 2.4, 0, 1)
relief = hgt0 * (0.50 + 0.85 * ridge * mt + 0.25 * roll * mt) + 0.030 * roll * (1 - mt * 0.6) + 0.012 * fbm(W, H, 73, [22, 9])
relief = np.clip(relief, -0.05, 1.4)
shade = hillshade(relief, z=22.0)
slope = np.hypot(*np.gradient(relief)) * 22.0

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
rk = smoothstep(relief * 1.0 + 0.04 * rockn, 0.22, 0.55) * 0.75 + smoothstep(slope, 0.25, 0.8) * 0.5 * smoothstep(hgt0, 0.1, 0.35)
rk = np.clip(rk, 0, 1)
rockc = mix(np.broadcast_to(ROCK_L, (H, W, 3)).copy(), np.broadcast_to(ROCK_D, (H, W, 3)), smoothstep(ridge, 0.3, 1.0) * 0.5 + 0.25 * rockn)
col = mix(col, rockc, rk * (1 - 0.35 * dmask))
snow_a = smoothstep(relief * (0.7 + 0.5 * (snow_f > 0.75)) + 0.05 * rockn + 0.12 * (snow_f - 0.8), 0.70, 0.86) * (snow_f > 0.6)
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
    "nile": ((31.2, 30.25), [(30.35, 31.47), (30.75, 31.5), (31.15, 31.57), (31.5, 31.55), (31.85, 31.45), (32.2, 31.28)],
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
    a = math.radians(angd)
    ca, sa = math.cos(a), math.sin(a)
    r = int(math.hypot(w, h) / 2) + 3
    x0, y0 = int(cx) - r, int(cy) - r
    if x0 < 8 or y0 < 8 or x0 + 2 * r > W - 8 or y0 + 2 * r > H - 8:
        return
    yy_, xx_ = np.mgrid[y0:y0 + 2 * r, x0:x0 + 2 * r].astype(np.float32)
    u = (xx_ - cx) * ca + (yy_ - cy) * sa
    v = -(xx_ - cx) * sa + (yy_ - cy) * ca
    inside = smoothstep(-(np.abs(u) - w / 2), 0, 1.4) * smoothstep(-(np.abs(v) - h / 2), 0, 1.4)
    inside = inside * (arable[y0:y0 + 2 * r, x0:x0 + 2 * r] > 0.2) * LAND[y0:y0 + 2 * r, x0:x0 + 2 * r]
    if inside.max() <= 0:
        return
    sub = col[y0:y0 + 2 * r, x0:x0 + 2 * r]
    if kind == 0:     # ploughed or ripening field with furrows
        base = FIELD_COLS[k % len(FIELD_COLS)] * (0.94 + 0.12 * rf.random())
        fur = 0.5 + 0.5 * np.sin(v / (2.6 + 1.2 * (k % 3)) * 6.2832)
        pc = base[None, None, :] * (0.93 + 0.12 * fur[..., None])
    elif kind == 1:   # vineyard rows
        row = 0.5 + 0.5 * np.sin(v / 5.0 * 6.2832)
        pc = np.broadcast_to(VINE_C, sub.shape).copy() * (0.80 + 0.30 * smoothstep(row, 0.4, 0.9))[..., None]
        pc += np.array((14, -4, -2), np.float32) * (row[..., None] > 0.85)
    else:             # olive grove, dotted
        gx = np.sin(u / 7.0 * 6.2832) * np.sin(v / 7.0 * 6.2832)
        dots = smoothstep(gx, 0.45, 0.8)
        pc = mix(np.broadcast_to(C(188, 176, 112), sub.shape).copy(), np.broadcast_to(OLIVE_C * 0.88, sub.shape), dots * 0.9)
    edge = smoothstep(-(np.abs(u) - w / 2), 0, 2.4) * smoothstep(-(np.abs(v) - h / 2), 0, 2.4)
    pc = pc * (0.85 + 0.15 * edge[..., None])                 # darker hedgerow rim
    col[y0:y0 + 2 * r, x0:x0 + 2 * r] = sub + (pc - sub) * (inside * 0.82)[..., None]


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
        field_patch(cx, cy, rf.uniform(16, 44), rf.uniform(10, 28), base_ang + rf.choice([0, 0, 90, 20, -25]) + rf.normal(0, 6), int(kind), int(rf.integers(0, 99)))
        nfield += 1
# the broad valleys (Po, Nile, Rhone, Guadalquivir ...) get a faint patchwork of their own
for _ in range(1500):
    cx, cy = rf.uniform(30, W - 30), rf.uniform(30, H - 30)
    if arable[int(cy), int(cx)] < 0.55:
        continue
    field_patch(cx, cy, rf.uniform(14, 40), rf.uniform(10, 26), rf.uniform(-40, 40), int(rf.choice([0, 0, 0, 1, 2])), int(rf.integers(0, 99)))
    nfield += 1
print(f"  {nfield} field patches", flush=True)

# ---- lighting: hillshade over everything painted so far, plus a gentle valley-warmth
sh = np.clip(shade - 1.0, -0.6, 0.55)
col = col * (1 + 0.95 * sh)[..., None]
col += 5.0 * (sh * (sh > 0))[..., None] * np.array((1.0, 0.85, 0.5), np.float32)         # warm sunlit slopes
col = np.clip(col, 0, 255)

# ---- the empire: a clear but painterly tint, a soft glow along the frontier, a cooler dimmer outside
print("empire ...", flush=True)
em = up(half_mask(G.EMPIRE, 1.3), W, H)
et = up(half_mask(G.EMPIRE_TRAJAN, 1.3), W, H)
inside = np.clip(em + 0.55 * et * (1 - em), 0, 1)
lum = (0.3 * col[..., 0] + 0.59 * col[..., 1] + 0.11 * col[..., 2])[..., None]
col = col + (lerp_ := (col * 0 + lum - col)) * (0.30 * inside)[..., None]             # slight desaturation inside
keep = 1 - 0.75 * valley_f - 0.35 * dmask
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
for nm, (apex, mouths, mpoly) in DELTAS.items():
    for k, mo in enumerate(mouths):
        a0, a1 = proj(*apex), proj(*mo)
        mid = ((a0[0] + a1[0]) / 2 + (k % 2 * 2 - 1) * 5, (a0[1] + a1[1]) / 2)
        sm = catmull([a0, mid, a1], False, 5.0)
        river_line(wobble(sm, 1.3, 500 + k), 2.6, taper=False)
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
    """A small trading ship / trireme with a wake, drawn at 3x and shrunk (RGBA tile)."""
    w_, h_ = int(120 * s), int(80 * s)
    t = Image.new("RGBA", (w_ * SS, h_ * SS), (0, 0, 0, 0))
    d = ImageDraw.Draw(t)
    k = SS * s
    cx, cy = w_ * SS * 0.5, h_ * SS * 0.62
    P2 = lambda u, v: (cx + u * k, cy + v * k)
    d.polygon([P2(-30, 6), P2(8, 9), P2(36, 4), P2(14, 12), P2(-22, 12)], fill=(48, 110, 142, 110))
    for q in range(-3, 4):
        d.line([P2(q * 6.5, 2), P2(q * 6.5 - 4, 9)], fill=(92, 62, 40, 255), width=max(1, int(k * 0.9)))
    d.polygon([P2(-24, -2), P2(24, -2), P2(30, -9), P2(26, -1), P2(18, 5), P2(-18, 5), P2(-26, 0)], fill=(104, 64, 38, 255), outline=(60, 38, 24, 255))
    d.line([P2(-22, -0.5), P2(25, -0.5)], fill=(214, 172, 96, 255), width=max(1, int(k * 1.2)))
    d.line([P2(0, -2), P2(0, -30)], fill=(70, 46, 28, 255), width=max(1, int(k * 1.4)))
    d.polygon([P2(-13, -28), P2(13, -28), P2(15, -9), P2(-15, -9)], fill=sail_col + (255,), outline=(86, 40, 34, 255))
    d.line([P2(-14, -19), P2(14, -19)], fill=(238, 222, 176, 255), width=max(1, int(k * 1.5)))
    for u in (-34, -44, -54):
        d.arc([cx + (u - 10) * k, cy + 1 * k, cx + (u + 10) * k, cy + 9 * k], 200, 340, fill=(236, 248, 248, 150), width=max(1, int(k * 0.9)))
    t = t.resize((w_, h_), Image.LANCZOS)
    return t.transpose(Image.FLIP_LEFT_RIGHT) if flip else t


SHIPS = [(14.5, 35.0, 1.0, 0), (4.5, 38.6, 0.9, 1), (21.0, 36.0, 1.1, 0), (31.5, 33.3, 1.0, 1), (25.0, 38.2, 0.8, 0),
         (15.7, 42.7, 0.8, 1), (-8.6, 45.5, 1.1, 0), (3.6, 54.6, 1.0, 1), (34.2, 43.0, 0.9, 0), (-3.5, 36.2, 0.8, 1),
         (24.5, 33.8, 0.9, 0), (19.6, 55.8, 0.85, 1), (11.2, 39.6, 0.85, 0)]
sail_cols = [(176, 44, 44), (214, 200, 160), (176, 44, 44), (196, 150, 70)]
for i, (lo, la, s, fl) in enumerate(SHIPS):
    x, y = proj(lo, la)
    xi, yi = int(x), int(y)
    if LAND[yi - 40:yi + 14:6, xi - 40:xi + 40:6].any():
        continue
    tile = ship_tile(s, fl, sail_cols[i % len(sail_cols)], i)
    img.paste(tile, (int(x - tile.width / 2), int(y - tile.height * 0.62)), tile)

CAMEL = (96, 66, 40)


def caravan(img, pts, s=1.0):
    d = ImageDraw.Draw(img)
    for (x, y) in pts:
        u = s
        d.ellipse([x - 7 * u, y + 1.5 * u, x + 8 * u, y + 5 * u], fill=(170, 134, 88))
        d.rectangle([x - 4 * u, y - 1 * u, x - 3 * u, y + 4 * u], fill=CAMEL)
        d.rectangle([x + 3 * u, y - 1 * u, x + 4 * u, y + 4 * u], fill=CAMEL)
        d.ellipse([x - 6 * u, y - 5 * u, x + 5 * u, y + 1 * u], fill=CAMEL)
        d.line([(x + 4 * u, y - 3 * u), (x + 7 * u, y - 7 * u)], fill=CAMEL, width=max(1, int(1.6 * u)))
        d.ellipse([x + 6 * u, y - 8.5 * u, x + 9 * u, y - 6 * u], fill=CAMEL)


for lo, la, lo2, la2, n in [(14.0, 29.4, 18.5, 29.0, 6), (-1.0, 29.0, 2.5, 29.8, 5), (36.8, 30.4, 40.5, 29.4, 6), (22.0, 28.0, 26.0, 28.8, 5)]:
    (x0, y0), (x1, y1) = proj(lo, la), proj(lo2, la2)
    pts = [(x0 + (x1 - x0) * i / (n - 1) + 4 * math.sin(i * 1.7), y0 + (y1 - y0) * i / (n - 1) + 3 * math.cos(i * 1.3)) for i in range(n)]
    pts = [p for p in pts if LAND[int(p[1]), int(p[0])] and desert_f[int(p[1]), int(p[0])] > 0.5]
    if pts:
        caravan(img, pts, 1.15)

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
if os.environ.get("EMPIRE_LANDDUMP"):
    np.save(os.environ["EMPIRE_LANDDUMP"], LAND)
