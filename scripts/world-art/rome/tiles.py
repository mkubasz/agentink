"""Ground tiles (240x260) and props (200x220) for the Rome world pack. Run: python tiles.py <outdir>"""
import sys, pathlib, math, random
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from lib import *

TW, TH, OX, OY, HALF = 120, 130, 60, 44, 30   # tile canvas (low-res), top diamond centre, half extent

def vnoise(x, y, seed=0):
    return (math.sin(x*.31+seed)*math.cos(y*.27-seed*.7) + math.sin((x+y)*.17+seed*1.3)*.8 + math.sin((x-y)*.23-seed)*.6) / 2.4

def hashf(x, y, s=0):
    return random.Random((int(x)*73856093) ^ (int(y)*19349663) ^ (s*83492791)).random()

def inv(sx, sy):
    a, b = sx - OX, sy - OY
    return (a + 2*b) / 2, (2*b - a) / 2

def make_block(surface, seed=1, skirt_col=EARTH, edge_col=None, waterfall=None, grass_lip=True, stones=True):
    c = Canvas(TW, TH, OX, OY, 2, seed)
    px = c.img.load(); rng = random.Random(seed)
    edge_col = edge_col or GRASS
    # skirt first
    for sx in range(TW):
        a = sx - OX
        if a < 0: top = OY + (sx - (OX-60))/2
        else: top = OY + 30 - a/2 + 0
        # top edge of left/right faces: the lower edges of diamond
        top = OY + 30 - abs(a)/2
        edge = top
        depth = 14 + 24*(1 - abs(a)/60)**.8 + 5*vnoise(sx*1.7, 3, seed) + (3 if (sx*7+seed) % 11 == 0 else 0)
        for sy in range(int(edge), int(edge+depth)+1):
            if not (0 <= sy < TH): continue
            t = (sy-edge)/max(1, depth)
            left = a < 0
            base = shade(skirt_col, 1.0 if left else .72, 1)
            # strata / rock mottling
            n = vnoise(sx*.9, sy*1.3, seed+3)
            if stones and n > .28: base = shade(mix(STONE, skirt_col, .35), 1.05 if left else .75, 1)
            elif n < -.35: base = shade(base, .82, 1)
            if (sy + sx//3) % 9 == 0 and t > .15: base = shade(base, .86, 1)
            base = shade(base, 1.1 - .45*t, 1) if t > .5 else base
            px[sx, sy] = base + (255,)
    # roots / small bumps under the skirt
    for _ in range(3):
        sx = rng.randint(30, 90); a = sx-OX; sy = int(OY + 30 - abs(a)/2 + 14 + 24*(1-abs(a)/60)**.8)
        for k in range(rng.randint(5, 9)):
            xx = sx + int(k*(1 if rng.random()>.5 else -1)*.3); yy = sy + k
            if 0 <= xx < TW and 0 <= yy < TH: px[xx, yy] = shade(DEARTH, .8) + (255,)
    # top surface
    for sy in range(TH):
        for sx in range(TW):
            x, y = inv(sx + .5, sy + .5)
            if abs(x) <= HALF and abs(y) <= HALF:
                px[sx, sy] = surface(x, y, sx, sy) + (255,)
    # rim highlight & grass lip along the front edges
    if grass_lip:
        for sx in range(TW):
            a = sx - OX
            top = int(OY + 30 - abs(a)/2)
            n = int(1.6 + 1.6*hashf(sx, 1, seed))
            for k in range(n + 1):
                yy = top + k
                if 0 <= yy < TH and px[sx, yy][3]:
                    px[sx, yy] = shade(edge_col, .82 if a >= 0 else 1.0, 1) + (255,)
    if waterfall:
        waterfall(c, px)
    return c

def finish_tile(c, outline=True, grain=5):
    return c.finish(grain=grain, outline=outline)

# --- surfaces ------------------------------------------------------------
def grassfn(seed, alt=False):
    A, B = (GRASS, GRASS2) if not alt else (hx('6e9a3c'), hx('86a84a'))
    def f(x, y, sx, sy):
        n = vnoise(x*1.3, y*1.3, seed)
        col = mix(A, B, .5 + n*.9)
        h = hashf(sx, sy, seed)
        if h > .93: col = shade(col, .8, 1)
        elif h > .88: col = shade(col, 1.12)
        # tufts
        if hashf(sx//2, sy//2, seed+9) > .975: col = shade(DGRASS, 1.0)
        if alt:
            if hashf(sx, sy, seed+5) > .993: col = hx('d94a3a')
            if vnoise(x*.6, y*.6, seed+4) > .55: col = mix(col, hx('5f8a35'), .6)
        else:
            if hashf(sx, sy, seed+7) > .992: col = hx('f4efe0')
            if hashf(sx, sy, seed+8) > .995: col = hx('f2c844')
        return col
    return f

def dirtfn(seed=4):
    def f(x, y, sx, sy):
        n = vnoise(x*1.1, y*1.1, seed)
        col = mix(hx('b88b58'), hx('d2a974'), .5 + n)
        h = hashf(sx, sy, seed)
        if h > .94: col = shade(col, .8, 1)
        if h < .04: col = shade(col, 1.15)
        if hashf(sx//2, sy//2, seed+2) > .985: col = hx('8f8b84')
        if max(abs(x), abs(y)) > 28.2: col = mix(col, GRASS, .65)
        return col
    return f

def plazafn(seed=5):
    S = 6
    def f(x, y, sx, sy):
        if max(abs(x), abs(y)) > 27.6:
            return shade(TRAV, .8, 1)       # kerb
        u, v = (x + 30) / S, (y + 30) / S
        iu, iv = int(u), int(v)
        fu, fv = u - iu, v - iv
        base = MARBLE if (iu + iv) % 2 == 0 else mix(MARBLE, TRAV, .5)
        # inlaid border ring
        if min(abs(abs(x)-21), abs(abs(y)-21)) < .9 and max(abs(x), abs(y)) < 23: base = hx('b3503a')
        col = shade(base, 1 + .06*vnoise(x*2, y*2, seed))
        if fu < .07 or fv < .07: col = shade(col, .72, 1)
        if hashf(sx, sy, seed) > .96: col = shade(col, .88, 1)
        return col
    return f

def roadfn(seed=6):
    rng = random.Random(seed)
    pts = [(rng.uniform(-34, 34), rng.uniform(-34, 34)) for _ in range(46)]
    def f(x, y, sx, sy):
        g = grassfn(seed)(x, y, sx, sy)
        w = 11 + 1.2*math.sin(x*.4)
        d = abs(y)
        if d < w:
            d1 = d2 = 1e9
            for (px_, py_) in pts:
                dd = math.hypot(x-px_, (y-py_)*1.0)
                if dd < d1: d2, d1 = d1, dd
                elif dd < d2: d2 = dd
            col = mix(hx('6c6f78'), hx('8d9099'), .5 + vnoise(x*3, y*3, seed))
            if d2 - d1 < 1.0: col = shade(BASALT, .62, 1)
            elif hashf(sx, sy, seed) > .9: col = shade(col, 1.18)
            if d > w - 1.6: col = shade(hx('9a948a'), .9 if d < w-.4 else .7, 1)    # kerbstones
            return col
        if d < w + 1.5: return shade(EARTH, 1.0)
        return g
    return f

def riverdef(seed):
    def wd(x, y): return 9.5 + 1.5*math.sin(x*.18+seed)
    return wd

def waterfn(seed=7, bridge=False):
    wd = riverdef(seed)
    def f(x, y, sx, sy):
        w = wd(x, y)
        if abs(y) < w:
            rip = vnoise(x*1.8 - 0, y*3.2, seed)
            col = mix(hx('2f7fa8'), hx('5bb3d3'), .5 + rip*.9)
            if abs(y) > w - 1.3: col = mix(col, hx('c8ecf4'), .6)         # foam at bank
            if hashf(sx, sy, seed) > .965: col = hx('d4f1fa')
            return col
        if abs(y) < w + 1.6: return shade(EARTH, .95)                       # bank soil
        return grassfn(seed + 1)(x, y, sx, sy)
    return f

def waterfall_for(seed):
    wd = riverdef(seed)
    def wf(c, px):
        # right face: x = HALF, y from sx; paint falling water down the right skirt
        for sx in range(OX, TW):
            y = HALF - (sx - OX)
            w = wd(HALF, y)
            if abs(y) < w - 1:
                top = int(OY + 30 - (sx-OX)/2)
                for sy in range(top, top + 40):
                    if 0 <= sy < TH and px[sx, sy][3] and sy < top + 14 + 22*(1-(sx-OX)/60)**.8 + 3:
                        t = (sy-top)/30
                        col = mix(hx('7ec8e4'), hx('e8f8fc'), .35 + .5*hashf(sx, sy//3, 3)) if hashf(sx, sy, 5) > .35 else hx('4a9fc6')
                        px[sx, sy] = col + (255,)
    return wf

def bridge_tile():
    seed = 8
    c = make_block(waterfn(seed), seed, waterfall=waterfall_for(seed))
    # stone arch bridge crossing the river along y
    x0, x1, ya, yb, z = -10, 10, -19, 19, 9
    # deck
    c.box(x0, ya, 0, x1, yb, z, hx('b9ad92'), c.courses(3, 5))
    c.hole(('x', x1), -9, 9, 0, 3, depth_col=hx('2f6f90'), glow=hx('6bb6d6'), frame=hx('6e6454'))
    c.hole(('y', yb), -5.5, 5.5, 0, 0, depth_col=hx('6a5c48'))
    # parapets
    c.box(x0, ya, z, x0+1.6, yb, z+3, hx('cbbf a4'.replace(' ', '')))
    c.box(x1-1.6, ya, z, x1, yb, z+3, hx('c3b79c'), c.courses(1.5, 4))
    c.quad3([(x0+1.6, ya, z), (x1-1.6, ya, z), (x1-1.6, yb, z), (x0+1.6, yb, z)], hx('8c8f98'), 0)
    for yy in range(-17, 19, 3):
        c.line3((x0+1.6, yy, z), (x1-1.6, yy, z), shade(hx('8c8f98'), .8))
    for yy in (ya, yb-1.6):
        c.box(x0-.5, yy, z, x1+.5, yy+1.6, z+4.5, hx('d4c8ac'))
    return finish_tile(c)

# --- props -------------------------------------------------------------------
def pcanvas(seed): return Canvas(100, 110, 50, 94, 2, seed)

def contact_shadow(c, rx=22, ry=8):
    c.ground_shadow(rx*.8, ry*.7, 45, 50, 94)

def cypress():
    c = pcanvas(21); contact_shadow(c, 14, 5)
    sx = 50
    c.d.polygon([(sx-2, 94), (sx+2, 94), (sx+1, 80), (sx-1, 80)], fill=DWOOD + (255,))
    def flame_poly(w, top, bot, dx):
        pts = []
        for i in range(0, 21):
            t = i/20; y = top + (bot-top)*t
            hw = w * math.sin(math.pi*min(1, t*1.15)**.8) if t < .87 else w*.55*(1-(t-.87)/.13)
            pts.append((sx+dx+hw, y))
        for i in range(20, -1, -1):
            t = i/20; y = top + (bot-top)*t
            hw = w * math.sin(math.pi*min(1, t*1.15)**.8) if t < .87 else w*.55*(1-(t-.87)/.13)
            pts.append((sx+dx-hw, y))
        return pts
    c.d.polygon(flame_poly(9.5, 8, 86, 0), fill=shade(CYP, .55, 1) + (255,))
    c.d.polygon(flame_poly(7.5, 10, 84, -1.5), fill=shade(CYP, .85, 1) + (255,))
    c.d.polygon(flame_poly(4.5, 14, 80, -3.5), fill=shade(CYP, 1.2) + (255,))
    rng = c.rng
    for _ in range(150):
        y = rng.uniform(14, 84); w = 8 * math.sin(math.pi*min(1, (y-8)/78*1.15)**.8)
        x = sx + rng.uniform(-w, w*.6)
        c.d.line([(round(x), round(y)), (round(x+rng.uniform(-1, 1)), round(y+rng.randint(2, 5)))], fill=shade(CYP, rng.choice([.5, 1.6]), 1) + (255,))
    return c.finish()

def umbrella_pine():
    c = pcanvas(22); contact_shadow(c, 20, 6)
    sx = 48
    pts = [(sx-3, 94), (sx+3, 94), (sx+3, 70), (sx+1, 56), (sx+6, 40), (sx+2, 36), (sx-3, 52), (sx-4, 70)]
    c.d.polygon(pts, fill=hx('7d5232') + (255,))
    c.d.polygon([(sx+1, 94), (sx+3, 94), (sx+3, 70), (sx+1, 56), (sx+6, 40), (sx+4, 40), (sx, 56), (sx+1, 70)], fill=hx('5c3a22') + (255,))
    for yy in range(42, 92, 5):
        c.d.line([(sx-3, yy), (sx+2, yy+1)], fill=hx('5c3a22') + (255,))
    c.d.line([(sx-1, 54), (sx-14, 40)], fill=hx('7d5232') + (255,), width=2)
    for (dx, dy, rx, ry) in ((-30, 8, 11, 6), (-18, 0, 13, 7), (-2, -5, 15, 8), (16, 0, 14, 7), (30, 8, 11, 6), (-10, 7, 14, 6), (14, 8, 14, 6)):
        cx, cy = sx+dx, 30+dy
        c.ell(cx, cy, rx, ry, hx('2c5a30'))
        c.ell(cx-1, cy-1.5, rx*.85, ry*.78, hx('468a3e'))
        c.ell(cx-3, cy-3, rx*.5, ry*.4, hx('7ab552'))
        for _ in range(6):
            c.px(cx+c.rng.randint(-rx, rx), cy+c.rng.randint(-ry, ry), hx('9bcf6a'))
    return c.finish()

def olive():
    c = pcanvas(23); contact_shadow(c, 20, 6)
    sx = 50
    trunk = hx('7a6a52')
    c.d.polygon([(sx-7, 94), (sx+7, 94), (sx+3, 78), (sx+9, 58), (sx+5, 56), (sx, 70), (sx-8, 52), (sx-12, 55), (sx-4, 76)], fill=trunk + (255,))
    c.d.polygon([(sx+1, 94), (sx+7, 94), (sx+3, 78), (sx+9, 58), (sx+6, 58), (sx+1, 76)], fill=shade(trunk, .65, 1) + (255,))
    for yy in range(60, 92, 4):
        c.d.line([(sx-5, yy), (sx+1, yy+2)], fill=shade(trunk, .6, 1) + (255,))
    dk, md, lt = hx('5f7a52'), OLIVE, hx('c2d29a')
    for (dx, dy, r) in ((-22, 6, 10), (20, 8, 10), (-8, -6, 13), (10, -4, 12), (0, 8, 12), (-26, 14, 7), (26, 16, 7), (-14, 14, 9), (14, 16, 9)):
        c.blob(sx+dx, 42+dy, r, dk, md, lt, 1.2)
    for _ in range(14):
        c.px(sx+c.rng.randint(-24, 24), c.rng.randint(38, 66), hx('2b2a22'))
    return c.finish()

def rock():
    c = pcanvas(24); contact_shadow(c, 24, 8)
    def chunk(pts, col):
        c.poly(pts, col, shade(col, .55, 1))
    base = STONE
    chunk([(18, 90), (14, 70), (26, 52), (44, 46), (62, 50), (74, 62), (80, 80), (76, 92), (50, 98)], shade(base, .75, 1))
    chunk([(18, 88), (14, 70), (26, 52), (44, 46), (48, 62), (44, 90)], shade(base, 1.12))
    chunk([(44, 46), (62, 50), (74, 62), (66, 66), (48, 62)], shade(base, 1.3))
    chunk([(48, 62), (66, 66), (74, 62), (80, 80), (76, 92), (50, 98), (44, 90)], shade(base, .62, 1))
    chunk([(60, 80), (70, 74), (88, 84), (86, 94), (62, 96)], shade(base, .85, 1))
    chunk([(8, 94), (12, 84), (24, 82), (26, 94)], shade(base, 1.0))
    c.line3((0, 0, 0), (0, 0, 0), BASALT)
    for (a, b) in (((30, 58), (40, 74)), ((54, 66), (58, 88)), ((70, 80), (74, 90))):
        c.d.line([a, b], fill=shade(base, .45, 1) + (255,))
    for _ in range(26):
        x = c.rng.randint(16, 80); y = c.rng.randint(50, 94)
        c.px(x, y, mix(DGRASS, base, .2) if c.rng.random() > .5 else shade(base, 1.35))
    c.blob(34, 50, 4, DGRASS, GRASS, GRASS2)
    return c.finish()

def statue():
    c = pcanvas(25); contact_shadow(c, 22, 7)
    c.box(-12, -12, 0, 12, 12, 5, TRAV, c.courses(3, 7))
    c.box(-8, -8, 5, 8, 8, 20, MARBLE, c.courses(4, 6, shade(MARBLE, .8)))
    c.box(-10, -10, 20, 10, 10, 23, MARBLE)
    # figure: toga-clad, arm raised
    sx, sy = c.P(0, 0, 23)
    for (x0, x1, y0, y1, col) in ((-4, 4, 0, 18, shade(MARBLE, .78, 1)),):
        pass
    c.d.polygon([(sx-5, sy), (sx+5, sy), (sx+4, sy-26), (sx-4, sy-26)], fill=shade(MARBLE, .95) + (255,))
    c.d.polygon([(sx+1, sy), (sx+5, sy), (sx+4, sy-26), (sx+1, sy-26)], fill=shade(MARBLE, .72, 1) + (255,))
    c.d.polygon([(sx-5, sy-26), (sx+5, sy-26), (sx+7, sy-33), (sx-7, sy-33)], fill=shade(MARBLE, 1.0) + (255,))
    c.d.line([(sx+6, sy-33), (sx+10, sy-45)], fill=shade(MARBLE, .9) + (255,), width=2)   # raised arm
    c.d.line([(sx-7, sy-31), (sx-8, sy-18)], fill=shade(MARBLE, 1.0) + (255,), width=2)
    for i in range(-3, 4, 2):
        c.d.line([(sx+i, sy-1), (sx+i, sy-20)], fill=shade(MARBLE, .7, 1) + (255,))
    c.ell(sx, sy-38, 3.6, 4.0, shade(MARBLE, 1.08), shade(MARBLE, .55, 1))
    c.ell(sx, sy-40, 3.8, 2.2, shade(hx('6a8f56'), 1.0))  # laurel wreath
    return c.finish()

def column_ruin():
    c = pcanvas(26); contact_shadow(c, 26, 8)
    c.box(-17, -12, 0, 19, 12, 3, TRAV, c.courses(3, 8))
    c.column(-9, -3, 3, 52, 5, MARBLE)
    # broken second column (stump + jagged top)
    c.column(10, 4, 3, 24, 5, MARBLE, cap=False)
    sx, sy = c.P(10, 4, 22)
    c.poly([(sx-4, sy), (sx-2, sy-5), (sx, sy-1), (sx+2, sy-6), (sx+4, sy)], shade(MARBLE, .9))
    # fallen drums
    for (x, y, z) in ((16, -2, 0), (4, 10, 0), (-2, 11, 0)):
        c.box(x-3, y-3, 3, x+3, y+3, 8, shade(MARBLE, .95), edge=.6)
    c.ell(*c.P(4, 10, 8), 4, 2.2, shade(MARBLE, 1.1), shade(MARBLE, .6, 1))
    # ivy
    for (x, y, z) in ((-10, 1, 8), (-10, 1, 14), (10, 7, 8), (-4, 11, 3)):
        sx, sy = c.P(x, y, z)
        c.blob(sx, sy, 3.2, shade(DGRASS, .7, 1), DGRASS, GRASS2, 1.4)
    c.d.line([c.P(-10, 1, 3)[0:2], c.P(-10, 1, 20)[0:2]] if False else [(0, 0), (0, 0)], fill=(0, 0, 0, 0))
    return c.finish()

TILES = {
    'grass': lambda: finish_tile(make_block(grassfn(31), 31)),
    'grass-alt': lambda: finish_tile(make_block(grassfn(32, True), 32)),
    'dirt': lambda: finish_tile(make_block(dirtfn(33), 33, edge_col=hx('b88b58'))),
    'plaza': lambda: finish_tile(make_block(plazafn(34), 34, edge_col=hx('a8ab6a'))),
    'road': lambda: finish_tile(make_block(roadfn(35), 35)),
    'water': lambda: finish_tile(make_block(waterfn(36), 36, waterfall=waterfall_for(36))),
    'bridge': bridge_tile,
}
PROPS = dict(cypress=cypress, **{'umbrella-pine': umbrella_pine}, olive=olive, rock=rock, statue=statue, **{'column-ruin': column_ruin})

if __name__ == '__main__':
    out = pathlib.Path(sys.argv[1]); out.mkdir(parents=True, exist_ok=True)
    for k, fn in {**TILES, **PROPS}.items():
        save_webp(fn(), out / f'{k}.webp'); print('wrote', k)
