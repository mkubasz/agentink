"""Nine building sprites (210x210 WebP) for the Rome world pack. Run: python buildings.py <outdir>"""
import sys, pathlib, math
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from lib import *

def canvas(seed): return Canvas(105, 105, 52, 74, 2, seed)

def apron(c, r=21, col=TRAV, n=90):
    pts = [c.P(-r, -r), c.P(r, -r), c.P(r, r), c.P(-r, r)]
    c.poly(pts, shade(col, .95))
    for _ in range(n):
        x = c.rng.uniform(-r*.9, r*.9); y = c.rng.uniform(-r*.9, r*.9)
        if abs(x)+abs(y) < r*1.2:
            sx, sy = c.P(x, y); c.px(sx, sy, shade(col, c.rng.choice([.8, 1.1])))

def forge():
    c = canvas(11); apron(c, 21, hx('b9a88a'))
    # chimney (back-left) + smoke
    c.box(-14, -12, 0, -8, -6, 40, hx('a38b6a'), c.courses(3, 4))
    c.box(-15, -13, 40, -7, -5, 43, hx('7a6a55'))
    # main workshop: stone walls, terracotta roof
    c.box(-16, -14, 0, 10, 10, 20, PLASTER, c.courses(5, 8, shade(PLASTER, .8)))
    c.hole(('y', 10), -9, -1, 0, 8, glow=None, depth_col=(48, 26, 20))
    c.quad3([(-8, 10, 0), (-2, 10, 0), (-2, 10, 5), (-8, 10, 5)], hx('e8741c'), 0)
    c.ell(*c.P(-5, 10, 3), 2, 2, hx('ffd45a'))
    c.gable(-16, -14, 10, 10, 20, 14, TERRA, 'x', 3, 3)
    c.smoke(*c.P(-11, -9, 45), 4)
    # lean-to rack shed (front-right) with shields and gladii
    for (px_, py_) in ((12, 2), (12, 18), (24-6, 18)):
        c.box(px_-.8, py_-.8, 0, px_+.8, py_+.8, 16, DWOOD)
    c.quad3([(11, 1, 16), (19, 1, 14), (19, 19, 14), (11, 19, 16)], shade(TERRA2, .95), .6)
    c.quad3([(11, 19, 16), (19, 19, 14), (19, 19, 13), (11, 19, 15)], DWOOD)
    # rack (right face plane x=19): shields
    c.box(17.2, 3, 3, 18.6, 17, 5, WOOD)
    for i, yy in enumerate((5.5, 9.5, 13.5)):
        sx, sy = c.P(18.4, yy, 10)
        c.ell(sx, sy, 2.7, 3.2, RED, shade(RED, .5)); c.ell(sx, sy, 1.1, 1.1, GOLD)
        c.line3((18.4, yy, 6), (18.4, yy, 13), hx('c8ccd2'))
    # anvil + water trough
    c.box(2, 14, 0, 7, 18, 2, DSTONE); c.box(3, 15, 2, 6, 17, 5, hx('3a3c44'), top=hx('6a6d78'))
    c.box(-18, 4, 0, -12, 13, 4, WOOD); c.quad3([(-17.5, 5, 3.6), (-12.5, 5, 3.6), (-12.5, 12, 3.6), (-17.5, 12, 3.6)], WATER, 0)
    return c.finish()

def garrison():
    c = canvas(12); apron(c, 21, hx('b09a72'))
    # barracks at back: long low building, red roof
    c.box(-18, -18, 0, 8, -4, 22, TRAV, c.courses(4, 7))
    c.gable(-18, -18, 8, -4, 22, 12, hx('9a3a2c'), 'x', 2, 3)
    # palisade along +y edge and +x edge
    for i in range(-18, 20, 3):
        if -3 < i < 6: continue
        c.box(i-1.2, 17.5, 0, i+1.2, 19.5, 17+(i%2), WOOD)
        sx, sy = c.P(i, 19.5, 13+(i%2)); c.poly([(sx-2, sy), (sx+2, sy), (sx, sy-3)], shade(WOOD, 1.15))
    for j in range(-18, 17, 3):
        c.box(18.5, j-1.2, 0, 20.5, j+1.2, 17+(j%2), shade(WOOD, .92))
        sx, sy = c.P(20.5, j, 13+(j%2)); c.poly([(sx-2, sy), (sx+2, sy), (sx, sy-3)], shade(WOOD, .8))
    # gate posts + lintel
    c.box(-4, 16.5, 0, -1.5, 20.5, 20, DWOOD, c.courses(3, 3, shade(DWOOD, .6)))
    c.box(5, 16.5, 0, 7.5, 20.5, 20, DWOOD)
    c.box(-4.5, 16.5, 17, 8, 20.5, 21, WOOD)
    # standard pole with red banner
    c.box(10, 0, 0, 11.4, 1.4, 56, DWOOD)
    c.quad3([(11.4, 0.5, 53), (11.4, 0.5, 42), (11.4, 9, 40), (11.4, 9, 50)], RED, .5)
    c.quad3([(11.4, 0.5, 48), (11.4, 0.5, 46.5), (11.4, 9, 44.5), (11.4, 9, 46)], GOLD, 0)
    sx, sy = c.P(10.7, 0.7, 58); c.ell(sx, sy, 2.2, 2.2, GOLD, shade(GOLD, .6))
    # tents / shields stack
    for k, yy in enumerate((-2, 3)):
        c.box(-14, yy, 0, -11, yy+3, 3, STONE)
        c.ell(*c.P(-12.5, yy+1.5, 4), 3, 1.8, RED, shade(RED, .6))
    return c.finish()

def gate():
    c = canvas(13); apron(c, 23, hx('c0b498'))
    # base steps
    c.box(-26, -9, 0, 26, 10, 3, TRAV, c.courses(3, 8))
    # main body: wide along x, shallow in y
    c.box(-22, -7, 3, 22, 7, 44, MARBLE, c.courses(4, 9, shade(MARBLE, .78)))
    # side arches and big arch (left face = +y plane at y=7)
    c.hole(('y', 7), -6, 6, 3, 24, depth_col=(70, 58, 52), glow=hx('f2e2b0'), frame=hx('8c8472'))
    c.hole(('y', 7), -18, -12.5, 3, 13, depth_col=(78, 66, 58), frame=hx('8c8472'))
    c.hole(('y', 7), 12.5, 18, 3, 13, depth_col=(78, 66, 58), frame=hx('8c8472'))
    # right face relief panels (x=22)
    for (a, b) in ((-5, 5),):
        c.quad3([(22, a, 14), (22, b, 14), (22, b, 34), (22, a, 34)], shade(MARBLE, .6, 1), .5)
    # half columns
    for xx in (-21, -10, 10, 21):
        c.column(xx, 8.6, 3, 38, 2.1, MARBLE)
    # entablature + gilded attic band
    c.box(-24, -8.5, 44, 24, 9, 48, MARBLE)
    c.box(-18, -6, 48, 18, 8, 58, MARBLE, c.courses(3, 9, shade(MARBLE, .8)))
    c.quad3([(-16, 8.1, 50), (16, 8.1, 50), (16, 8.1, 56), (-16, 8.1, 56)], GOLD, .6)
    for xx in range(-15, 16, 4):
        c.line3((xx, 8.2, 51.5), (xx+2, 8.2, 51.5), shade(GOLD, .7)); c.line3((xx, 8.2, 54), (xx+2.5, 8.2, 54), shade(GOLD, .7))
    c.box(-19.5, -7, 58, 19.5, 8.5, 60, MARBLE)
    # quadriga silhouette (bronze)
    c.box(-12, -1, 60, 12, 3, 63, BRONZE)
    for xx in (-9, -4.5, 4.5, 9):
        c.box(xx-1.4, 0, 63, xx+1.4, 2, 68, shade(BRONZE, 1.1))
    c.box(-3, -.5, 63, 3, 2.5, 69, hx('8a5f26')); c.ell(*c.P(0, 1, 72), 2.2, 2.2, shade(BRONZE, 1.2), shade(BRONZE, .5))
    return c.finish()

def guildboard():
    c = canvas(14); apron(c, 20, hx('b4a58a'))
    c.box(-18, -12, 0, 18, 14, 3, TRAV, c.courses(3, 8))
    c.box(-14, -8, 3, 14, 10, 7, hx('b7aa8e'), c.courses(3, 7))
    # posts and wooden album board (faces +y)
    c.box(-13, -3, 7, -10.5, -1, 40, DWOOD); c.box(10.5, -3, 7, 13, -1, 40, DWOOD)
    c.box(-13, -3.5, 24, 13, -1, 39, hx('7a5430'))
    c.quad3([(-12, -3.4+4.6, 25.5)]*4, WOOD, 0)
    c.quad3([(-11.5, -1, 26), (11.5, -1, 26), (11.5, -1, 37.5), (-11.5, -1, 37.5)], hx('a9774a'), .5)
    # tablets (cream rectangles with abstract incised lines)
    cols = [hx('f6ecc8'), hx('e9d9a8'), hx('fbf3d8')]
    k = 0
    for row, (z0, z1) in enumerate(((27, 31.5), (32.5, 36.5))):
        xs = -10.5
        while xs < 9:
            wdt = c.rng.choice([4, 5, 6])
            if xs + wdt > 11: break
            col = cols[k % 3]; k += 1
            c.quad3([(xs, -0.9, z0), (xs+wdt, -0.9, z0), (xs+wdt, -0.9, z1), (xs, -0.9, z1)], col, .55)
            c.line3((xs+.8, -.8, z1-1.4), (xs+wdt-.8, -.8, z1-1.4), shade(col, .65))
            c.line3((xs+.8, -.8, z1-2.8), (xs+wdt-1.6, -.8, z1-2.8), shade(col, .65))
            xs += wdt + 1.2
    # little roof
    c.gable(-14, -4, 14, -0.5, 40, 6, TERRA, 'x', 2, 2)
    # amphora and torch bracket
    c.ell(*c.P(15, 12, 7), 3, 1.6, shade(TERRA, .8)); c.ell(*c.P(15, 12, 11), 2.6, 4, TERRA2, shade(TERRA, .6))
    c.ell(*c.P(15, 12, 16), 1.6, 1, shade(TERRA, .8))
    c.box(-17, 9, 0, -15.5, 10.5, 20, STONE); c.flame(*c.P(-16.2, 9.7, 24), .8)
    return c.finish()

def library():
    c = canvas(15); apron(c, 23, hx('c2b69a'))
    # podium with steps on front (+y)
    c.box(-22, -18, 0, 22, 18, 4, TRAV, c.courses(4, 9))
    c.box(-10, 18, 0, 10, 21.5, 2.5, TRAV); c.box(-12, 18, 0, 12, 20, 1.2, TRAV)
    # cella/hall
    c.box(-18, -16, 4, 18, 13, 30, MARBLE, c.courses(4, 9, shade(MARBLE, .8)))
    # scroll niches on the right wall (x=18)
    for yy in (-10, -3, 4):
        c.hole(('x', 18), yy, yy+5, 9, 18, depth_col=(66, 52, 44), frame=shade(MARBLE, .6, 1))
        for k in range(3):
            sx, sy = c.P(18.1, yy+1.5+k*1, 11.5)
            c.ell(sx, sy, 1.4, 1.1, hx('ead9ae'), shade(hx('ead9ae'), .6))
        c.line3((18.2, yy+.5, 15), (18.2, yy+4.5, 15), hx('d8c690'))
    # columned front portico (+y)
    for i, xx in enumerate((-17, -10, -3.4, 3.4, 10, 17)):
        c.column(xx, 15.5, 4, 29, 2.1, MARBLE)
    c.box(-19.5, -17, 31, 19.5, 17.5, 34, MARBLE)
    # pediment: ridge along y
    c.gable(-19.5, -17, 19.5, 17.5, 34, 11, hx('b8683e'), 'y', 0, 3, gcol=shade(MARBLE, 1.05))
    c.ell(*c.P(0, 17.6, 38.5), 3, 3, hx('c9ad6a'), shade(hx('c9ad6a'), .6))
    # banner
    return c.finish()

def oak():
    c = canvas(16)
    # forest-floor patch
    pts = [c.P(-22, -22), c.P(22, -22), c.P(22, 22), c.P(-22, 22)]
    c.poly(pts, shade(GRASS, .95))
    for _ in range(80):
        x = c.rng.uniform(-18, 18); y = c.rng.uniform(-18, 18)
        sx, sy = c.P(x, y); c.px(sx, sy, c.rng.choice([DGRASS, GRASS2]))
    # shrine (aedicula) at the front-left with altar
    c.box(-6, 4, 0, 10, 16, 3, TRAV, c.courses(3, 6))
    c.box(-4, 6, 3, 8, 14, 17, MARBLE, c.courses(4, 6, shade(MARBLE, .8)))
    c.hole(('y', 14), -1.5, 5.5, 3, 11, depth_col=(60, 46, 40))
    c.gable(-4, 6, 8, 14, 17, 6, hx('b8683e'), 'y', 1, 2, gcol=MARBLE)
    c.box(1, 17, 0, 7, 21, 6, STONE, c.courses(3, 4)); c.flame(*c.P(4, 19, 11), .9)
    # trees: two umbrella pines, one old oak, cypress
    def pine(x, y, h, s):
        sx, sy = c.P(x, y)
        c.d.polygon([(sx-1.6*s, sy), (sx+1.6*s, sy), (sx+1*s, sy-h), (sx-1*s, sy-h)], fill=DWOOD + (255,))
        c.d.line([(sx+.6*s, sy), (sx+.6*s, sy-h)], fill=shade(DWOOD, .65) + (255,))
        for dx, dy, r in ((-9, 1, 7), (8, 1, 7.5), (0, -5, 9), (-3, -1, 8), (5, -2, 8)):
            c.blob(sx+dx*s, sy-h+dy*s, r*s, shade(PINE, .55, 1), PINE, shade(PINE, 1.35))
    pine(-12, -8, 34, 1.0)
    pine(12, -12, 40, 1.15)
    sx, sy = c.P(-16, 6)
    c.d.polygon([(sx-2, sy), (sx+2, sy), (sx+1, sy-26), (sx-1, sy-26)], fill=shade(DWOOD, 1.1) + (255,))
    for dy in range(0, 30, 6):
        rr = 5 - abs(dy-14)*.12
        c.blob(sx, sy-34+dy, rr, shade(CYP, .55, 1), CYP, shade(CYP, 1.5))
    c.blob(sx, sy-38, 3.4, shade(CYP, .55, 1), CYP, shade(CYP, 1.5))
    # rocks
    for (x, y) in ((16, 10), (-20, 14)):
        sx, sy = c.P(x, y); c.blob(sx, sy-2, 3.6, shade(STONE, .6, 1), STONE, shade(STONE, 1.3))
    return c.finish()

def posthouse():
    c = canvas(17); apron(c, 22, hx('b09a72'))
    # inn main building (ridge along x), arcaded front with upper balcony
    c.box(-20, -16, 0, 6, 4, 24, PLASTER, c.courses(5, 9, shade(PLASTER, .82)))
    for xx in (-17, -11, -5, 1):
        c.hole(('y', 4), xx-2, xx+2, 0, 9, depth_col=(70, 50, 40))
    for xx in (-17, -11, -5, 1):
        c.quad3([(xx-1.5, 4.05, 15), (xx+1.5, 4.05, 15), (xx+1.5, 4.05, 20), (xx-1.5, 4.05, 20)], hx('4a3326'), .5)
    c.box(-21, 4, 12.5, 7, 6.5, 14, WOOD)
    c.gable(-20, -16, 6, 4, 24, 13, TERRA, 'x', 3, 3)
    # chimney
    c.box(-16, -10, 24, -13, -7, 38, hx('9a8468')); c.smoke(*c.P(-14.5, -8.5, 40), 3)
    # stable lean-to on right with hay
    c.box(8, -14, 0, 22, 2, 3, hx('a89574'))
    for yy in (-13, 1):
        c.box(21, yy-.5, 3, 22.5, yy+1, 18, DWOOD)
    c.quad3([(8, -14, 19), (22.8, -14, 17), (22.8, 2, 17), (8, 2, 19)], shade(TERRA2, .9), .6)
    c.box(11, -10, 3, 18, -4, 9, hx('d9b84e'), top=hx('ecd070'))
    c.line3((12, -4, 5), (17, -4, 5), shade(hx('d9b84e'), .7)); c.line3((12, -4, 7.5), (17, -4, 7.5), shade(hx('d9b84e'), .7))
    # milestone
    c.box(12, 13, 0, 17, 18, 2, STONE)
    c.box(13, 14, 2, 16, 17, 14, hx('c8bda5'), c.courses(4, 3, shade(MARBLE, .6)))
    c.ell(*c.P(14.5, 15.5, 14.5), 2.6, 1.4, hx('ddd2ba')); c.line3((14.5, 17.1, 6), (14.5, 17.1, 11), hx('7a6f5a'))
    # hanging sign post
    c.box(-24, 8, 0, -22.6, 9.4, 26, DWOOD); c.box(-24, 8, 24.6, -15, 9.2, 26, DWOOD)
    c.ell(*c.P(-17, 8.6, 20), 2.8, 3, RED, shade(RED, .5)); c.ell(*c.P(-17, 8.6, 20), 1.1, 1.1, GOLD)
    return c.finish()

def watchtower():
    c = canvas(18); apron(c, 20, hx('b4a58a'))
    c.box(-14, -14, 0, 14, 14, 5, TRAV, c.courses(5, 8))
    # tapering tower: two stacked boxes of decreasing size
    c.box(-10, -10, 5, 10, 10, 30, STONE, c.courses(4, 5))
    c.box(-8.8, -8.8, 30, 8.8, 8.8, 46, hx('a39e92'), c.courses(4, 5))
    c.hole(('y', 10), -2, 2, 5, 15, depth_col=(48, 36, 32), frame=shade(MARBLE, .7, 1))
    # arrow slits
    for (x, z) in ((-5, 22), (5, 22), (0, 38)):
        c.quad3([(x-.8, 8.9 if z > 30 else 10, z), (x+.8, 8.9 if z > 30 else 10, z), (x+.8, 8.9 if z > 30 else 10, z+5), (x-.8, 8.9 if z > 30 else 10, z+5)], (30, 22, 22), 0)
    for (y, z) in ((-4, 38), (4, 38), (-4, 22), (4, 22)):
        c.quad3([(10, y-.8, z), (10, y+.8, z), (10, y+.8, z+5), (10, y-.8, z+5)], (30, 22, 22), 0) if z < 30 else \
            c.quad3([(8.8, y-.8, z), (8.8, y+.8, z), (8.8, y+.8, z+5), (8.8, y-.8, z+5)], (30, 22, 22), 0)
    # projecting platform
    c.box(-12, -12, 46, 12, 12, 50, hx('b8b2a4'), c.courses(2, 5))
    # crenellations
    for t in range(-11, 12, 5):
        c.box(t-1.4, 10.4, 50, t+1.4, 12, 54, hx('b8b2a4'))
        c.box(10.4, t-1.4, 50, 12, t+1.4, 54, shade(hx('b8b2a4'), .9))
    # brazier with beacon fire
    c.box(-1, -1, 50, 1, 1, 56, DWOOD)
    c.ell(*c.P(0, 0, 57), 4.5, 2.4, BRONZE, shade(BRONZE, .55)); c.ell(*c.P(0, 0, 58), 3.5, 1.6, hx('3a2a22'))
    c.flame(*c.P(0, 0, 62), 1.5)
    c.smoke(*c.P(0, 0, 67), 2, (140, 130, 130))
    # red pennant
    return c.finish()

def windmill():
    c = canvas(19)
    c.poly([c.P(-26, -12), c.P(26, -12), c.P(26, 14), c.P(-26, 14)], shade(GRASS, .95))
    for _ in range(90):
        x = c.rng.uniform(-24, 24); y = c.rng.uniform(-10, 12); sx, sy = c.P(x, y); c.px(sx, sy, c.rng.choice([DGRASS, GRASS2]))
    SAND2 = hx('d3c29c')
    c.box(-24, -3, 0, 20, 3, 34, SAND2, c.courses(4, 7, shade(SAND2, .78)))
    for xx in (-15, -3.5, 8, 19.5)[:3]:
        pass
    for xx in (-17, -6, 5, 16):
        c.hole(('y', 3), xx-4, xx+4, 0, 17, depth_col=(90, 78, 62), glow=shade(GRASS, .8), frame=hx('8f7e5d'))
    c.box(-25, -4, 34, 21, 4, 37, hx('d9cba8'))
    c.quad3([(-24, -2.5, 37), (24, -2.5, 37), (24, 2.5, 37), (-24, 2.5, 37)], WATER, 0)
    c.quad3([(-25, 4, 37), (21, 4, 37), (21, 4, 39), (-25, 4, 39)], hx('c4b48e'), .6)
    c.line3((-22, 0, 37), (20, 0, 37), hx('9fdcf0'))
    c.box(20, -3, 0, 24, 3, 10, STONE, c.courses(3, 4))
    c.quad3([(20, -1.5, 37), (27, -1.5, 33), (27, 1.5, 33), (20, 1.5, 37)], DWOOD)
    c.quad3([(25.5, -1, 33), (26.5, -1, 33), (26.5, -1, 20), (25.5, -1, 20)], hx('7fc7e6'), 0)
    wx, wz, R = 27, 14, 12
    angs = [2*math.pi*i/28 for i in range(28)]
    ring = [c.P(wx, R*math.cos(a), wz + R*math.sin(a)) for a in angs]
    inner = [c.P(wx, (R-2.6)*math.cos(a), wz + (R-2.6)*math.sin(a)) for a in angs]
    c.poly(ring, DWOOD, shade(DWOOD, .5)); c.poly(inner, hx('4d6c7a'))
    for i in range(8):
        a = 2*math.pi*i/8
        c.d.line([tuple(round(v) for v in c.P(wx, 0, wz)), tuple(round(v) for v in c.P(wx, (R-1)*math.cos(a), wz+(R-1)*math.sin(a)))], fill=WOOD + (255,))
        bx, by = c.P(wx, R*math.cos(a), wz + R*math.sin(a)); c.ell(bx, by, 1.5, 1.5, WOOD, shade(WOOD, .5))
    sx, sy = c.P(wx, 0, wz); c.ell(sx, sy, 2, 2, BRONZE, shade(BRONZE, .5))
    c.poly([c.P(24, 6), c.P(32, 6), c.P(32, -6), c.P(24, -6)], hx('5aa6c4'), hx('3c7a96'))
    return c.finish()

ALL = dict(forge=forge, garrison=garrison, gate=gate, guildboard=guildboard, library=library,
           oak=oak, posthouse=posthouse, watchtower=watchtower, windmill=windmill)

if __name__ == '__main__':
    out = pathlib.Path(sys.argv[1]); out.mkdir(parents=True, exist_ok=True)
    for name, fn in ALL.items():
        save_webp(fn(), out / f'{name}.webp')
        print('wrote', name)
