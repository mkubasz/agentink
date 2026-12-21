"""img/world-map.jpg (2688x1512, drawn at 2x): painterly parchment map of a Roman province. Original, fully procedural (Pillow + numpy).
Peninsula with a harbour, paved roads with milestones, river + arched bridges, aqueduct, walled towns, castra,
cypress / umbrella pines / olive groves / vineyards, lighthouse, triremes, compass rose, SPQR cartouche.
Six clear site patches (the app pins its project cards there). Run: python map.py <out.jpg>"""
import sys, pathlib, math, random
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import numpy as np
from PIL import Image, ImageDraw, ImageFilter
from lib import hx
import map_paint as P_

W, H, S = 1344, 756, 2
R = random.Random(19)
# six open sites (percent of the image): (39,19) (17,28) (61,31) (22,65) (44,60) (65,70)
SITES = [(round(W*x/100), round(H*y/100)) for x, y in ((39, 19), (17, 28), (61, 31), (22, 65), (44, 60), (65, 70))]
PRX, PRY = 100, 56                      # patch half sizes (200 px = ~15% of the width)
INK = hx('4a3524'); INK2 = hx('6a5236')

# ---------------------------------------------------------------- noise helpers
def smooth_noise(scale, seed):
    r = np.random.default_rng(seed)
    g = r.standard_normal((H//scale + 3, W//scale + 3)).astype(np.float32)
    im = Image.fromarray(g, 'F').resize((W + 2*scale, H + 2*scale), Image.BICUBIC)
    return np.asarray(im)[:H, :W]

def fbm(seed):
    v = sum(smooth_noise(s, seed + s) * w for s, w in ((200, 1.0), (80, .55), (36, .28), (14, .12)))
    return v / v.std()

def blur(a, s):
    return np.asarray(Image.fromarray((a*255).astype(np.uint8)).filter(ImageFilter.GaussianBlur(s))).astype(np.float32)/255

yy, xx = np.mgrid[0:H, 0:W].astype(np.float32)

# ---------------------------------------------------------------- land shape
coast = 1085 + 38*np.sin(yy/75 + 1) + 22*np.sin(yy/23)
coast = np.where(yy > 610, coast - (yy - 610)*1.25, coast)
coast = np.where(yy < 70, coast + (70 - yy)*0.0, coast)
land_f = (coast - xx) + 16*fbm(3)
bay = ((xx - 1010)/150)**2 + ((yy - 392)/50)**2 + 0.10*fbm(8)
land = (land_f > 0) & (bay > 1)
# two small islands off the coast
for (ix, iy, rx, ry) in ((1230, 575, 52, 34), (1215, 135, 40, 28)):
    land |= (((xx - ix)/rx)**2 + ((yy - iy)/ry)**2 + 0.12*fbm(4) < 1)

# ---------------------------------------------------------------- terrain: painterly layered colour, relief, brush strokes
ochre = np.array(hx('d6bc78'), np.float32); olive = np.array(hx('a3ad62'), np.float32)
terra = np.array(hx('cc9a5c'), np.float32); sand = np.array(hx('ecdba8'), np.float32)
lush = np.array(hx('8fae5a'), np.float32)
n2, n3 = fbm(21), fbm(44)
a = np.clip((n2 - .1)*1.6, 0, 1)[..., None]*.65
b = np.clip((n3 - .3)*1.8, 0, 1)[..., None]*.55
lushm = np.clip((fbm(61) - .2)*1.3, 0, 1)[..., None]*.5 * np.clip((1085 - xx)/500, 0, 1)[..., None]
landcol = ochre*(1 - a - b) + olive*a + terra*b
landcol = landcol*(1 - lushm) + lush*lushm
st = P_.brush(W, H, 7, 25, 40, 4)*.55 + P_.brush(W, H, 8, -30, 24, 3)*.45
landcol *= (1 + .03*smooth_noise(3, 5) + .035*st + .03*smooth_noise(24, 9))[..., None]
relief = 0.6*smooth_noise(120, 41) + 0.35*smooth_noise(46, 42) + 0.12*smooth_noise(16, 43)
shade = P_.hillshade(relief*0.35, z=3.0)
landcol *= (1 + .55*np.clip(shade - 1, -.5, .5))[..., None]
lb5 = blur(land.astype(np.float32), 5)
landcol = landcol*(1 - np.clip((0.9 - lb5)*3, 0, 1)[..., None]*.8*land[..., None]) + sand*(np.clip((0.9 - lb5)*3, 0, 1)[..., None]*.8*land[..., None])
lb16 = blur(land.astype(np.float32), 16); lb40 = blur(land.astype(np.float32), 40)
deep = np.array(hx('3f84a6'), np.float32); mid = np.array(hx('5fa7bb'), np.float32); shal = np.array(hx('a9d9d0'), np.float32)
t = np.clip(lb16*2.2 + lb40*.6, 0, 1)[..., None]
seacol = deep*(1 - np.clip(t*2, 0, 1)) + mid*np.clip(t*2, 0, 1)
seacol = seacol*(1 - np.clip(t*2 - 1, 0, 1)*.8) + shal*np.clip(t*2 - 1, 0, 1)*.8
seacol *= 1 + .05*smooth_noise(40, 7)[..., None] + .03*smooth_noise(12, 17)[..., None]
swl = P_.brush(W, H, 19, 8, 34, 4)
seacol += (np.clip(swl - 1.1, 0, 2)*7*(1 - t[..., 0]))[..., None]
img_np = np.where(land[..., None], landcol, seacol)
# wave contour rings and foam parallel to the coast
lb9 = blur(land.astype(np.float32), 9); lb26 = blur(land.astype(np.float32), 26); lb3 = blur(land.astype(np.float32), 3)
fnz = np.clip(.6 + .5*smooth_noise(6, 23), 0, 1)
for lbx, lv, k in ((lb9, .22, .30), (lb26, .22, .18)):
    ring = np.exp(-((lbx - lv)/.03)**2)*(~land)
    img_np = img_np*(1 - (ring*k*fnz)[..., None]) + np.array(hx('eef6f2'), np.float32)*(ring*k*fnz)[..., None]
foam = np.clip((lb3 - .04)*3, 0, 1)*(~land)*np.clip(.5 + .7*smooth_noise(4, 29), 0, 1)
img_np = img_np*(1 - (foam*.7)[..., None]) + np.array(hx('f6fbf8'), np.float32)*(foam*.7)[..., None]
# coast line, soft
lm = Image.fromarray((land*255).astype(np.uint8))
er = np.asarray(lm.filter(ImageFilter.MinFilter(3))) > 0
edge = land & ~er
img_np[edge] = img_np[edge]*.35 + np.array(INK2, np.float32)*.65
# parchment frame with torn edge
fr = np.minimum(np.minimum(xx, W - 1 - xx), np.minimum(yy, H - 1 - yy))
tear = 11 + 5*smooth_noise(9, 31) + 3*smooth_noise(3, 32)
inside = np.clip((fr - tear)*0.8, 0, 1)[..., None]
parch = np.array(hx('efe2c2'), np.float32)*(1 + .03*smooth_noise(5, 12)[..., None])
stain = np.clip((tear + 22 - fr)/22, 0, 1)[..., None]
img_np = img_np*(1 - stain*.16*inside) + np.array(hx('9a7a45'), np.float32)*stain*.16*inside
img_np = img_np*inside + parch*(1 - inside)
vig = (((xx - W/2)/(W/2))**2 + ((yy - H/2)/(H/2))**2)
img_np *= (1 - .10*np.clip(vig - .3, 0, 1))[..., None]
base = Image.fromarray(np.clip(img_np, 0, 255).astype(np.uint8)).resize((W*S, H*S), Image.BICUBIC)
d = ImageDraw.Draw(base)

# ---------------------------------------------------------------- drawing toolkit (all coordinates are 1x)
blk = Image.new('L', (W, H), 0); bd = ImageDraw.Draw(blk)

def sc(p): return [(x*S, y*S) for x, y in p]
def line(pts, col, w=1.0):
    d.line(sc(pts), fill=col, width=max(1, round(w*S)), joint='curve')
def thick(pts, col, w):
    line(pts, col, w)
    for x, y in (pts[0], pts[-1]):
        d.ellipse([(x - w/2)*S, (y - w/2)*S, (x + w/2)*S, (y + w/2)*S], fill=col)
def poly(pts, col, ol=None, ow=1.0):
    d.polygon(sc(pts), fill=col, outline=None)
    if ol: d.line(sc(list(pts) + [pts[0]]), fill=ol, width=max(1, round(ow*S)), joint='curve')
def ell(cx, cy, rx, ry, col, ol=None, ow=1.0):
    d.ellipse([(cx - rx)*S, (cy - ry)*S, (cx + rx)*S, (cy + ry)*S], fill=col, outline=ol, width=max(1, round(ow*S)))
def rect(x0, y0, x1, y1, col, ol=None, ow=1.0):
    d.rectangle([x0*S, y0*S, x1*S, y1*S], fill=col, outline=ol, width=max(1, round(ow*S)))
def arc(cx, cy, rx, ry, a0, a1, col, w=1.0):
    d.arc([(cx - rx)*S, (cy - ry)*S, (cx + rx)*S, (cy + ry)*S], a0, a1, fill=col, width=max(1, round(w*S)))
def block(cx, cy, rx, ry=None):
    bd.ellipse([cx - rx, cy - (ry or rx), cx + rx, cy + (ry or rx)], fill=255)
def blockrect(x0, y0, x1, y1):
    bd.rectangle([x0, y0, x1, y1], fill=255)
def free(cx, cy, rx, ry=None, need_land=True):
    ry = ry or rx
    x0, y0, x1, y1 = int(cx - rx), int(cy - ry), int(cx + rx), int(cy + ry)
    if x0 < 26 or y0 < 26 or x1 > W - 26 or y1 > H - 26: return False
    if need_land and not (land[y0:y1+1, x0:x1+1].all()): return False
    return blk.crop((x0, y0, x1 + 1, y1 + 1)).getextrema()[1] == 0
def wobble(pts, amp=0.8, step=14):
    out = []
    for (x0, y0), (x1, y1) in zip(pts, pts[1:]):
        n = max(1, int(math.hypot(x1 - x0, y1 - y0)/step))
        for i in range(n):
            f = i/n
            out.append((x0 + (x1 - x0)*f + R.uniform(-amp, amp), y0 + (y1 - y0)*f + R.uniform(-amp, amp)))
    out.append(pts[-1]); return out
def catmull(pts, n=14):
    p = [pts[0]] + list(pts) + [pts[-1]]; out = []
    for i in range(1, len(p) - 2):
        for k in range(n):
            t = k/n; t2, t3 = t*t, t*t*t
            out.append(tuple(.5*((2*p[i][j]) + (-p[i-1][j] + p[i+1][j])*t + (2*p[i-1][j] - 5*p[i][j] + 4*p[i+1][j] - p[i+2][j])*t2
                                 + (-p[i-1][j] + 3*p[i][j] - 3*p[i+1][j] + p[i+2][j])*t3) for j in (0, 1)))
    out.append(pts[-1]); return out

for _ in range(900):
    x, y = R.uniform(20, W - 20), R.uniform(20, H - 20)
    if land[int(y), int(x)] and ((x - 0) > 0):
        c = R.choice(('a38d55', 'b79c60', '8f9a5c'))
        line([(x, y), (x + R.uniform(-1.5, 1.5), y - R.uniform(2, 4))], hx(c), .8); line([(x + 2, y), (x + 3, y - 2.5)], hx(c), .8)
# reserved zones: site patches (+ pin card margin), cartouche, compass
for (cx, cy) in SITES: block(cx, cy, PRX + 12, PRY + 10)
CART = (520, 16, 826, 80); blockrect(*CART)
COMP = (78, 684, 56); block(COMP[0], COMP[1], COMP[2] + 6)

# ---------------------------------------------------------------- hills (low ochre mounds)
def hill(cx, cy, w, h):
    top = [(cx - w/2 + w*i/16, cy - h*math.sin(math.pi*i/16)**.8 + R.uniform(-.6, .6)) for i in range(17)]
    poly(top + [(cx + w/2, cy), (cx - w/2, cy)], hx('dcc78f'))
    # shaded right flank
    sh = [(x, y) for x, y in top if x >= cx + w*.05]
    poly(sh + [(cx + w/2, cy), (cx + w*.05, cy)], hx('b89a5e'))
    line(top, INK2, 1.1)
    for k in range(5):  # hatching on the shaded side
        x = cx + w*(.12 + .08*k)
        y0 = cy - h*math.sin(math.pi*(8 + 8*(x - cx)/w*1.0 + 0)/16)**.8*0.0
        line([(x, cy - 1), (x + 3, cy - h*(.55 - .08*k))], INK2, .6)
    arc(cx - w*.1, cy - h*.1, w*.28, h*.55, 200, 330, INK2, .6)
    block(cx, cy - h/2, w/2, h/2 + 2)

HILLS = [(70, 90, 110, 34), (170, 62, 80, 26), (60, 330, 100, 32), (95, 560, 90, 30), (385, 34, 70, 22), (735, 60, 120, 36),
         (1020, 64, 120, 38), (1140, 110, 90, 30), (345, 700, 90, 28), (445, 725, 80, 24), (975, 705, 80, 26), (1005, 610, 70, 22),
         (420, 570, 80, 24), (640, 240, 60, 20), (160, 480, 70, 22), (260, 55, 70, 22), (440, 40, 60, 20), (120, 215, 60, 20), (40, 215, 60, 22), (560, 700, 90, 26), (880, 705, 70, 22), (900, 60, 90, 28), (1090, 215, 60, 20), (990, 520, 50, 18), (410, 235, 54, 18), (800, 330, 50, 16), (30, 450, 60, 22)]

# ---------------------------------------------------------------- river (Catmull-Rom through waypoints)
RIVER = catmull([(655, -10), (672, 90), (660, 170), (684, 250), (712, 330), (700, 400), (732, 460), (744, 530), (722, 600), (752, 668), (820, 708), (900, 716), (960, 726), (1000, 730)], 20)
RIVER = [p for p in RIVER if p[1] > -5]
def river_w(i): return 11 + 6*i/len(RIVER)
for i in range(0, len(RIVER) - 1):
    pass
def draw_river():
    pts = RIVER
    for ww0, col in ((4.0, hx('6a5a3c')), (0.0, hx('76aab4')), (-5.2, hx('a6d0d2'))):
        for i in range(len(pts) - 1):
            wd = 10 + 7*i/len(pts) + ww0
            if wd < 1: continue
            x, y = pts[i]; r = wd/2
            d.ellipse([(x - r)*S, (y - r)*S, (x + r)*S, (y + r)*S], fill=col)
            d.line(sc([pts[i], pts[i+1]]), fill=col, width=round(wd*S))
draw_river()
for p in RIVER: block(p[0], p[1], 15)

# ---------------------------------------------------------------- towns & camps (positions first so roads can end there)
TOWNS = {'T1': (460, 300), 'HB': (845, 390), 'W': (88, 432), 'S': (600, 650)}
CAMPS = [(352, 86), (1012, 168), (200, 625)]
LIGHT = (1048, 322)

ROADS = [
    [SITES[0], (500, 230), TOWNS['T1']],
    [TOWNS['T1'], (340, 252), SITES[1]],
    [TOWNS['T1'], (390, 400), SITES[3]],
    [TOWNS['T1'], (565, 362), SITES[4]],
    [SITES[0], (600, 150), (700, 178), SITES[2]],
    [SITES[4], (740, 498), SITES[5]],
    [SITES[2], (862, 300), TOWNS['HB']],
    [SITES[5], (860, 450), TOWNS['HB']],
    [SITES[2], (920, 190), CAMPS[1]],
    [SITES[0], (430, 104), CAMPS[0]],
    [SITES[3], (250, 560), CAMPS[2]],
    [SITES[3], (190, 450), TOWNS['W']],
    [SITES[4], (600, 560), TOWNS['S']],
    [TOWNS['S'], (782, 612), SITES[5]],
    [TOWNS['HB'], (900, 400), (930, 398)],
]
ROADS_W = [wobble(r, .5, 18) for r in ROADS]
for r in ROADS_W:
    line(r, hx('7a6a4c'), 6.6)
for r in ROADS_W:
    line(r, hx('f1e8cc'), 4.5)
for r in ROADS_W:
    line(r, hx('d9cba6'), 0.7)
# milestones along every road
for r in ROADS:
    L = [0]
    for p, q in zip(r, r[1:]): L.append(L[-1] + math.hypot(q[0] - p[0], q[1] - p[1]))
    for s in range(70, int(L[-1]) - 40, 62):
        k = max(i for i in range(len(L) - 1) if L[i] <= s)
        f = (s - L[k])/(L[k+1] - L[k]); (x0, y0), (x1, y1) = r[k], r[k+1]
        x, y = x0 + (x1 - x0)*f, y0 + (y1 - y0)*f
        nx, ny = -(y1 - y0), (x1 - x0); n = math.hypot(nx, ny); nx, ny = nx/n*5.2, ny/n*5.2
        if blk.getpixel((int(x + nx), int(y + ny))) == 0 and land[int(y + ny), int(x + nx)]:
            rect(x + nx - 1.4, y + ny - 2.2, x + nx + 1.4, y + ny + 1.2, hx('c9c0ae'), INK, .6)
for r in ROADS_W:
    for (x, y) in r[::3]: block(x, y, 8)

# bridges where roads meet the river
def bridge(x, y, ang):
    c, s = math.cos(ang), math.sin(ang)
    def pt(u, v): return (x + u*c - v*s, y + u*s + v*c)
    deck = [pt(-15, -6.5), pt(15, -6.5), pt(15, 6.5), pt(-15, 6.5)]
    poly([pt(-17, -8), pt(17, -8), pt(17, 8), pt(-17, 8)], hx('4a3a28'))
    poly(deck, hx('ddd0b0'))
    line([pt(-15, -6.5), pt(15, -6.5)], INK, 1.2); line([pt(-15, 6.5), pt(15, 6.5)], INK, 1.2)
    for k in (-8, 0, 8):
        line([pt(k, -6.5), pt(k, 6.5)], hx('a89870'), .8)
    for k in (-8, 0, 8):
        a0, a1 = pt(k - 3.6, 6.5), pt(k + 3.6, 6.5)
        arc((a0[0] + a1[0])/2, (a0[1] + a1[1])/2, 3.6, 3.6, math.degrees(ang) + 180, math.degrees(ang) + 360, INK, 1.1)
    block(x, y, 22)
def seg_x(p, q, r_, s_):
    d1 = (q[0]-p[0], q[1]-p[1]); d2 = (s_[0]-r_[0], s_[1]-r_[1]); den = d1[0]*d2[1] - d1[1]*d2[0]
    if abs(den) < 1e-9: return None
    t = ((r_[0]-p[0])*d2[1] - (r_[1]-p[1])*d2[0])/den; u = ((r_[0]-p[0])*d1[1] - (r_[1]-p[1])*d1[0])/den
    return (p[0] + t*d1[0], p[1] + t*d1[1]) if 0 <= t <= 1 and 0 <= u <= 1 else None
BR = []
for r in ROADS_W:
    for p, q in zip(r, r[1:]):
        for i in range(len(RIVER) - 1):
            x = seg_x(p, q, RIVER[i], RIVER[i+1])
            if x and all(math.hypot(x[0]-bx, x[1]-by) > 30 for bx, by in BR):
                BR.append(x)
                ang = math.atan2(q[1] - p[1], q[0] - p[0])
                bridge(x[0], x[1], ang)
# explicit crossings that the segment test might miss
done = set()

# ---------------------------------------------------------------- site patches (flat, slightly lighter, nothing inside)
PATCH = hx('e6d6a2')
pm = Image.new('L', (W*S, H*S), 0); pd = ImageDraw.Draw(pm)
for (cx, cy) in SITES:
    pd.ellipse([(cx - PRX)*S, (cy - PRY)*S, (cx + PRX)*S, (cy + PRY)*S], fill=255)
pm = pm.filter(ImageFilter.GaussianBlur(7))
base.paste(Image.new('RGB', base.size, PATCH), (0, 0), pm)
d = ImageDraw.Draw(base)
for (cx, cy) in SITES:   # faint dashed rim (outside the central pin area)
    for k in range(48):
        a0 = k*7.5;
        if k % 2 == 0: arc(cx, cy, PRX - 2, PRY - 2, a0, a0 + 5, hx('b9a36a'), 1.0)

# ---------------------------------------------------------------- hills, fields (need land & free space)
for (cx, cy, w, h) in HILLS:
    w, h = w*1.25, h*1.3
    if free(cx, cy - h/2, w/2, h/2 + 3): hill(cx, cy, w, h)

def olive_grove(x0, y0, x1, y1):
    if not free((x0 + x1)/2, (y0 + y1)/2, (x1 - x0)/2 + 2, (y1 - y0)/2 + 2): return False
    rect(x0, y0, x1, y1, hx('c3a56a'), hx('8c7442'), .8)
    for yy_ in range(int(y0) + 6, int(y1) - 2, 9):
        for xx_ in range(int(x0) + 6 + (int(yy_) % 2)*4, int(x1) - 2, 9):
            ell(xx_, yy_, 3.2, 2.8, hx('7f8f5a'), hx('4d5a35'), .6); ell(xx_ - .7, yy_ - .8, 1.5, 1.2, hx('a9b57e'))
    blockrect(x0, y0, x1, y1); return True
def vineyard(x0, y0, x1, y1):
    if not free((x0 + x1)/2, (y0 + y1)/2, (x1 - x0)/2 + 2, (y1 - y0)/2 + 2): return False
    rect(x0, y0, x1, y1, hx('cfb27a'), hx('8c7442'), .8)
    for xx_ in range(int(x0) + 5, int(x1) - 2, 7):
        line([(xx_, y0 + 3), (xx_, y1 - 3)], hx('6f8a3f'), 2.4)
        line([(xx_ + 1, y0 + 3), (xx_ + 1, y1 - 3)], hx('8c3e4a'), .7)
    blockrect(x0, y0, x1, y1); return True

# ---------------------------------------------------------------- aqueduct across a valley (south-west)
def aqueduct(x0, x1, base_y):
    n = int((x1 - x0)/16); mid = (x0 + x1)/2
    ell(mid, base_y + 4, (x1 - x0)/2*.7, 8, hx('b49f62'))      # shaded valley floor
    def top(xc): return base_y - 9 - 19*max(0, 1 - abs(xc - mid)/((x1 - x0)/2))**.55
    lo = hx('dbd0b6'); sh = hx('b9ad92'); dk = hx('5e5038')
    for i in range(n):
        xa = x0 + i*16; xc = xa + 8; yt = top(xc)
        rect(xa, yt, xa + 16, base_y, lo)
        rect(xa + 10, yt, xa + 16, base_y, sh)
    for i in range(n):
        xa = x0 + i*16; xc = xa + 8; yt = top(xc); hgt = base_y - yt
        if hgt > 24:   # lower tier arch + upper tier arch
            ym = yt + 9
            rect(xc - 4.5, ym + 4, xc + 4.5, base_y, dk); ell(xc, ym + 4, 4.5, 4, dk)
            rect(xc - 3, yt + 2, xc + 3, yt + 5.5, dk); ell(xc, yt + 2.5, 3, 2.2, dk)
        else:
            rect(xc - 4.5, yt + 6, xc + 4.5, base_y, dk); ell(xc, yt + 6, 4.5, 4, dk)
    pts = [(x0 + i*4, top(x0 + i*4)) for i in range(int((x1 - x0)/4) + 1)]
    line(pts, INK, 1.2)
    line([(x, y - 2.5) for x, y in pts], hx('cdbf9d'), 2.4); line([(x, y - 3.4) for x, y in pts], INK, .8)
    line([(x0, base_y), (x1, base_y)], INK, .8)
    blockrect(x0 - 10, base_y - 36, x1 + 10, base_y + 12)
aqueduct(330, 548, 676)

# ---------------------------------------------------------------- walled towns
def tent_house(x, y, w=8, h=6):
    rect(x, y, x + w, y + h, hx('c4623a'), hx('7a2e1a'), .6)
    line([(x + 1, y + h/2), (x + w - 1, y + h/2)], hx('8a3820'), .7)
def town(cx, cy, w, h, temple=True):
    x0, y0, x1, y1 = cx - w/2, cy - h/2, cx + w/2, cy + h/2
    rect(x0 + 3, y0 + 3, x1 + 3, y1 + 3, hx('9a8650'))
    rect(x0, y0, x1, y1, hx('e2cd9d'), hx('7a6a4c'), 3.6)
    rect(x0, y0, x1, y1, hx('e2cd9d'), hx('d8cfb8'), 2.2)
    rect(x0 + 2, y0 + 2, x1 - 2, y1 - 2, hx('dcc38c'))
    for yy_ in np.arange(y0 + 5, y1 - 8, 10):
        for xx_ in np.arange(x0 + 5, x1 - 10, 11):
            if abs(xx_ - cx) < 6 and yy_ > cy: continue    # main street
            if temple and abs(xx_ - cx) < 12 and abs(yy_ - cy) < 8: continue
            tent_house(xx_ + R.uniform(-.7, .7), yy_ + R.uniform(-.7, .7), 8, 6)
    if temple:
        rect(cx - 10, cy - 6, cx + 10, cy + 5, hx('efe8d8'), INK, .7)
        poly([(cx - 11, cy - 6), (cx, cy - 12), (cx + 11, cy - 6)], hx('b8452a'), INK, .7)
        for k in range(5): line([(cx - 8 + 4*k, cy - 5), (cx - 8 + 4*k, cy + 4)], hx('b7ad98'), 1)
    for (tx, ty) in ((x0, y0), (x1, y0), (x0, y1), (x1, y1)):
        rect(tx - 4, ty - 4, tx + 4, ty + 4, hx('cfc4aa'), INK, .8)
        rect(tx - 2.5, ty - 2.5, tx + 2.5, ty + 2.5, hx('b0452a'))
    rect(cx - 5, y1 - 3, cx + 5, y1 + 3, hx('7a5a30'), INK, .8)   # gate
    rect(cx - 7, y1 - 4, cx - 4, y1 + 4, hx('cfc4aa'), INK, .7); rect(cx + 4, y1 - 4, cx + 7, y1 + 4, hx('cfc4aa'), INK, .7)
    blockrect(x0 - 8, y0 - 8, x1 + 8, y1 + 10)

town(*TOWNS['T1'], 78, 56)
town(*TOWNS['HB'], 64, 46)
town(*TOWNS['W'], 56, 42, temple=False)
town(*TOWNS['S'], 66, 48)

# ---------------------------------------------------------------- legionary camps (castra)
def castra(cx, cy, w=96, h=68):
    x0, y0, x1, y1 = cx - w/2, cy - h/2, cx + w/2, cy + h/2
    rect(x0 - 5, y0 - 5, x1 + 5, y1 + 5, hx('d5bf88'), hx('8c7442'), .9)       # ditch ring
    for k in range(int(w/6)):
        line([(x0 - 5 + 6*k, y0 - 5), (x0 - 2 + 6*k, y0 - 5)], hx('6f5a36'), .8)
    rect(x0, y0, x1, y1, hx('e6d6a6'), hx('8a6a3a'), 3.2)                       # rampart
    line([(x0, y0), (x1, y0), (x1, y1), (x0, y1), (x0, y0)], hx('a98550'), 1.2)
    line([(cx, y0), (cx, y1)], hx('f3ead0'), 3); line([(x0, cy), (x1, cy)], hx('f3ead0'), 3)   # via principalis / praetoria
    for yy_ in np.arange(y0 + 6, y1 - 6, 9):
        for xx_ in np.arange(x0 + 6, x1 - 8, 9):
            if abs(xx_ + 3 - cx) < 5 or abs(yy_ + 3 - cy) < 5: continue
            poly([(xx_, yy_ + 6), (xx_ + 3.5, yy_), (xx_ + 7, yy_ + 6)], hx('f1e8cf'), INK2, .6)
            poly([(xx_ + 3.5, yy_), (xx_ + 7, yy_ + 6), (xx_ + 3.5, yy_ + 6)], hx('c8b88f'))
    rect(cx - 7, cy - 6, cx + 7, cy + 6, hx('b0452a'), INK, .8)                 # praetorium
    for (gx, gy) in ((cx, y0), (cx, y1), (x0, cy), (x1, cy)):                   # four gates with towers
        rect(gx - 4, gy - 4, gx + 4, gy + 4, hx('d3c6a8'), INK, .8)
    line([(cx + 12, cy - 4), (cx + 12, cy - 17)], INK, 1)
    poly([(cx + 12, cy - 17), (cx + 22, cy - 14), (cx + 12, cy - 10)], hx('b4272a'), INK, .6)
    blockrect(x0 - 10, y0 - 10, x1 + 10, y1 + 10)
for c in CAMPS: castra(*c)

# ---------------------------------------------------------------- fields and groves
for rc in ((310, 300, 372, 346), (530, 220, 590, 262), (240, 120, 290, 150), (640, 560, 700, 600), (780, 80, 850, 120), (940, 600, 1000, 640)):
    pass
FIELDS = [('o', 300, 326, 372, 366), ('v', 250, 340, 292, 392), ('v', 500, 380, 556, 418), ('o', 640, 330, 700, 372),
          ('o', 140, 330, 196, 372), ('v', 330, 420, 380, 462), ('o', 760, 560, 830, 600), ('v', 930, 450, 990, 492),
          ('o', 450, 610, 520, 650), ('v', 760, 400, 806, 440), ('o', 905, 270, 960, 304), ('v', 960, 560, 1010, 600),
          ('o', 560, 540, 620, 584), ('v', 330, 190, 380, 228), ('o', 940, 90, 990, 124), ('v', 120, 150, 160, 190),
          ('o', 460, 520, 520, 556), ('v', 820, 130, 868, 168)]
for k, x0, y0, x1, y1 in FIELDS:
    (olive_grove if k == 'o' else vineyard)(x0, y0, x1, y1)
for k in range(170):
    w_, h_ = R.choice((52, 60, 68)), R.choice((34, 40, 46)); x0, y0 = R.uniform(40, W - 120), R.uniform(40, H - 80)
    if k % 2 == 0: olive_grove(x0, y0, x0 + w_, y0 + h_)
    else: vineyard(x0, y0, x0 + w_, y0 + h_)
    if k > 60 and k % 7 == 0 and False: break

# ---------------------------------------------------------------- trees
def cypress(x, y, hgt=17):
    poly([(x, y - hgt), (x + 3.2, y - hgt*.45), (x + 2.6, y), (x - 2.6, y), (x - 3.2, y - hgt*.45)], hx('3b5f43'), INK, .6)
    line([(x - 1, y - hgt*.8), (x - 1.2, y - 1)], hx('5f8a5a'), .8)
    ell(x, y + .5, 3.4, 1.2, hx('8a7442'))
def pine(x, y, s=1.0):
    line([(x, y), (x - .5, y - 9*s)], hx('5e3d22'), 1.8*s)
    ell(x, y - 11*s, 10*s, 4.4*s, hx('4f7040'), INK, .7); ell(x - 1*s, y - 12.2*s, 7*s, 2.6*s, hx('7a9a52'))
def olive_tree(x, y):
    ell(x, y, 5, 4, hx('88976a'), INK2, .7); ell(x - 1, y - 1.2, 2.4, 1.8, hx('b3bf8c'))
def scrub(x, y):
    ell(x, y, 2.4, 1.6, hx('8f8a52')); ell(x + 2.5, y + 1, 1.6, 1.1, hx('a39a5c'))

def scatter(n, fn, r, tries=6000, region=None):
    c = 0; t = 0
    while c < n and t < tries:
        t += 1
        x, y = R.uniform(30, W - 30), R.uniform(30, H - 30)
        if region and not region(x, y): continue
        if free(x, y - r/2, r, r*.7 + 2): fn(x, y); block(x, y - r/2, r*.9); c += 1

# avenues of cypresses along selected roads (a very Roman touch)
def avenue(road, start, stop, gap, side):
    for s in range(start, stop, gap):
        k = 0; acc = 0
        pts = road
        for i in range(len(pts) - 1):
            seg = math.hypot(pts[i+1][0] - pts[i][0], pts[i+1][1] - pts[i][1])
            if acc + seg >= s: k = i; break
            acc += seg
        else: continue
        (x0, y0), (x1, y1) = pts[k], pts[k+1]; f = (s - acc)/seg
        x, y = x0 + (x1 - x0)*f, y0 + (y1 - y0)*f
        nx, ny = -(y1 - y0), (x1 - x0); n = math.hypot(nx, ny)
        x, y = x + nx/n*9*side, y + ny/n*9*side
        if free(x, y - 7, 4, 9): cypress(x, y, 16); block(x, y - 7, 6)
avenue(ROADS[4], 130, 330, 24, 1); avenue(ROADS[4], 130, 330, 24, -1)
avenue(ROADS[3], 80, 160, 22, 1)
avenue(ROADS[5], 150, 400, 24, -1)
avenue(ROADS[0], 40, 130, 24, -1)
def cluster(cx, cy, n, fn, spread, r):
    c = 0; t = 0
    while c < n and t < 200:
        t += 1
        x, y = cx + R.gauss(0, spread), cy + R.gauss(0, spread*.7)
        if free(x, y - r/2, r, r*.7 + 2): fn(x, y); block(x, y - r/2, r*.9); c += 1
for (cx, cy) in ((120, 270), (380, 160), (570, 300), (800, 170), (540, 520), (830, 470), (130, 520), (330, 590), (1000, 250), (690, 590), (250, 420), (960, 480), (1010, 120), (60, 170), (470, 450)):
    cluster(cx, cy, 5, lambda x, y: pine(x, y, R.choice((.85, 1.0, 1.1))), 38, 11)
for (cx, cy) in ((180, 380), (600, 120), (750, 300), (410, 340), (900, 330), (1040, 540), (480, 650), (780, 620), (280, 690), (60, 620)):
    cluster(cx, cy, 6, lambda x, y: cypress(x, y, R.choice((14, 16, 18))), 34, 5)
for (cx, cy) in ((340, 380), (210, 330), (810, 440), (990, 380), (520, 600), (880, 640), (120, 700), (700, 120), (430, 480)):
    cluster(cx, cy, 6, olive_tree, 38, 6)
scatter(40, lambda x, y: cypress(x, y, R.choice((14, 16, 18))), 5)
scatter(30, lambda x, y: pine(x, y, R.choice((.85, 1.0, 1.15))), 11)
scatter(40, olive_tree, 6)
scatter(120, scrub, 4)

# ---------------------------------------------------------------- sea: islands pines, waves, lighthouse, ships, harbour pier
def island_pines():
    for (x, y) in ((1218, 570), (1238, 580), (1204, 584)): pine(x, y, .8)
    pine(1210, 140, .8); cypress(1226, 140, 13)
island_pines()
def waves(n):
    c = 0; t = 0
    while c < n and t < 5000:
        t += 1
        x, y = R.uniform(1000, W - 24), R.uniform(24, H - 24)
        xi, yi = int(x), int(y)
        if land[max(0, yi-8):yi+9, max(0, xi-14):xi+15].any(): continue
        if blk.crop((max(0, xi-14), max(0, yi-8), min(W, xi+15), min(H, yi+9))).getextrema()[1]: continue
        col = hx('4c8795')
        arc(x - 4, y, 4.5, 2.5, 200, 340, col, .9); arc(x + 4.5, y, 4.5, 2.5, 200, 340, col, .9)
        block(x, y, 8, 5); c += 1
def trireme(x, y, flip=1):
    def p(u, v): return (x + u*flip, y + v)
    for k in range(-3, 4):   # oars
        line([p(k*5.5, 2), p(k*5.5 - 3, 8.5)], hx('5e3d22'), .9)
    poly([p(-22, -2), p(22, -2), p(26, -7), p(23, -1), p(17, 4), p(-17, 4), p(-24, 0)], hx('5b3a20'), INK, .8)
    line([p(-20, -1.2), p(21, -1.2)], hx('c79a4a'), 1.0)
    line([p(0, -2), p(0, -26)], hx('3a2616'), 1.4)
    poly([p(-12, -24), p(12, -24), p(14, -9), p(-14, -9)], hx('b4272a'), INK, .8)
    line([p(-13, -17), p(13, -17)], hx('efe0b8'), 1.2)
    poly([p(-24, 0), p(-28, -4), p(-24, -4)], hx('c79a4a'), INK, .6)
    arc(x, y + 5.5, 24, 3, 20, 160, hx('eef6f2'), 1.0)
    block(x, y - 8, 30, 20)
# lighthouse at the harbour mouth
def lighthouse(x, y):
    ell(x + 2, y + 2, 14, 5, hx('b8a468'))
    poly([(x - 8, y), (x + 8, y), (x + 6, y - 14), (x - 6, y - 14)], hx('ddd2b8'), INK, .8)
    poly([(x + 8, y), (x + 3, y), (x + 2, y - 14), (x + 6, y - 14)], hx('b3a78c'))
    poly([(x - 6, y - 14), (x + 6, y - 14), (x + 5, y - 26), (x - 5, y - 26)], hx('e6dec8'), INK, .8)
    poly([(x + 6, y - 14), (x + 2, y - 14), (x + 2, y - 26), (x + 5, y - 26)], hx('b8ad92'))
    poly([(x - 4, y - 26), (x + 4, y - 26), (x + 3, y - 31), (x - 3, y - 31)], hx('e4b84a'), INK, .7)
    poly([(x - 3, y - 31), (x + 3, y - 31), (x, y - 38)], hx('b4272a'), INK, .7)
    for (a, b) in ((-9, -30), (9, -30), (-8, -35), (8, -35)): line([(x + a*.5, y - 29), (x + a*1.6, y + b*.9 + 0)], hx('f3d472'), .8)
    rect(x - 2, y - 11, x + 2, y - 7, hx('8a6a3a'))
lighthouse(*LIGHT); block(LIGHT[0], LIGHT[1] - 14, 18, 26)
# harbour quay and moored ships
rect(880, 392, 936, 398, hx('d9ceb4'), INK, .8)
for k in range(4): rect(886 + k*13, 398, 890 + k*13, 404, hx('b0a080'), INK, .6)
trireme(950, 424, 1); trireme(1090, 262, -1); trireme(1160, 470, 1); trireme(1060, 600, -1); trireme(1255, 330, 1); trireme(1190, 690, -1)
for (x, y) in ((950, 424), (1090, 262), (1160, 470), (1060, 600), (1255, 330), (1190, 690)): block(x, y, 30, 24)
waves(70)
# small fishing boats in the bay
for (x, y) in ((1000, 408), (1040, 380)):
    poly([(x - 7, y), (x + 7, y), (x + 4, y + 3), (x - 4, y + 3)], hx('5b3a20'), INK, .6)
    poly([(x, y - 11), (x + 6, y - 2), (x, y - 2)], hx('efe0b8'), INK, .6)

# ---------------------------------------------------------------- compass rose
def compass(cx, cy, r):
    ell(cx, cy, r, r, hx('efe2c2'), INK2, 1.2); ell(cx, cy, r*.78, r*.78, None, INK2, .7)
    for k in range(32):
        a = k*math.pi/16; r0 = r*.78; r1 = r*(.9 if k % 4 else .96)
        line([(cx + r0*math.cos(a), cy + r0*math.sin(a)), (cx + r1*math.cos(a), cy + r1*math.sin(a))], INK2, .6)
    for k, L in enumerate((r*.72,)*4 + (r*.45,)*4):
        a = (k if k < 4 else k - 4 + .5)*math.pi/2 - math.pi/2
        tip = (cx + L*math.cos(a), cy + L*math.sin(a)); wd = .13 if k < 4 else .1
        l = (cx + r*wd*4*math.cos(a - math.pi/2)*.55, cy + r*wd*4*math.sin(a - math.pi/2)*.55)
        rr = (cx + r*wd*4*math.cos(a + math.pi/2)*.55, cy + r*wd*4*math.sin(a + math.pi/2)*.55)
        poly([tip, l, (cx, cy)], hx('b4272a') if k < 4 else hx('a8956a'), INK, .7)
        poly([tip, rr, (cx, cy)], hx('efe2c2') if k < 4 else hx('d8c9a0'), INK, .7)
    ell(cx, cy, 3, 3, hx('e8be4a'), INK, .8)
    # letter N above (drawn)
    thick([(cx - 4, cy - r - 4), (cx - 4, cy - r - 17), (cx + 4, cy - r - 4), (cx + 4, cy - r - 17)], INK, 2.2)
compass(*COMP[:2], COMP[2] - 4)

# ---------------------------------------------------------------- cartouche banner: SPQR drawn with strokes
GLYPH = {
    'S': [[(22, 6), (17, 1), (8, 1), (3, 6), (4, 13), (13, 17), (22, 21), (23, 28), (18, 33), (8, 33), (3, 28)]],
    'P': [[(3, 34), (3, 1), (16, 1), (22, 6), (22, 13), (16, 18), (3, 18)]],
    'Q': [[(13, 1), (5, 5), (3, 17), (5, 29), (13, 33), (21, 29), (23, 17), (21, 5), (13, 1)], [(15, 25), (25, 37)]],
    'R': [[(3, 34), (3, 1), (16, 1), (22, 6), (22, 13), (16, 18), (3, 18)], [(12, 18), (23, 34)]],
}
def cartouche():
    x0, y0, x1, y1 = CART
    cx, cy = (x0 + x1)/2, (y0 + y1)/2 + 2
    # ribbon tails
    for sgn in (-1, 1):
        ex = cx + sgn*(x1 - x0)/2
        poly([(ex - sgn*30, y0 + 10), (ex + sgn*14, y0 + 16), (ex + sgn*4, cy + 6), (ex + sgn*14, y1 - 6), (ex - sgn*30, y1 - 12)], hx('8f1f22'), INK, 1.0)
    poly([(x0 + 18, y0 + 4), (x1 - 18, y0 + 4), (x1 - 18, y1 - 6), (x0 + 18, y1 - 6)], hx('a8262a'), INK, 1.4)
    poly([(x0 + 23, y0 + 9), (x1 - 23, y0 + 9), (x1 - 23, y1 - 11), (x0 + 23, y1 - 11)], None if False else hx('a8262a'), hx('e8be4a'), 1.6)
    # little corner studs
    for (sx, sy) in ((x0 + 31, y0 + 17), (x1 - 31, y0 + 17), (x0 + 31, y1 - 19), (x1 - 31, y1 - 19)):
        ell(sx, sy, 2.2, 2.2, hx('e8be4a'), INK, .6)
    gw, gap = 26, 14; total = 4*gw + 3*gap; ox = cx - total/2; oy = cy - 18
    for i, ch in enumerate('SPQR'):
        for stroke in GLYPH[ch]:
            pts = [(ox + i*(gw + gap) + px, oy + py) for px, py in stroke]
            thick([(x + 1.2, y + 1.4) for x, y in pts], hx('5a1214'), 4.2)
            thick(pts, hx('f6e9c4'), 4.2)
    # laurel dots left/right
    for sgn in (-1, 1):
        for k in range(3):
            ell(cx + sgn*(total/2 + 14 + k*0), cy - 10 + k*10, 2.4, 2.4, hx('e8be4a'), INK, .5)
cartouche()

# ---------------------------------------------------------------- finish: keep the 2x canvas, light grain, save under 1.2 MB
arr = np.asarray(base).astype(np.float32)
pmask = np.asarray(pm).astype(np.float32)/255          # keep grain and the painted strokes off the site patches
grain = np.random.default_rng(3).standard_normal((H*S, W*S)).astype(np.float32)*1.5
fine = P_.fbm(W*S, H*S, 5, [3.0, 1.6], [1, .8])
arr += (grain*.6 + fine*1.4)[..., None]*(1 - pmask)[..., None]
final = Image.fromarray(np.clip(arr, 0, 255).astype(np.uint8))
dst = pathlib.Path(sys.argv[1])
for q in range(90, 40, -2):
    final.save(dst, quality=q, optimize=True, progressive=True, subsampling=2)
    if dst.stat().st_size <= 1_180_000: break
print('ok', final.size, dst.stat().st_size, 'B q', q)
