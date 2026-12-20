"""img/world-map.jpg (1344x756): parchment map of Roman provinces with six clear slots. Run: python map.py <out.jpg>"""
import sys, pathlib, math, random
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import numpy as np
from PIL import Image, ImageDraw, ImageFilter
from lib import hx

W, H = 1344, 756
rng = np.random.default_rng(19); prng = random.Random(19)
SLOTS = [(230, 215), (520, 150), (820, 235), (290, 500), (590, 455), (880, 530)]   # six clear slots (cx, cy)
SLOT_RX, SLOT_RY = 118, 70

def smooth_noise(scale, seed):
    r = np.random.default_rng(seed)
    g = r.standard_normal((H//scale + 3, W//scale + 3)).astype(np.float32)
    im = Image.fromarray(g, 'F').resize((W + 2*scale, H + 2*scale), Image.BICUBIC)
    return np.asarray(im)[:H, :W]

def fbm(seed):
    return sum(smooth_noise(s, seed + s) * w for s, w in ((220, 1.0), (90, .55), (40, .28), (16, .12)))

yy, xx = np.mgrid[0:H, 0:W].astype(np.float32)
# land: big continent on the left, sea to the right and a gulf at the bottom
shape = 0.62 - ((xx - 540)/560)**2 - ((yy - 380)/430)**2*1.2
shape += 0.0012*(1000 - xx) * 0
for (cx, cy) in SLOTS:
    shape += 1.4*np.exp(-(((xx-cx)/190)**2 + ((yy-cy)/140)**2))
land_f = shape + 0.38*fbm(5)
land = land_f > 0.25
# keep slots land for sure
slotmask = np.zeros((H, W), bool)
for (cx, cy) in SLOTS:
    slotmask |= (((xx-cx)/SLOT_RX)**2 + ((yy-cy)/SLOT_RY)**2) < 1.25
land |= slotmask

# --- colours ----------------------------------------------------------------
parch = np.zeros((H, W, 3), np.float32)
pn = smooth_noise(30, 77)*.5 + smooth_noise(6, 78)*.25
sea_c = np.array(hx('a9cdd0'), np.float32); sea_d = np.array(hx('7fb0bb'), np.float32)
land_c = np.array(hx('c9c58b'), np.float32); land_g = np.array(hx('a7b46f'), np.float32)
land_dry = np.array(hx('d8c58a'), np.float32)
t = np.clip(.5 + .5*smooth_noise(60, 31), 0, 1)[..., None]
landcol = land_g*(1-t) + land_dry*t
landcol = landcol*(1 + .05*pn[..., None])
# distance to coast (cheap): blur land mask
lm = Image.fromarray((land*255).astype(np.uint8))
blur = np.asarray(lm.filter(ImageFilter.GaussianBlur(14))).astype(np.float32)/255
blur2 = np.asarray(lm.filter(ImageFilter.GaussianBlur(5))).astype(np.float32)/255
seacol = sea_c*(blur[..., None]*.9 + .1) + sea_d*(1 - blur[..., None]*.9 - .1)
seacol = seacol*(1 + .04*pn[..., None])
parch = np.where(land[..., None], landcol, seacol)
# shore: dark thin line + lighter shallows
edge = np.abs(blur2 - .5) < .07
parch[edge] = np.array(hx('6c5a3c'), np.float32)
shallow = (~land) & (blur > .12) & (blur < .35)
parch[shallow] = parch[shallow]*.8 + np.array(hx('cfe6e0'), np.float32)*.2
img = Image.fromarray(np.clip(parch, 0, 255).astype(np.uint8))
d = ImageDraw.Draw(img, 'RGBA')

def inland(x, y):
    x, y = int(x), int(y)
    return 0 <= x < W and 0 <= y < H and land[y, x]
def in_slot(x, y, m=1.0):
    return any(((x-cx)/(SLOT_RX*m))**2 + ((y-cy)/(SLOT_RY*m))**2 < 1 for cx, cy in SLOTS)

# --- province borders: Voronoi between slot seeds, dashed ---------------------
seeds = np.array(SLOTS, np.float32)
dist = np.stack([np.hypot(xx - sx, (yy - sy)*1.1) for sx, sy in seeds])
wob = 22*smooth_noise(70, 91)
dist += wob[None]
lab = dist.argmin(0)
bord = np.zeros((H, W), bool)
bord[:, :-2] |= lab[:, :-2] != lab[:, 2:]
bord[:-2, :] |= lab[:-2, :] != lab[2:, :]
bord &= land
ys, xs = np.nonzero(bord)
order = np.argsort(xs*3 + ys)
for k, i in enumerate(order):
    if (k // 6) % 2 == 0:
        x, y = xs[i], ys[i]
        d.rectangle([x, y, x+1, y+1], fill=(120, 90, 54, 150))

# --- hills (brown mounds) and forests, avoiding the slots ---------------------
hillfield = smooth_noise(110, 41) + .4*smooth_noise(45, 42)
treefield = smooth_noise(90, 53) + .3*smooth_noise(30, 54)
def hill(x, y, s):
    pts = [(x-s*1.6, y), (x-s*.6, y-s*1.3), (x+s*.3, y-s*1.6), (x+s*1.0, y-s*.8), (x+s*1.7, y)]
    d.polygon(pts, fill=hx('b79b66') + (255,), outline=hx('6c5030') + (255,))
    d.polygon([(x-s*1.6, y), (x-s*.6, y-s*1.3), (x+s*.3, y-s*1.6), (x, y)], fill=hx('d3bb86') + (255,))
    d.line([(x+s*.3, y-s*1.6), (x+s*1.0, y-s*.8), (x+s*1.7, y)], fill=hx('7d6038') + (255,))
    for k in range(3):
        d.line([(x+s*(.4+k*.35), y-s*(1.0-k*.2)), (x+s*(.5+k*.4), y-s*.2)], fill=hx('8a6c42') + (140,))
def tree(x, y, s, cyp):
    if cyp:
        d.polygon([(x, y-s*3.2), (x+s*.9, y), (x-s*.9, y)], fill=hx('3e6a3a') + (255,), outline=hx('27431f') + (255,))
        d.line([(x-s*.3, y-s*2), (x-s*.3, y-s*.2)], fill=hx('5f8f4f') + (255,))
    else:
        d.line([(x, y), (x, y-s*1.2)], fill=hx('5e4128') + (255,), width=2)
        d.ellipse([x-s*1.5, y-s*3.0, x+s*1.5, y-s*.9], fill=hx('5a8a45') + (255,), outline=hx('2e5a2c') + (255,))
        d.ellipse([x-s*1.0, y-s*2.7, x+s*.3, y-s*1.7], fill=hx('86b25f') + (255,))
placed = []
for _ in range(9000):
    x = prng.uniform(20, W-20); y = prng.uniform(20, H-20)
    if not inland(x, y) or in_slot(x, y, 1.18): continue
    if not inland(x-12, y) or not inland(x+12, y) or not inland(x, y+10): continue
    hf = hillfield[int(y), int(x)]; tf = treefield[int(y), int(x)]
    if hf > .55 and prng.random() < .12:
        if all(math.hypot(x-a, y-b) > 60 for a, b, _ in placed):
            placed.append((x, y, 'h'))
    elif tf > .2 and prng.random() < .35:
        if all(math.hypot(x-a, y-b) > 14 for a, b, _ in placed):
            placed.append((x, y, 'c' if prng.random() < .35 else 't'))
    elif prng.random() < .012 and all(math.hypot(x-a, y-b) > 24 for a, b, _ in placed):
        placed.append((x, y, 't'))
placed.sort(key=lambda p: p[1])
for x, y, k in placed:
    if k == 'h': hill(x, y, 14 + prng.random()*10)
    else: tree(x, y, 4.2 + prng.random()*1.6, k == 'c')

# --- rivers from the hills to the sea ----------------------------------------
def river(x, y, steps, dx, dy=6.5):
    pts = []
    for i in range(steps):
        pts.append((x, y)); x += dx + 5*math.sin(i*.35 + x*.01); y += dy + 3*math.sin(i*.2)
        if not inland(x, y): break
    seg = []
    for p in pts + [None]:
        if p is not None and not in_slot(p[0], p[1], 1.2):
            seg.append(p); continue
        if len(seg) > 1:
            for w, col in ((6, hx('6fa6ba')), (3, hx('9fd0de'))):
                d.line(seg, fill=col + (255,), width=w, joint='curve')
        seg = []
river(700, 330, 160, 6.0, 1.5); river(420, 440, 160, 2.0, 5.5); river(300, 340, 80, -5.5, 2.0)
# --- Roman roads between slots (dotted red-brown) -----------------------------
links = [(0, 1), (1, 2), (0, 3), (1, 4), (2, 5), (3, 4), (4, 5)]
for a, b in links:
    (x0, y0), (x1, y1) = SLOTS[a], SLOTS[b]
    n = 140
    for i in range(n + 1):
        t = i/n
        x = x0 + (x1-x0)*t + 16*math.sin(t*math.pi*2 + a)*math.sin(t*math.pi)
        y = y0 + (y1-y0)*t + 12*math.sin(t*math.pi*3 + b)*math.sin(t*math.pi)
        if in_slot(x, y, 1.12): continue
        if i % 2 == 0: d.ellipse([x-2.2, y-2.2, x+2.2, y+2.2], fill=hx('8c3b24') + (240,))
# --- six clear slots: lighter ground, dashed outline ---------------------------
for (cx, cy) in SLOTS:
    d.ellipse([cx-SLOT_RX, cy-SLOT_RY, cx+SLOT_RX, cy+SLOT_RY], fill=hx('d5d79a') + (110,))
    for k in range(48):
        a0 = 2*math.pi*k/48; a1 = a0 + 2*math.pi/48*.55
        d.line([(cx+SLOT_RX*math.cos(a0), cy+SLOT_RY*math.sin(a0)), (cx+SLOT_RX*math.cos(a1), cy+SLOT_RY*math.sin(a1))], fill=hx('7a5a34') + (230,), width=2)
# --- ships on the sea ---------------------------------------------------------
def ship(x, y, s=1.0):
    d.polygon([(x-14*s, y), (x+14*s, y), (x+9*s, y+6*s), (x-10*s, y+6*s)], fill=hx('7a4a28') + (255,), outline=hx('3d2512') + (255,))
    d.line([(x, y), (x, y-20*s)], fill=hx('3d2512') + (255,), width=2)
    d.polygon([(x+1, y-19*s), (x+13*s, y-8*s), (x+1, y-4*s)], fill=hx('b3262a') + (255,), outline=hx('5a1214') + (255,))
for (x, y, s) in ((1150, 520, 1.3), (1220, 250, 1.1), (1090, 660, 1.0), (1000, 90, .9)):
    ship(x, y, s)
# waves
for _ in range(220):
    x = prng.uniform(0, W); y = prng.uniform(0, H)
    if not land[int(y), int(x)] and blur[int(y), int(x)] < .05:
        d.arc([x, y, x+16, y+8], 200, 340, fill=hx('5f95a5') + (180,), width=1)
# --- compass rose (bottom-left) -----------------------------------------------
cx, cy, R = 92, 668, 44
d.ellipse([cx-R, cy-R, cx+R, cy+R], fill=hx('e9dcb6') + (230,), outline=hx('6c5030') + (255,), width=2)
d.polygon([(cx, cy-R+3), (cx+9, cy-9), (cx+R-3, cy), (cx+9, cy+9), (cx, cy+R-3), (cx-9, cy+9), (cx-R+3, cy), (cx-9, cy-9)], fill=hx('b0803c') + (255,), outline=hx('4f3a1c') + (255,))
d.polygon([(cx, cy-R+3), (cx+9, cy-9), (cx-9, cy-9)], fill=hx('a8262a') + (255,))
d.ellipse([cx-4, cy-4, cx+4, cy+4], fill=hx('e8be4a') + (255,), outline=hx('4f3a1c') + (255,))
# --- parchment: grain, torn edge, vignette ------------------------------------
arr = np.asarray(img).astype(np.float32)
grain = rng.normal(0, 4.5, (H, W, 1)).astype(np.float32) + 6*smooth_noise(4, 3)[..., None]
arr += grain
# inner paper edge distance
m = 34 + 16*smooth_noise(40, 12) + 8*smooth_noise(12, 13)
dx = np.minimum(xx, W - 1 - xx); dy = np.minimum(yy, H - 1 - yy)
dd = np.minimum(dx, dy) - m
paper = np.array(hx('ead9b0'), np.float32); burn = np.array(hx('a07a45'), np.float32)
k = np.clip(-dd/26, 0, 1)[..., None]                 # 0 inside the map, 1 outside
arr = arr*(1 - k) + (paper*(1 - .35*k) + burn*.35*k)*k
# darker rim right at the map border + burnt vignette
rim = np.clip(1 - np.abs(dd)/5, 0, 1)[..., None]*.35
arr = arr*(1 - rim) + np.array(hx('5a4026'), np.float32)*rim
vig = np.clip(((xx - W/2)/(W*.62))**2 + ((yy - H/2)/(H*.66))**2, 0, 1)[..., None]
arr = arr*(1 - .18*vig) + burn*.18*vig*0.4
Image.fromarray(np.clip(arr, 0, 255).astype(np.uint8)).save(sys.argv[1], quality=80, optimize=True)
print('ok')
