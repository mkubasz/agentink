"""Eight Ancient-Rome characters: 512x512 busts and 384x384 three-quarter standing figures.
Run: python characters.py <out-dir> [ids...]   (needs Pillow, numpy, scipy; original work, no external art)

Painted by paint.py (rounded-volume lighting, key light top-left, cool shadows, warm bounce) at 3-4x the final
size and box-filtered down, so edges are smooth and there is no dither. Faces come from face.py.
"""
import sys, math, pathlib
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import numpy as np
from PIL import Image
from lib import hx, save_webp
from paint import Painter, spline, rgb
from face import face, mixc, skin_ramp

H = hx
GOLD = H('e6b93e'); BRONZE = H('b9803a'); STEEL = H('aab4c0'); IRON = H('8e98a4')
RED = H('b02a2a'); DRED = H('6e1c24'); PURPLE = H('72378f'); CREAM = H('efe5cc'); LINEN = H('e9dfc6')
LEAF = H('5a9a3c'); LEATHER = H('86562c'); DLEATHER = H('5a3a20')
SK = dict(caesar=H('e0b48c'), cleo=H('cf9462'), hannibal=H('a8693a'), marcus=H('e6bd98'), centurion=H('d49a68'),
          legionary=H('e2ae82'), carth=H('94592c'), gaul=H('f0c6a6'))


def cloth(P, m, col, **k):
    k.setdefault('round', .4); k.setdefault('tex', .05); k.setdefault('edge', .6)
    return P.shape(m, col, **k)


def metal(P, m, col, **k):
    k.setdefault('round', .5); k.setdefault('spec', .85); k.setdefault('spec_pow', 14); k.setdefault('k', 1.4)
    k.setdefault('edge', .75); k.setdefault('tex', .012); k.setdefault('bounce', .28)
    return P.shape(m, col, **k)


def skin(P, m, sk, **k):
    k.setdefault('round', .9); k.setdefault('edge', .6); k.setdefault('tex', .02)
    return P.shape(m, sk, ramp=skin_ramp(sk), **k)


def hair(P, m, col, n=0, **k):
    k.setdefault('round', .6); k.setdefault('tex', .07); k.setdefault('edge', .55)
    P.shape(m, col, **k)
    return m


def strands(P, clip, pts_list, col, w=1.6, a=.5):
    for pts in pts_list:
        P.ink(pts, w, col, a, .25, clip=clip, w1=w * .3)


def dk(c, f):
    return tuple(max(0, min(255, int(v * f))) for v in c)


def rect(P, x0, y0, x1, y1):
    return P.rect(x0, y0, x1, y1)


def laurel(P, cx, cy, R, n=11, gold=False):
    """Wreath of shaded leaf pairs following the forehead curve (front arc, temple to temple)."""
    cols = (H('e2b84a'), H('f0cf6a')) if gold else (LEAF, H('7db04a'))
    for i in range(n):
        t = math.pi * (i + .5) / n
        x = cx + R * (.06 + .98 * math.cos(t)); y = cy - .74 * R + .33 * R * math.sin(t)
        tang = math.atan2(.33 * math.cos(t), -.98 * math.sin(t))
        for j, off in enumerate((-1, 1)):
            lm = P.ell(x + off * R * .02, y - off * R * .06, R * .16, R * .062, rot=tang + off * .55 + math.pi)
            metal(P, lm, cols[(i + j) % 2], round=.9, edge=.5, tex=.04, spec=.25, k=1.1)


# ================================================================== figures (384x384, 3/4 view facing lower right)
FS = 384
K = dict(head=(205, 76), R=30, sh_n=(150, 138), sh_f=(244, 130), hip_n=(172, 222), hip_f=(224, 218),
         knee_n=(166, 280), foot_n=(168, 330), knee_f=(232, 276), foot_f=(246, 322))


def fig_new(seed):
    P = Painter(FS, 4, seed)
    P.ground(204, 336, 76, 17, .5)
    return P


def leg(P, hip, knee, foot, r0, r1, col):
    m = P.cap(hip, knee, r0, r0 * .86) | P.cap(knee, (foot[0], foot[1] - 8), r0 * .86, r1)
    skin(P, m, col, round=.8)
    P.glaze(P.ell(knee[0] + 2, knee[1] - 2, r0 * .55, r0 * .45), (255, 225, 190), .18, 2, clip=m)
    return m


def sandal(P, foot, col=DLEATHER, strap=LEATHER, toe=(21, 9), toe_dx=14, boot=False):
    fx, fy = foot
    sole = P.ell(fx + toe_dx * .5, fy + 3, toe[0], toe[1] * .8, rot=.12)
    cloth(P, sole, dk(col, .7), round=.9, edge=.7)
    top = P.ell(fx + toe_dx * .5 + 1, fy - 1, toe[0] - 3, toe[1] * .75, rot=.12)
    cloth(P, top, col, round=.9, edge=.6, tex=.03)
    if boot:
        b = P.cap((fx, fy - 6), (fx - 1, fy - 34), 12, 12)
        cloth(P, b, col, round=.7)
    else:
        for i in range(3):
            xx = fx - 8 + i * 9
            P.ink([(xx, fy - 9), (xx + 6, fy + 1)], 2.2, strap, .9, .3)


def hand(P, p, r, sk):
    skin(P, P.ell(p[0], p[1], r, r * .92), sk, round=.9, edge=.7)


def arm(P, sh, el, wr, r0, r1, col, sk=None):
    m = P.cap(sh, el, r0, r0 * .85) | P.cap(el, wr, r0 * .85, r1)
    if sk is not None:
        skin(P, m, sk, round=.85)
    else:
        cloth(P, m, col, round=.7, edge=.6)
    return m


def sleeve(P, sh, el, r0, r1, col):
    m = P.cap(sh, el, r0, r1)
    cloth(P, m, col, round=.7)
    return m


def shaft(P, p0, p1, w, col=None, w1=None):
    m = P.line([p0, p1], w, w1, smooth=False)
    cloth(P, m, col or H('8c5a2e'), round=.9, edge=.7, tex=.08)
    return m


def head_fig(P, sk, **kw):
    hx_, hy_ = K['head']
    kw.setdefault('neck', 128)
    return face(P, hx_, hy_, K['R'], sk, **kw)


def cuirass_bands(P, torso, y0, y1, step, col=(50, 56, 70)):
    for i, yy in enumerate(range(y0, y1, step)):
        P.ink([(150 + i, yy), (198, yy + 5), (246 - i, yy - 4)], 1.8, col, .85, .35, clip=torso)
        P.ink([(150 + i, yy - 2), (198, yy + 3), (246 - i, yy - 6)], 1.2, (240, 244, 250), .45, .3, clip=torso)


def skirt_folds(P, m, xs=(170, 196, 222), y0=214, y1=262):
    for x in xs:
        P.fold([(x, y0), (x + 3, (y0 + y1) / 2), (x - 1, y1)], 2.6, clip=m)


TORSO = [(146, 128), (190, 118), (246, 124), (252, 156), (238, 206), (162, 214), (148, 170)]


def head_caesar(P):
    sk = SK['caesar']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.45, age=.55, hollow=.5, mood=-.1, jaw=.85, chin=1.0, nose_len=1.15, bags=.5, brow_slant=-.2)
    fx = P.poly([(cx - 31, cy + 2), (cx - 30, cy - 30), (cx - 6, cy - 44), (cx + 22, cy - 38), (cx + 30, cy - 22), (cx + 14, cy - 28), (cx - 4, cy - 26), (cx - 20, cy - 20), (cx - 24, cy - 4)])
    hair(P, fx, H('a89472'))
    strands(P, fx, [[(cx - 22 + i * 6, cy - 34 + abs(i - 3)), (cx - 18 + i * 6, cy - 22)] for i in range(8)], H('6a5a40'), 1.2, .6)
    laurel(P, cx, cy, R, 10)


def head_cleopatra(P):
    sk = SK['cleo']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.25, lash=1, kohl=1, mood=.05, jaw=.8, chin=.95, lip=.8, blush=.4, cheek=.4, lids=.3, eye=(40, 30, 24), nose_w=.85, brow_slant=.15)
    front = P.poly([(cx - 33, cy + 6), (cx - 34, cy - 36), (cx - 4, cy - 50), (cx + 28, cy - 38), (cx + 33, cy - 8), (cx + 22, cy - 10), (cx + 4, cy - 15), (cx - 16, cy - 13), (cx - 26, cy - 4)])
    hair(P, front, H('1c1a2a'), tex=.03, spec=.35, spec_pow=10)
    metal(P, P.line([(cx - 30, cy - 26), (cx - 4, cy - 36), (cx + 28, cy - 24)], 5, 5), H('e6b93e'), round=.9)
    cobra = P.poly([(cx + 8, cy - 34), (cx + 16, cy - 34), (cx + 16, cy - 50), (cx + 10, cy - 58), (cx + 6, cy - 50)])
    metal(P, cobra, H('e6b93e'), round=.9)
    collar = P.poly([(cx - 34, cy + 50), (cx + 30, cy + 48), (cx + 46, cy + 66), (cx + 8, cy + 82), (cx - 40, cy + 68)])
    metal(P, collar, H('e6b93e'), round=.6, k=1.2)
    for i in range(5):
        P.ink(spline([(cx - 34 + i * 2, cy + 54 + i * 5), (cx + 6, cy + 62 + i * 4), (cx + 44 - i * 3, cy + 56 + i * 3)], False), 1.8, (40, 120, 150) if i % 2 else (190, 50, 40), .9, .3, clip=collar)


def head_hannibal(P):
    sk = SK['hannibal']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=1.0, brow_slant=.9, age=.3, hollow=.55, mood=-.3, jaw=1.0, scar=[(.1, -.62), (.28, -.2), (.42, .12)], bad_eye='far', eye=(30, 20, 16), nose_len=1.1, hook=.5, bags=.6)
    beard = P.poly([(cx - 32, cy + 6), (cx - 24, cy + 30), (cx - 6, cy + 46), (cx + 20, cy + 40), (cx + 32, cy + 14), (cx + 24, cy + 20), (cx + 6, cy + 24), (cx - 20, cy + 22)])
    hair(P, beard, H('221a18'), tex=.08)
    strands(P, beard, [[(cx - 24 + i * 6, cy + 16), (cx - 24 + i * 6 + 2, cy + 40)] for i in range(9)], H('6a5a50'), 1.2, .5)
    stash = P.poly([(cx - 6, cy + 24), (cx + 12, cy + 22), (cx + 26, cy + 24), (cx + 16, cy + 30), (cx - 2, cy + 28)])
    hair(P, stash, H('221a18'), tex=.08)
    cheekg = P.poly([(cx - 30, cy - 6), (cx - 36, cy + 22), (cx - 20, cy + 40), (cx - 14, cy + 6)])
    metal(P, cheekg, H('b88438'), round=.5)
    dome = P.ell(cx - 1, cy - 10, R * 1.08, R * 1.04) & rect(P, 0, 0, FS, cy - 12)
    metal(P, dome, H('c4903e'), round=.85, k=1.3)
    metal(P, P.line([(cx - 29, cy - 14), (cx + 2, cy - 16), (cx + 30, cy - 10)], 6, 5), H('a8742c'), round=.9)
    crest = P.poly([(cx - 34, cy - 30), (cx - 14, cy - 56), (cx + 18, cy - 62), (cx + 44, cy - 46), (cx + 24, cy - 42), (cx + 2, cy - 44), (cx - 18, cy - 32)])
    hair(P, crest, H('b8262e'), tex=.08, round=.7)
    strands(P, crest, [[(cx - 28 + i * 5, cy - 34 - i % 3 * 4), (cx - 24 + i * 5, cy - 52 + i)] for i in range(12)], H('4a1018'), 1.3, .6)


def head_marcus(P):
    sk = SK['marcus']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.5, age=.3, hollow=.2, mood=-.05, jaw=.95, bags=.4, brow_slant=-.3, eye=(70, 56, 40), lids=.6)
    hairm = P.poly([(cx - 32, cy - 6), (cx - 30, cy - 38), (cx - 4, cy - 48), (cx + 26, cy - 34), (cx + 30, cy - 16), (cx + 14, cy - 24), (cx - 4, cy - 26), (cx - 18, cy - 20)])
    hair(P, hairm, H('9a8a74'))
    for i in range(14):
        a = i * .75
        P.ink([(cx - 28 + i * 4.2, cy - 30 - 8 * math.sin(i * .6)), (cx - 28 + i * 4.2 + 2, cy - 38)], 3.4, H('b0a088'), .7, .4)
    beard = P.poly([(cx - 34, cy + 4), (cx - 28, cy + 34), (cx - 6, cy + 52), (cx + 22, cy + 46), (cx + 34, cy + 14), (cx + 22, cy + 22), (cx + 4, cy + 26), (cx - 22, cy + 22)])
    hair(P, beard, H('9a8a74'), tex=.08)
    for i in range(30):
        bx = cx - 30 + (i % 10) * 6; by = cy + 14 + (i // 10) * 11 + (3 if (i % 2) else 0)
        P.ink([(bx, by), (bx + 1, by + .1)], 5.2, H('b6a68e'), .55, .5, clip=beard)
        P.ink([(bx + 2, by + 2), (bx + 3, by + 2.1)], 3.4, H('6a5a46'), .45, .5, clip=beard)
    laurel(P, cx, cy, R, 10)


def head_centurion(P):
    sk = SK['centurion']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=1.0, brow_slant=.6, age=.85, hollow=.6, mood=-.35, jaw=1.12, chin=1.05, bags=.7, scar=[(-.55, -.1), (-.3, .3), (-.1, .66), (.05, .9)], mouth_w=.95, stubble=.9, eye=(60, 44, 30))
    guard = P.poly([(cx - 30, cy - 2), (cx - 34, cy + 22), (cx - 18, cy + 40), (cx + 6, cy + 42), (cx - 6, cy + 14)])
    metal(P, guard, H('c4ccd6'), round=.45)
    dome = P.ell(cx - 1, cy - 8, R * 1.08, R * 1.02) & rect(P, 0, 0, FS, cy - 6)
    metal(P, dome, H('d3dae2'), round=.85, k=1.25)
    metal(P, P.line([(cx - 29, cy - 8), (cx + 2, cy - 10), (cx + 30, cy - 6)], 6, 5), H('b0b9c5'), round=.9)
    cr = P.poly([(cx - 52, cy - 30), (cx - 30, cy - 56), (cx + 2, cy - 64), (cx + 36, cy - 56), (cx + 56, cy - 36), (cx + 30, cy - 44), (cx + 2, cy - 46), (cx - 28, cy - 42)])
    hair(P, cr, H('c02a2e'), tex=.07, round=.7)
    strands(P, cr, [[(cx - 46 + i * 5, cy - 34 - math.sin(i * .26) * 22), (cx - 44 + i * 5, cy - 46 - math.sin(i * .26) * 24)] for i in range(20)], H('5a1016'), 1.3, .55)


def head_carthaginian(P):
    sk = SK['carth']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.9, brow_slant=.3, age=.1, hollow=.3, mood=.05, jaw=1.0, eye=(30, 20, 14), nose_len=1.1, nose_w=1.1, lids=.55)
    beard = P.poly([(cx - 32, cy + 6), (cx - 24, cy + 32), (cx - 6, cy + 48), (cx + 20, cy + 42), (cx + 32, cy + 14), (cx + 24, cy + 18), (cx + 4, cy + 22), (cx - 20, cy + 20)])
    hair(P, beard, H('1e1816'), tex=.08)
    strands(P, beard, [[(cx - 24 + i * 6, cy + 16), (cx - 24 + i * 6 + 2, cy + 42)] for i in range(9)], H('6a5a50'), 1.2, .5)
    guard = P.poly([(cx - 30, cy - 4), (cx - 33, cy + 20), (cx - 18, cy + 30), (cx - 12, cy + 4)])
    metal(P, guard, H('b88438'), round=.5)
    dome = P.ell(cx - 1, cy - 10, R * 1.06, R * 1.1) & rect(P, 0, 0, FS, cy - 14)
    metal(P, dome, H('c4903e'), round=.85, k=1.3)
    metal(P, P.line([(cx - 28, cy - 16), (cx + 2, cy - 19), (cx + 29, cy - 13)], 6, 5), H('a8742c'), round=.9)
    metal(P, P.poly([(cx - 2, cy - 14), (cx + 6, cy + 14), (cx + 12, cy - 12)], smooth=False), H('b88438'), round=.6)
    pl = P.poly([(cx - 12, cy - 38), (cx + 2, cy - 62), (cx + 20, cy - 52), (cx + 14, cy - 36)])
    hair(P, pl, H('b8262e'), tex=.08, round=.7)


def head_gaul(P):
    sk = SK['gaul']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.9, brow_slant=.5, age=.1, hollow=.2, mood=-.1, jaw=1.0, eye=(60, 100, 130), stubble=0)
    hb = P.poly([(cx - 38, cy - 20), (cx - 24, cy - 48), (cx + 6, cy - 56), (cx + 34, cy - 36), (cx + 30, cy - 14), (cx + 14, cy - 26), (cx - 6, cy - 28), (cx - 22, cy - 18), (cx - 42, cy + 40), (cx - 50, cy + 52), (cx - 34, cy + 6)])
    hair(P, hb, H('c4903a'), tex=.08)
    strands(P, hb, [[(cx - 30 + i * 6, cy - 46 + abs(i - 5)), (cx - 28 + i * 6, cy - 22)] for i in range(11)], H('7a5018'), 1.5, .55)
    for sx in (-45, -52):
        P.ink([(cx + sx, cy + 6), (cx + sx - 3, cy + 30), (cx + sx - 1, cy + 58)], 6, H('c4903a'), .95, .4)
    for sgn, wid in ((-1, 1), (1, .8)):
        pass
    mo = P.poly([(cx - 12, cy + 25), (cx - 28, cy + 30), (cx - 33, cy + 46), (cx - 22, cy + 36), (cx - 2, cy + 31), (cx + 8, cy + 27), (cx + 22, cy + 31), (cx + 27, cy + 44), (cx + 18, cy + 33), (cx + 4, cy + 26)])
    hair(P, mo, H('c9953e'), tex=.08, round=.7)
    P.ink(spline([(cx - 18, cy - 4), (cx + 6, cy - 10), (cx + 24, cy - 2)], False), 3.4, H('2a6ab4'), .6, .5)
    P.ink([(cx - 20, cy + 14), (cx - 10, cy + 22)], 2.6, H('2a6ab4'), .55, .4)
    torc = P.line([(cx - 30, cy + 62), (cx - 8, cy + 74), (cx + 22, cy + 70), (cx + 36, cy + 58)], 6)
    metal(P, torc, H('e6b93e'), round=.95, k=1.2)


def head_legionary(P):
    sk = SK['legionary']
    cx, cy = K['head']; R = K['R']
    head_fig(P, sk, brow=.45, hollow=0, mood=.15, smile=.6, brow_slant=.1, jaw=.95, eye=(70, 100, 130), blush=.3)
    fr = P.poly([(cx - 24, cy - 16), (cx + 28, cy - 16), (cx + 22, cy - 6), (cx + 4, cy - 12), (cx - 16, cy - 8)])
    hair(P, fr, H('6a4a2a'))
    guard = P.poly([(cx - 30, cy - 2), (cx - 34, cy + 22), (cx - 18, cy + 44), (cx + 6, cy + 46), (cx - 6, cy + 14)])
    metal(P, guard, H('9fa8b4'), round=.45, k=1.2)
    nape = P.poly([(cx - 24, cy - 12), (cx - 40, cy + 2), (cx - 52, cy + 30), (cx - 40, cy + 40), (cx - 28, cy + 12)])
    metal(P, nape, H('96a0ac'), round=.5)
    dome = P.ell(cx - 1, cy - 8, R * 1.08, R * 1.02) & rect(P, 0, 0, FS, cy - 6)
    metal(P, dome, H('b0b9c5'), round=.85, k=1.25)
    metal(P, P.line([(cx - 28, cy - 7), (cx + 4, cy - 10), (cx + 30, cy - 5)], 7, 6), H('9aa3b0'), round=.9)
    for (rx_, ry_) in ((cx - 12, cy - 20), (cx + 12, cy - 19)):
        metal(P, P.ell(rx_, ry_, 2.5, 2.5), H('d8dde4'), round=.9, edge=.3)


def fig_legionary():
    P = fig_new(21); sk = SK['legionary']
    cx, cy = K['head']; R = K['R']
    leg(P, K['hip_f'], K['knee_f'], K['foot_f'], 15, 11, sk); sandal(P, K['foot_f'])
    leg(P, K['hip_n'], K['knee_n'], K['foot_n'], 16, 12, sk); sandal(P, K['foot_n'])
    skirt = P.poly([(150, 206), (238, 198), (254, 256), (236, 268), (206, 262), (180, 272), (150, 262), (142, 236)])
    cloth(P, skirt, RED, round=.35); skirt_folds(P, skirt)
    sh = P.poly([(232, 112), (300, 122), (304, 214), (296, 268), (238, 262), (226, 196)], n=8)
    cloth(P, sh, H('a8262a'), round=.25, edge=.8, k=.9)
    P.ink(spline([(232, 112), (300, 122), (304, 214), (296, 268)], False), 3.5, H('e2b050'), .95, .4, clip=sh)
    P.ink(spline([(226, 196), (238, 262), (296, 268)], False), 3.5, H('e2b050'), .95, .4, clip=sh)
    for a in range(4):
        P.ink([(262, 192), (262 + 34 * math.cos(a * 1.57 + .8), 192 + 30 * math.sin(a * 1.57 + .8))], 3, H('e2b050'), .7, .4, clip=sh, w1=1)
    metal(P, P.ell(262, 192, 14, 14), H('d8a640'), round=.9)
    torso = P.poly(TORSO)
    metal(P, torso, H('a7b0bb'), round=.5, k=1.25)
    cuirass_bands(P, torso, 146, 214, 11)
    for (x, y, r) in [(152, 133, 20), (240, 128, 17)]:
        for j in range(3):
            metal(P, P.ell(x, y + j * 7, r - j * 2, 8.5), H('a3acb8'), round=.8)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 214), (160, 222)], smooth=False), LEATHER, round=.6)
    for xs in range(166, 232, 16):
        cloth(P, P.poly([(xs, 218), (xs + 11, 216), (xs + 12, 246), (xs + 1, 248)], smooth=False), LEATHER, round=.6)
        metal(P, P.ell(xs + 6, 243, 2.6, 2.6), H('d6a640'), round=.9, edge=.5)
    metal(P, P.ell(198, 209, 6, 6), H('d6a640'), round=.9)
    head_legionary(P)
    arm(P, (150, 140), (136, 190), (148, 230), 14, 11, RED, sk)
    sleeve(P, (150, 140), (142, 170), 17, 15, RED)
    shaft(P, (152, 296), (156, 34), 5)
    metal(P, P.poly([(153, 46), (159, 46), (159, 18), (156, 6), (153, 18)], smooth=False), H('c3cbd6'), round=.8)
    metal(P, P.line([(155, 48), (156, 92)], 3.2, smooth=False), H('9aa3b0'), round=.9)
    hand(P, (149, 230), 10.5, sk)
    return P.finish()


def fig_caesar():
    P = fig_new(22); sk = SK['caesar']
    cx, cy = K['head']; R = K['R']
    cloak = P.poly([(150, 124), (246, 118), (284, 190), (292, 300), (250, 318), (236, 220), (196, 150)])
    cloth(P, cloak, H('a8242c'), round=.3, k=1.0)
    for pts in ([(262, 150), (270, 220), (268, 296)], [(246, 156), (252, 230), (244, 306)]):
        P.fold(pts, 3, clip=cloak)
    leg(P, K['hip_f'], K['knee_f'], K['foot_f'], 15, 11, sk); sandal(P, K['foot_f'], H('7a4a2a'))
    leg(P, K['hip_n'], K['knee_n'], K['foot_n'], 16, 12, sk); sandal(P, K['foot_n'], H('7a4a2a'))
    skirt = P.poly([(150, 206), (238, 198), (252, 262), (232, 272), (206, 264), (180, 276), (150, 268), (142, 238)])
    cloth(P, skirt, H('f0e8d6'), round=.35); skirt_folds(P, skirt)
    P.ink([(150, 262), (180, 272), (206, 260), (232, 268), (252, 258)], 3, PURPLE, .8, .4, clip=skirt)
    for yy in (212, 232):  # pteryges
        pass
    for xs in range(158, 232, 15):
        cloth(P, P.poly([(xs, 214), (xs + 13, 212), (xs + 13, 246), (xs + 2, 248)], smooth=False), H('d8c8a0'), round=.5)
    torso = P.poly(TORSO)
    metal(P, torso, H('d9ad4e'), round=.5, k=1.2)
    for s_ in (0, 1):
        P.ink(spline([(176 + s_ * 40, 146), (190 + s_ * 40, 162), (178 + s_ * 40, 180)], False), 2.4, (120, 80, 20), .8, .4, clip=torso)
    P.ink([(198, 150), (200, 205)], 2.2, (120, 80, 20), .7, .4, clip=torso)
    for yy in (190, 200):
        P.ink(spline([(160, yy), (198, yy + 8), (240, yy - 4)], False), 2, (120, 80, 20), .6, .4, clip=torso)
    for (x, y, r) in [(152, 134, 17), (242, 128, 15)]:
        cloth(P, P.ell(x, y, r, 12), H('d9ad4e'), round=.7)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 212), (160, 220)], smooth=False), H('b02a2a'), round=.6)
    metal(P, P.ell(198, 207, 5, 5), H('f0cf6a'), round=.9)
    head_caesar(P)
    arm(P, (150, 140), (136, 190), (146, 232), 14, 11, H('f0e8d6'), sk)
    sleeve(P, (150, 140), (142, 170), 17, 15, H('f0e8d6'))
    blade = P.poly([(144, 236), (152, 236), (150, 300), (146, 312)], smooth=False)
    metal(P, blade, H('cfd6de'), round=.8, k=1.0)
    metal(P, P.cap((139, 234), (158, 234), 3.2), H('d9ad4e'), round=.9)
    hand(P, (148, 230), 10.5, sk)
    return P.finish()


def fig_cleopatra():
    P = fig_new(23); sk = SK['cleo']
    cx, cy = K['head']; R = K['R']
    for (f, hh) in ((K['foot_f'], 0), (K['foot_n'], 0)):
        sandal(P, (f[0], f[1] + 4), H('d6a640'), H('d6a640'))
    hair_b = P.poly([(cx - 40, cy - 26), (cx + 6, cy - 48), (cx + 40, cy - 22), (cx + 34, cy + 30), (cx + 22, cy + 62), (cx - 38, cy + 70), (cx - 52, cy + 10)])
    hair(P, hair_b, H('1c1a2a'), tex=.03, spec=.35, spec_pow=10)
    gown = P.poly([(148, 126), (200, 118), (248, 124), (256, 200), (270, 326), (230, 338), (196, 340), (152, 334), (138, 324), (148, 220)], n=8)
    cloth(P, gown, H('f2ead8'), round=.3, k=.95, tex=.03)
    for x in range(160, 262, 10):
        P.fold([(x, 160 + (x - 160) * .02), (x + (x - 200) * .12, 250), (x + (x - 200) * .22, 330)], 2.4, clip=gown, depth=.26, hl=.15)
    cloth(P, P.poly([(150, 208), (250, 200), (252, 214), (150, 224)], smooth=False), H('d6a640'), round=.6, spec=.5)
    head_cleopatra(P)
    arm(P, (150, 140), (140, 186), (150, 226), 11, 8, H('f2ead8'), sk)
    sleeve(P, (150, 138), (144, 160), 13, 12, H('f2ead8'))
    metal(P, P.cap((140, 194), (140, 204), 9, 9), H('e6b93e'), round=.9)
    scp = shaft(P, (150, 330), (154, 56), 4.5, H('d6a640'))
    metal(P, P.line([(150, 330), (154, 56)], 4.5, smooth=False), H('e0b440'), round=.9)
    metal(P, P.ell(154, 48, 9, 12), H('e6b93e'), round=.9)
    metal(P, P.ell(154, 44, 4, 5), H('2a8aa0'), round=.9)
    hand(P, (150, 226), 9, sk)
    return P.finish()


def fig_hannibal():
    P = fig_new(24); sk = SK['hannibal']
    cx, cy = K['head']; R = K['R']
    cloak = P.poly([(150, 124), (246, 118), (276, 190), (280, 296), (246, 314), (236, 220), (196, 150)])
    cloth(P, cloak, H('5a2a36'), round=.3)
    P.fold([(256, 150), (262, 230), (258, 296)], 3, clip=cloak)
    leg(P, K['hip_f'], K['knee_f'], K['foot_f'], 15, 11, sk); sandal(P, K['foot_f'], H('4a2c1a'), boot=True)
    leg(P, K['hip_n'], K['knee_n'], K['foot_n'], 16, 12, sk); sandal(P, K['foot_n'], H('4a2c1a'), boot=True)
    skirt = P.poly([(150, 206), (238, 198), (254, 256), (236, 268), (206, 262), (180, 272), (150, 262), (142, 236)])
    cloth(P, skirt, H('7a2430'), round=.35); skirt_folds(P, skirt)
    sh = P.ell(268, 206, 40, 54, rot=.12)
    cloth(P, sh, H('7c2a2a'), round=.5, k=1.0)
    P.ink(spline([(266 + 38 * math.cos(a / 8 * 6.28), 206 + 52 * math.sin(a / 8 * 6.28)) for a in range(8)], True), 4, H('c89040'), .95, .4, clip=sh)
    metal(P, P.ell(266, 204, 11, 11), H('d1a04a'), round=.9)
    torso = P.poly(TORSO)
    metal(P, torso, H('b88438'), round=.5, k=1.3)
    for s_ in (0, 1):
        P.ink(spline([(172 + s_ * 44, 146), (186 + s_ * 44, 164), (174 + s_ * 44, 182)], False), 2.4, (90, 52, 14), .8, .4, clip=torso)
    P.ink([(198, 150), (200, 205)], 2, (90, 52, 14), .7, .4, clip=torso)
    for (x, y, r) in [(152, 134, 18), (242, 128, 16)]:
        metal(P, P.ell(x, y, r, 12), H('b88438'), round=.8)
    for xs in range(158, 236, 13):
        cloth(P, P.poly([(xs, 208), (xs + 12, 206), (xs + 12, 238), (xs + 2, 240)], smooth=False), H('6a4a28'), round=.5)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 212), (160, 220)], smooth=False), H('3a2a20'), round=.6)
    head_hannibal(P)
    arm(P, (150, 140), (136, 190), (150, 232), 14, 11, H('7a2430'), sk)
    sleeve(P, (150, 140), (142, 170), 17, 15, H('7a2430'))
    blade = P.poly([(146, 236), (152, 236), (160, 280), (146, 316), (138, 312), (146, 284)], n=6)
    metal(P, blade, H('c3cbd6'), round=.8, k=1.0)
    metal(P, P.cap((138, 233), (158, 233), 3.2), H('c89040'), round=.9)
    hand(P, (148, 230), 10.5, sk)
    return P.finish()


def fig_marcus():
    P = fig_new(25); sk = SK['marcus']
    cx, cy = K['head']; R = K['R']
    for f in (K['foot_f'], K['foot_n']):
        sandal(P, f, H('7a4a2a'))
    cloak = P.poly([(150, 124), (246, 118), (282, 190), (292, 310), (240, 330), (228, 230), (196, 150)])
    cloth(P, cloak, H('7a3a92'), round=.3)
    P.fold([(262, 150), (268, 230), (262, 310)], 3, clip=cloak)
    tun = P.poly([(146, 126), (200, 118), (248, 124), (256, 210), (254, 300), (236, 316), (206, 308), (178, 318), (148, 310), (140, 230)], n=8)
    cloth(P, tun, H('f2eddc'), round=.3, tex=.03)
    for x in range(160, 250, 18):
        P.fold([(x, 190), (x + 4, 250), (x - 2, 308)], 2.8, clip=tun, depth=.28)
    for x in (178, 212):
        P.ink([(x, 126), (x + 2, 312)], 5, PURPLE, .85, .4, clip=tun)
    cloth(P, P.poly([(150, 208), (248, 200), (250, 214), (150, 224)], smooth=False), H('8a5a90'), round=.6)
    head_marcus(P)
    arm(P, (150, 140), (136, 190), (150, 230), 14, 11, H('f2eddc'), sk)
    sleeve(P, (150, 140), (142, 172), 17, 15, H('f2eddc'))
    sc = P.cap((152, 226), (154, 262), 8, 8)
    cloth(P, sc, H('e8d9a8'), round=.9)
    for yy in (230, 258):
        P.ink([(146, yy), (160, yy)], 2.2, H('b0402a'), .9, .3, clip=sc)
    hand(P, (149, 230), 10.5, sk)
    return P.finish()


def fig_centurion():
    P = fig_new(26); sk = SK['centurion']
    cx, cy = K['head']; R = K['R']
    cloak = P.poly([(150, 124), (246, 118), (284, 190), (292, 300), (252, 316), (236, 220), (196, 150)])
    cloth(P, cloak, H('b8262a'), round=.3)
    P.fold([(262, 150), (270, 230), (266, 296)], 3, clip=cloak)
    leg(P, K['hip_f'], K['knee_f'], K['foot_f'], 15, 11, sk); sandal(P, K['foot_f'], H('4a2c1a'))
    leg(P, K['hip_n'], K['knee_n'], K['foot_n'], 16, 12, sk); sandal(P, K['foot_n'], H('4a2c1a'))
    for (kn, ft) in ((K['knee_f'], K['foot_f']), (K['knee_n'], K['foot_n'])):
        g = P.cap((kn[0], kn[1] + 4), (ft[0], ft[1] - 12), 13, 11)
        metal(P, g, H('d3dae2'), round=.8, k=1.2)
    skirt = P.poly([(150, 206), (238, 198), (252, 258), (234, 268), (206, 262), (180, 272), (150, 262), (142, 236)])
    cloth(P, skirt, H('a8262a'), round=.35); skirt_folds(P, skirt)
    torso = P.poly(TORSO)
    metal(P, torso, H('c4ccd6'), round=.5, k=1.2)
    for i, yy in enumerate(range(130, 210, 9)):
        for xx in range(142 + (i % 2) * 5, 252, 10):
            sc_ = P.ell(xx, yy, 6, 4.6)
            P.glaze(sc_ & torso, (60, 70, 90), .38, .2)
            P.ink([(xx - 4, yy + 3), (xx, yy + 5), (xx + 4, yy + 3)], 1.1, (240, 246, 255), .6, .2, clip=torso)
    for (x, y, r) in [(152, 134, 19), (242, 128, 16)]:
        for j in range(2):
            metal(P, P.ell(x, y + j * 8, r, 9), H('c4ccd6'), round=.8)
    for i, xx in enumerate((176, 198, 220)):
        metal(P, P.ell(xx, 168, 8, 8), H('e2b84a'), round=.9, edge=.6)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 214), (160, 222)], smooth=False), H('5a3a20'), round=.6)
    for xs in range(164, 232, 15):
        cloth(P, P.poly([(xs, 218), (xs + 11, 216), (xs + 12, 244), (xs + 1, 246)], smooth=False), H('7a4a28'), round=.6)
    head_centurion(P)
    arm(P, (150, 140), (136, 190), (150, 232), 14, 11, H('c4ccd6'), sk)
    sleeve(P, (150, 140), (142, 170), 17, 15, H('a8262a'))
    shaft(P, (146, 268), (154, 214), 6, H('9a7040'))
    P.ink([(150, 240), (150, 242)], 7, H('7a5a30'), .6, .3)
    st = shaft(P, (153, 300), (156, 232), 6, H('a67a46'))
    metal(P, P.ell(155, 232, 7, 5), H('e2b84a'), round=.9)
    hand(P, (150, 230), 10.5, sk)
    return P.finish()


def fig_carthaginian():
    P = fig_new(27); sk = SK['carth']
    cx, cy = K['head']; R = K['R']
    leg(P, K['hip_f'], K['knee_f'], K['foot_f'], 15, 11, sk); sandal(P, K['foot_f'])
    leg(P, K['hip_n'], K['knee_n'], K['foot_n'], 16, 12, sk); sandal(P, K['foot_n'])
    skirt = P.poly([(150, 206), (238, 198), (254, 258), (236, 270), (206, 262), (180, 274), (150, 264), (142, 236)])
    cloth(P, skirt, H('3a5a82'), round=.35); skirt_folds(P, skirt)
    P.ink([(144, 262), (180, 274), (206, 262), (236, 270), (254, 256)], 3, H('c8a040'), .85, .4, clip=skirt)
    sh = P.ell(268, 204, 42, 56, rot=.1)
    cloth(P, sh, H('f0e6cc'), round=.5)
    P.ink(spline([(268 + 40 * math.cos(a / 8 * 6.28), 204 + 54 * math.sin(a / 8 * 6.28)) for a in range(8)], True), 4, H('b8842e'), .95, .4, clip=sh)
    P.ink([(268, 160), (268, 250)], 5, H('7a2a2a'), .8, .4, clip=sh); P.ink([(232, 204), (302, 204)], 5, H('7a2a2a'), .8, .4, clip=sh)
    metal(P, P.ell(266, 202, 12, 12), H('c89040'), round=.9)
    torso = P.poly(TORSO)
    cloth(P, torso, H('ece2c4'), round=.45, tex=.03)
    for yy in (150, 170, 190):
        P.fold([(150, yy), (198, yy + 8), (246, yy - 2)], 2.2, clip=torso, depth=.24)
    for (x, y, r) in [(150, 134, 17), (242, 128, 15)]:
        for j in range(2):
            cloth(P, P.poly([(x - r, y + j * 8), (x + r, y + j * 8 - 2), (x + r - 2, y + 14 + j * 8), (x - r + 2, y + 16 + j * 8)]), H('ece2c4'), round=.7)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 214), (160, 222)], smooth=False), H('b8842e'), round=.6, spec=.3)
    for xs in range(160, 232, 13):
        cloth(P, P.poly([(xs, 216), (xs + 11, 214), (xs + 11, 240), (xs + 1, 242)], smooth=False), H('e0d4b2'), round=.5)
    head_carthaginian(P)
    arm(P, (150, 140), (136, 190), (150, 232), 14, 11, H('ece2c4'), sk)
    sleeve(P, (150, 140), (142, 170), 17, 15, H('ece2c4'))
    shaft(P, (152, 304), (156, 22), 5.5)
    metal(P, P.poly([(152, 36), (160, 36), (156, 4)], smooth=False), H('b0b9c5'), round=.8)
    hand(P, (150, 230), 10.5, sk)
    return P.finish()


def fig_gaul():
    P = fig_new(28); sk = SK['gaul']
    cx, cy = K['head']; R = K['R']
    sh = P.poly([(236, 108), (284, 120), (294, 200), (282, 280), (238, 270), (228, 190)], n=8)
    cloth(P, sh, H('2e6aa0'), round=.3)
    P.ink([(262, 116), (264, 276)], 5, H('e8e0c8'), .9, .4, clip=sh)
    metal(P, P.ell(262, 196, 12, 14), H('b0b9c5'), round=.9)
    # plaid trousers
    for (hip, knee, foot, r0, r1) in ((K['hip_f'], K['knee_f'], K['foot_f'], 16, 12), (K['hip_n'], K['knee_n'], K['foot_n'], 18, 13)):
        m = P.cap(hip, knee, r0, r0 * .86) | P.cap(knee, (foot[0], foot[1] - 10), r0 * .86, r1)
        cloth(P, m, H('3a6a4a'), round=.8, tex=.05)
        for k_ in range(0, 130, 10):
            P.ink([(hip[0] - 22, hip[1] + k_), (hip[0] + 24, hip[1] + k_ + 2)], 2.4, H('a8262a'), .55, .3, clip=m)
            P.ink([(hip[0] - 18 + k_ * .35, hip[1] - 6), (hip[0] - 18 + k_ * .35 + 2, hip[1] + 120)], 2.4, H('e8d890'), .35, .3, clip=m)
        P.fold([(hip[0] - 4, knee[1] - 10), (knee[0] + 4, knee[1] + 6)], 2.4, clip=m)
    for f in (K['foot_f'], K['foot_n']):
        sandal(P, f, H('5a3a20'), boot=True)
    torso = P.poly([(146, 128), (190, 118), (246, 124), (252, 156), (240, 206), (164, 214), (150, 170)])
    skin(P, torso, sk, round=.7, k=1.1)
    P.ink(spline([(176, 150), (192, 164), (200, 150)], False), 2.2, (150, 80, 60), .45, .4, clip=torso)
    P.ink(spline([(204, 152), (220, 164), (236, 150)], False), 2.2, (150, 80, 60), .4, .4, clip=torso)
    P.ink([(198, 160), (200, 204)], 2.0, (150, 80, 60), .35, .4, clip=torso)
    for i in range(4):
        P.ink([(206 + i * 9, 150 + i * 2), (210 + i * 9, 154 + i * 2)], 2.6, H('2e6aa0'), .65, .3, clip=torso)
    cloth(P, P.poly([(158, 204), (236, 196), (238, 214), (160, 222)], smooth=False), H('6a4224'), round=.6)
    metal(P, P.ell(198, 208, 6, 6), H('d6a640'), round=.9)
    head_gaul(P)
    arm(P, (150, 140), (136, 190), (150, 232), 15, 12, H('f0c6a6'), sk)
    P.ink([(142, 168), (152, 160)], 3, H('2e6aa0'), .55, .4)
    for yy in (206,):
        metal(P, P.cap((130, 206), (146, 202), 6, 6), H('d6a640'), round=.9)
    blade = P.poly([(146, 236), (154, 236), (154, 314), (150, 322), (146, 314)], smooth=False)
    metal(P, blade, H('c3cbd6'), round=.8, k=1.0)
    P.ink([(150, 240), (150, 312)], 1.4, (120, 130, 145), .6, .3, clip=blade)
    metal(P, P.cap((136, 236), (162, 236), 4), H('8a6a3a'), round=.9)
    hand(P, (150, 230), 11, sk)
    return P.finish()


# ================================================================== busts (512x512, head turned ~30 degrees)
BS = 512
BODY = [(24, 512), (54, 446), (150, 408), (206, 396), (262, 414), (334, 398), (410, 408), (468, 448), (494, 512)]


def bust_new(seed):
    return Painter(BS, 3, seed)


def bust_head(P, fn):
    P.view(3.5, 262 - 205 * 3.5, 236 - 76 * 3.5)
    fn(P)
    P.view(1, 0, 0)


def body(P, col, **k):
    m = P.poly(BODY)
    cloth(P, m, col, **k)
    return m


def bust_caesar():
    P = bust_new(31)
    cloth(P, P.poly([(8, 512), (24, 420), (110, 372), (300, 372), (440, 410), (504, 512)]), H('a8242c'), round=.3)
    bust_head(P, head_caesar)
    m = body(P, H('d9ad4e'), round=.35, k=1.2, spec=.6, spec_pow=12)
    P.ink(spline([(262, 414), (262, 470), (262, 512)], False), 5, (110, 72, 16), .8, .5, clip=m)
    for s_ in (-1, 1):
        P.ink(spline([(262 + s_ * 20, 450), (262 + s_ * 80, 438), (262 + s_ * 130, 462)], False), 5, (110, 72, 16), .7, .5, clip=m)
        P.ink(spline([(262 + s_ * 20, 486), (262 + s_ * 80, 476), (262 + s_ * 120, 496)], False), 5, (110, 72, 16), .6, .5, clip=m)
    cloth(P, P.poly([(180, 404), (262, 424), (344, 402), (352, 392), (262, 408), (176, 394)], smooth=False), H('f0e8d6'), round=.7)
    cloth(P, P.poly([(380, 410), (470, 452), (500, 512), (410, 512), (400, 450)]), H('b02a2a'), round=.35)
    metal(P, P.ell(386, 420, 15, 15), H('f0cf6a'), round=.9)
    return P.finish()


def bust_cleopatra():
    P = bust_new(32)
    cloth(P, P.poly([(8, 512), (36, 430), (150, 392), (262, 398), (380, 392), (480, 430), (506, 512)]), H('f2ead8'), round=.3, tex=.03)
    for x in range(60, 470, 26):
        P.fold([(x, 420 + abs(x - 262) * .1), (x + (x - 262) * .06, 480), (x + (x - 262) * .12, 512)], 5, clip=P.poly(BODY), depth=.24, hl=.14)
    bust_head(P, head_cleopatra)
    return P.finish()


def bust_hannibal():
    P = bust_new(33)
    cloth(P, P.poly([(8, 512), (24, 420), (110, 372), (330, 372), (440, 410), (504, 512)]), H('5a2a36'), round=.3)
    bust_head(P, head_hannibal)
    m = body(P, H('b88438'), round=.35, k=1.3, spec=.8, spec_pow=12)
    for s_ in (-1, 1):
        P.ink(spline([(262 + s_ * 26, 440), (262 + s_ * 80, 430), (262 + s_ * 120, 458)], False), 5, (90, 52, 14), .8, .5, clip=m)
    P.ink([(262, 414), (262, 512)], 5, (90, 52, 14), .7, .5, clip=m)
    for x in (70, 120, 410, 450):
        cloth(P, P.poly([(x, 450), (x + 36, 440), (x + 40, 500), (x, 512)]), H('6a4a28'), round=.5)
    return P.finish()


def bust_marcus():
    P = bust_new(34)
    body(P, H('f2eddc'), round=.3, tex=.03)
    for x in range(110, 420, 40):
        P.fold([(x, 420), (x + 6, 470), (x - 4, 512)], 5, clip=P.poly(BODY), depth=.26)
    for x in (210, 316):
        P.ink([(x, 400 + abs(x - 262) * .3), (x + 4, 512)], 14, PURPLE, .85, .8, clip=P.poly(BODY))
    bust_head(P, head_marcus)
    cl = P.poly([(330, 398), (420, 410), (480, 450), (500, 512), (330, 512), (356, 460)])
    cloth(P, cl, H('7a3a92'), round=.3)
    P.fold([(400, 440), (420, 480), (410, 512)], 6, clip=cl)
    return P.finish()


def bust_centurion():
    P = bust_new(35)
    cloth(P, P.poly([(8, 512), (24, 420), (110, 372), (330, 372), (440, 410), (504, 512)]), H('b8262a'), round=.3)
    bust_head(P, head_centurion)
    m = body(P, H('c4ccd6'), round=.35, k=1.2, spec=.7, spec_pow=12)
    for i, yy in enumerate(range(404, 512, 14)):
        for xx in range(40 + (i % 2) * 9, 500, 18):
            P.glaze(P.ell(xx, yy, 9, 7), (60, 70, 90), .38, .3, clip=m)
            P.ink([(xx - 6, yy + 5), (xx, yy + 8), (xx + 6, yy + 5)], 1.6, (245, 250, 255), .55, .3, clip=m)
    for xx in (180, 262, 344):
        metal(P, P.ell(xx, 466, 17, 17), H('e2b84a'), round=.9, edge=.6)
    cloth(P, P.poly([(380, 410), (470, 452), (500, 512), (410, 512), (400, 450)]), H('b8262a'), round=.35)
    return P.finish()


def bust_legionary():
    P = bust_new(36)
    m = body(P, H('b02a2a'), round=.3)
    bust_head(P, head_legionary)
    for i in range(4):
        sp = P.poly([(60 + i * 14, 452 + i * 18), (150 + i * 8, 412 + i * 20), (262, 428 + i * 22), (374 - i * 8, 412 + i * 20), (464 - i * 14, 452 + i * 18),
                     (470 - i * 14, 470 + i * 18), (262, 446 + i * 22), (56 + i * 14, 470 + i * 18)])
        metal(P, sp, H('a7b0bb'), round=.5, k=1.2)
    cloth(P, P.poly([(196, 398), (262, 430), (330, 396), (320, 416), (262, 448), (206, 418)]), H('efe5cc'), round=.6)
    return P.finish()


def bust_carthaginian():
    P = bust_new(37)
    body(P, H('ece2c4'), round=.3, tex=.03)
    m = P.poly(BODY)
    for yy in (430, 460, 490):
        P.fold([(40, yy + 16), (262, yy + 30), (490, yy + 14)], 5, clip=m, depth=.24)
    bust_head(P, head_carthaginian)
    for s_ in (-1, 1):
        cloth(P, P.poly([(262 + s_ * 150, 420), (262 + s_ * 230, 450), (262 + s_ * 238, 512), (262 + s_ * 190, 512), (262 + s_ * 170, 450)]), H('3a5a82'), round=.4)
    P.ink([(206, 404), (262, 428), (320, 402)], 9, H('b8842e'), .9, .6, clip=m)
    return P.finish()


def bust_gaul():
    P = bust_new(38)
    m = body(P, SK['gaul'], round=.7, k=1.1)
    P.glaze(P.ell(262, 480, 120, 36), (150, 80, 60), .25, 12, clip=m)
    bust_head(P, head_gaul)
    cloth(P, P.poly([(330, 396), (430, 404), (490, 450), (500, 512), (400, 512), (360, 450)]), H('7a4a2a'), round=.4, tex=.1)
    for i in range(6):
        P.ink([(60 + i * 8, 440 + i * 12), (84 + i * 8, 476 + i * 12)], 6, H('2e6aa0'), .6, .8, clip=m)
    return P.finish()


BUSTS = {'caesar': bust_caesar, 'cleopatra': bust_cleopatra, 'hannibal': bust_hannibal, 'marcus-aurelius': bust_marcus,
         'centurion': bust_centurion, 'legionary': bust_legionary, 'carthaginian': bust_carthaginian, 'gaul': bust_gaul}


FIGS = dict(caesar=fig_caesar, cleopatra=fig_cleopatra, hannibal=fig_hannibal, **{'marcus-aurelius': fig_marcus},
            centurion=fig_centurion, legionary=fig_legionary, carthaginian=fig_carthaginian, gaul=fig_gaul)


QUALITY = 82

if __name__ == '__main__':
    out = pathlib.Path(sys.argv[1]); out.mkdir(parents=True, exist_ok=True)
    only = sys.argv[2:] or list(FIGS)
    for cid in only:
        for kind, fn in (('portrait', BUSTS[cid]), ('figure', FIGS[cid])):
            img = fn()
            p = out / f'{kind}-{cid}.webp'
            img.save(p, 'WEBP', quality=QUALITY, method=6, alpha_quality=100)
            print(p.name, p.stat().st_size)
