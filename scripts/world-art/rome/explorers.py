"""Explorer sprite set for the Rome world's Expeditions view (INK-45).

Original code, part of AgentInk.  Everything is drawn programmatically in a
late-1990s isometric-strategy style: hard 1 px dark outline, three flat tones
per colour (light from the top left), no antialiasing, <= 24 colours/sprite.

    python explorers.py <out-dir>

Writes the explorer-*, trireme-*, camp, banner-*, signal-fire, supply-cart,
map-scroll sprites and the icon-* set as lossless WebP.
"""
import math, os, sys
import numpy as np
from PIL import Image, ImageDraw

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import hx, shade, mix, Canvas, OUTLINE, WOOD, DWOOD, GOLD, RED, BRONZE, STONE, DSTONE, \
    TRAV, MARBLE, PLASTER, EARTH, DEARTH, SAND, WATER, DGRASS, GRASS, TERRA, BASALT, CYP

SKIN = hx('d9a273'); HAIR = hx('4a3022'); STRAW = hx('d8b868'); CLOTH = hx('e3d3a8')
LEATHER = hx('7b5233'); CLOAK = hx('9a2a26'); TUNIC = hx('c99a62'); GREY = hx('9a9a96')
HORSE = hx('a0623a'); CANVAS = hx('e0d2ac'); FLAME1 = hx('e8641c'); FLAME2 = hx('f6b02c'); FLAME3 = hx('fff1a8')
SEA = hx('2f7ea6'); FOAM = hx('e8f2f0'); LAUREL = hx('4f8a3a'); PAPER = hx('e8d9a8'); INK = hx('3b2a1e')


class Spr:
    """A small sprite canvas with cel-shaded parts."""
    def __init__(self, w, h):
        self.w, self.h = w, h
        self.img = Image.new('RGBA', (w, h), (0, 0, 0, 0))

    def mask(self, fn):
        m = Image.new('L', (self.w, self.h), 0)
        fn(ImageDraw.Draw(m))
        return np.array(m) > 127

    def part(self, fn, base, light=1.2, dark=0.7, ol=0.42, flat=False, cut=(0.3, 0.7), tilt=0.35):
        """Draw a shape given as fn(ImageDraw) in white; three flat tones + an inner outline."""
        m = self.mask(fn)
        ys, xs = np.nonzero(m)
        if len(xs) == 0:
            return
        x0, x1, y0, y1 = xs.min(), xs.max(), ys.min(), ys.max()
        w = max(1, x1 - x0); h = max(1, y1 - y0)
        pad = np.pad(m, 1)
        inner = pad[1:-1, 1:-1] & pad[:-2, 1:-1] & pad[2:, 1:-1] & pad[1:-1, :-2] & pad[1:-1, 2:]
        tones = (shade(base, light), base, shade(base, dark, 1))
        edge = shade(base, ol, 1)
        px = self.img.load()
        for y, x in zip(ys, xs):
            if not inner[y, x]:
                c = edge
            elif flat:
                c = base
            else:
                t = (x - x0) / w * (1 - tilt) + (y - y0) / h * tilt
                c = tones[0] if t < cut[0] else (tones[1] if t < cut[1] else tones[2])
            px[x, y] = c + (255,)

    def poly(self, pts, base, **k):
        self.part(lambda d: d.polygon([(round(a), round(b)) for a, b in pts], fill=255), base, **k)

    def ell(self, cx, cy, rx, ry, base, **k):
        self.part(lambda d: d.ellipse([round(cx - rx), round(cy - ry), round(cx + rx), round(cy + ry)], fill=255), base, **k)

    def rect(self, x0, y0, x1, y1, base, **k):
        self.part(lambda d: d.rectangle([round(x0), round(y0), round(x1), round(y1)], fill=255), base, **k)

    def line(self, a, b, col, w=1):
        ImageDraw.Draw(self.img).line([(round(a[0]), round(a[1])), (round(b[0]), round(b[1]))], fill=col + (255,), width=w)

    def dot(self, x, y, col):
        if 0 <= x < self.w and 0 <= y < self.h:
            self.img.putpixel((int(round(x)), int(round(y))), col + (255,))

    def thick(self, a, b, w, base, **k):
        """A limb / pole of width w between two points."""
        dx, dy = b[0] - a[0], b[1] - a[1]
        n = math.hypot(dx, dy) or 1
        nx, ny = -dy / n * w / 2, dx / n * w / 2
        self.poly([(a[0] + nx, a[1] + ny), (b[0] + nx, b[1] + ny), (b[0] - nx, b[1] - ny), (a[0] - nx, a[1] - ny)], base, **k)

    def shadow(self, cx, cy, rx, ry, a=70):
        sh = Image.new('RGBA', (self.w, self.h), (0, 0, 0, 0))
        ImageDraw.Draw(sh).ellipse([cx - rx, cy - ry, cx + rx, cy + ry], fill=(25, 18, 30, a))
        self.img = Image.alpha_composite(sh, self.img)

    def under(self, fn):
        """Draw with fn(Spr) on a fresh layer, then place it BEHIND what is already drawn."""
        top = self.img
        self.img = Image.new('RGBA', (self.w, self.h), (0, 0, 0, 0))
        fn(self)
        self.img = Image.alpha_composite(self.img, top)

    def finish(self, outline=OUTLINE):
        a = np.array(self.img)
        al = a[..., 3] > 127
        sh = (a[..., 3] > 0) & ~al  # semi-transparent ground shadow
        pad = np.pad(al, 1)
        nb = pad[:-2, 1:-1] | pad[2:, 1:-1] | pad[1:-1, :-2] | pad[1:-1, 2:]
        edge = nb & ~al
        a[edge] = outline + (255,)
        a[sh & ~edge] = a[sh & ~edge]  # keep shadow
        self.img = Image.fromarray(a)
        return self.img

    def quantise(self, n=24):
        a = np.array(self.img)
        solid = a[..., 3] > 127
        if solid.sum() == 0:
            return
        rgb = Image.fromarray(a[..., :3]).quantize(colors=n, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.NONE).convert('RGB')
        out = np.array(rgb)
        a[solid, :3] = out[solid]
        self.img = Image.fromarray(a)


def mirror(img):
    return img.transpose(Image.FLIP_LEFT_RIGHT)


# ===========================================================================
# explorer on foot
# ===========================================================================
def torso(s, cx, hy, front, bob=0, sit=False):
    """Draw tunic, cloak, pack, head, hat; returns anchor points. hy = hip y."""
    sh_y = hy - 22 + bob
    hatc = STRAW
    if front:
        # cloak behind the shoulders (left side), pack behind that
        s.ell(cx - 9, hy - 12 + bob, 6, 7.5, LEATHER)
        s.rect(cx - 12, hy - 22 + bob, cx - 7, hy - 19 + bob, CLOTH, flat=False)   # bedroll
        s.poly([(cx - 8, sh_y), (cx + 8, sh_y), (cx + 9, sh_y + 6), (cx - 10, hy - 3 + bob), (cx - 13, hy - 4 + bob)], CLOAK)
    # tunic
    s.poly([(cx - 8, sh_y), (cx + 8, sh_y), (cx + 10, hy + 4 + bob), (cx - 10, hy + 4 + bob)], TUNIC)
    s.rect(cx - 9, hy - 5 + bob, cx + 9, hy - 3 + bob, DWOOD, flat=True)               # belt
    s.dot(cx + 1, hy - 4 + bob, GOLD)
    if not front:
        # back view: cloak over the shoulders, big pack on top
        s.poly([(cx - 9, sh_y - 1), (cx + 9, sh_y - 1), (cx + 12, hy - 2 + bob), (cx - 12, hy - 2 + bob)], CLOAK)
        s.rect(cx - 8, hy - 20 + bob, cx + 8, hy - 18 + bob, CLOTH)                      # bedroll on top
        s.ell(cx, hy - 11 + bob, 8, 8.5, LEATHER)
        s.line((cx - 6, sh_y + 2), (cx - 5, hy - 4 + bob), DWOOD)
        s.line((cx + 6, sh_y + 2), (cx + 5, hy - 4 + bob), DWOOD)
        s.ell(cx + 10, hy - 6 + bob, 2.5, 3.5, hx('5a8aa8'))                              # flask
    else:
        s.dot(cx + 7, sh_y + 2, GOLD); s.dot(cx + 6, sh_y + 2, GOLD)                    # fibula
        s.line((cx - 7, sh_y + 1), (cx + 6, hy - 4 + bob), DWOOD)                         # strap
    # head
    hxx = cx + (2 if front else 0); hyy = sh_y - 6
    s.rect(cx - 2, sh_y - 3, cx + 2, sh_y, SKIN, flat=True)
    s.ell(hxx, hyy, 6, 6.2, SKIN if front else HAIR)
    if front:
        s.poly([(hxx - 6, hyy - 3), (hxx + 6, hyy - 3), (hxx + 6, hyy - 5), (hxx - 6, hyy - 5)], HAIR, flat=True, ol=.7)
        s.rect(hxx + 1, hyy, hxx + 1, hyy + 1, INK, flat=True, ol=1); s.rect(hxx + 5, hyy, hxx + 5, hyy + 1, INK, flat=True, ol=1)
        s.dot(hxx + 3, hyy + 4, shade(SKIN, .7, 1))
    # petasos: wide brim + low crown
    s.ell(hxx, hyy - 6, 12, 3.4, shade(hatc, .92))
    s.ell(hxx, hyy - 9, 6.5, 4.4, hatc)
    s.line((hxx - 6, hyy - 7), (hxx + 6, hyy - 7), DWOOD)
    return sh_y


def explorer_frame(facing='se', phase=None):
    """facing se/ne, phase None (idle) or 0..3 for walking."""
    s = Spr(96, 96)
    front = facing == 'se'
    cx, base = 46, 80
    hy = base - 18
    s.shadow(cx + 1, base + 1, 15, 4.5)
    swing = 0 if phase is None else [6, 0, -6, 0][phase]
    bob = 0 if phase is None else [0, -1, 0, -1][phase]
    lift_l = 0 if phase is None else [0, 3, 0, 0][phase]
    lift_r = 0 if phase is None else [0, 0, 0, 3][phase]
    # staff behind arm: planted at right
    sx = cx + 14
    s.thick((sx, base - 1), (sx + 1, hy - 40), 3, WOOD, tilt=0)
    s.ell(sx + 1, hy - 41, 2.6, 2.6, BRONZE)
    # legs (far leg first)
    def leg(x, dx, dy, lift):
        foot = (x + dx, base - lift - dy)
        s.thick((x, hy), foot, 6, SKIN)
        s.rect(foot[0] - 4, foot[1] - 2, foot[0] + 3, foot[1] + 1, LEATHER, flat=False)
        s.line((foot[0] - 3, foot[1] - 4), (foot[0] + 2, foot[1] - 4), DWOOD)
        s.line((foot[0] - 3, foot[1] - 7), (foot[0] + 2, foot[1] - 7), DWOOD)
    leg(cx + 4, -swing * 0.7 + 1, -swing * 0.3, lift_r)
    leg(cx - 4, swing * 0.7 - 1, swing * 0.3, lift_l)
    sh_y = torso(s, cx, hy, front, bob)
    # arms: far arm swings, near (right) holds the staff
    ax = cx - 8
    s.thick((ax, sh_y + 2), (ax - 2 - swing * 0.3, hy - 8 + bob), 5, TUNIC)
    s.ell(ax - 2 - swing * 0.3, hy - 7 + bob, 2.8, 2.8, SKIN)
    s.thick((cx + 8, sh_y + 2), (sx, hy - 14 + bob), 5, TUNIC)
    s.ell(sx, hy - 14 + bob, 3, 3, SKIN)
    s.finish(); s.quantise(24)
    return s.img


# ===========================================================================
# mounted scout
# ===========================================================================
def horse_frame():
    s = Spr(96, 96)
    cx, by = 44, 82
    s.shadow(cx + 2, by + 1, 26, 6)
    hs = HORSE; dk = shade(HORSE, .78, 1); mane = hx('3a2a22'); hoof = hx('2a1f1c')
    # tail
    s.poly([(cx - 20, 54), (cx - 28, 60), (cx - 31, 74), (cx - 27, 72), (cx - 24, 64)], mane, flat=True)
    # far legs (darker)
    for x, d in ((cx - 10, -1), (cx + 12, 3)):
        s.thick((x, 62), (x + d, by - 4), 4, dk, flat=True)
        s.rect(x + d - 2, by - 4, x + d + 2, by, hoof, flat=True)
    # barrel
    s.ell(cx, 58, 21, 11, hs, ol=.5)
    # neck and head, one shape
    s.poly([(cx + 12, 50), (cx + 17, 38), (cx + 22, 31), (cx + 28, 31), (cx + 38, 49), (cx + 37, 55), (cx + 31, 56),
            (cx + 26, 47), (cx + 24, 52), (cx + 20, 60)], hs, ol=.5)
    s.poly([(cx + 31, 49), (cx + 38, 49), (cx + 37, 55), (cx + 32, 56)], shade(hs, 1.28), flat=True, ol=.6)   # muzzle
    s.poly([(cx + 22, 31), (cx + 24, 26), (cx + 27, 31)], dk, flat=True)                                    # ear
    s.dot(cx + 28, 38, INK); s.dot(cx + 29, 38, INK)
    s.dot(cx + 35, 52, INK)
    # mane along the back of the neck
    s.poly([(cx + 12, 50), (cx + 16, 36), (cx + 22, 29), (cx + 23, 34), (cx + 19, 40), (cx + 16, 50)], mane, flat=True, ol=.8)
    # saddle cloth + saddle
    s.poly([(cx - 11, 49), (cx + 7, 49), (cx + 9, 62), (cx - 11, 63)], CLOAK)
    s.line((cx - 10, 61), (cx + 8, 60), GOLD)
    # near legs
    for x, d in ((cx - 8, 1), (cx + 11, -2)):
        s.thick((x, 64), (x + d, by - 4), 5, hs)
        s.rect(x + d - 3, by - 4, x + d + 2, by + 1, hoof, flat=True)
    # reins
    s.line((cx + 33, 50), (cx + 8, 44), DWOOD)
    # pack behind the rider
    s.ell(cx - 14, 43, 5, 6, LEATHER)
    # rider
    torso(s, cx - 2, 56, True)
    s.thick((cx - 1, 50), (cx + 3, 64), 6, SKIN)
    s.rect(cx + 1, 62, cx + 8, 66, LEATHER)
    s.thick((cx + 5, 36), (cx + 14, 44), 5, TUNIC)
    s.ell(cx + 15, 44, 2.8, 2.8, SKIN)
    s.finish(); s.quantise(24)
    return s.img


# ===========================================================================
# trireme
# ===========================================================================
def ship_frame(W=128, H=96, cx=64, cy=62, k=1.0, detail=True):
    s = Spr(W, H)
    A, B = 0.894 * k, 0.447 * k

    def S(u, v, z=0):
        return (cx + (u + v) * A, cy + (u - v) * B - z * k)

    def wid(u):
        t = u / 38.0
        return 8 * math.sqrt(max(0.0, 1 - t * t)) + .6

    def hz(u):
        h = 12 + (8 * ((-u - 22) / 14.0) ** 2 if u < -22 else 0) + (2 if u > 28 else 0)
        return h

    us = [-36 + 2 * i for i in range(37)]
    # water: foam + ripple
    s.shadow(cx, cy + 5 * k, 38 * k, 11 * k, 90)
    s.under(lambda t: [t.ell(*S(u, -wid(u) * .8, 0)[:1], S(u, -wid(u) * .8, 0)[1] + 1, 2.2 * k + 1, 1.3 * k + .5, FOAM, flat=True, ol=.9)
                       for u in us[::3]])
    if detail:
        for u in range(-18, 30, 6):  # far oars
            a = S(u, wid(u), hz(u) - 3); b = S(u, wid(u) + 10, -1)
            s.line(a, b, DWOOD)
    # far hull inside and gunwale
    far = [S(u, wid(u), hz(u)) for u in us]
    farb = [S(u, wid(u) * .8, hz(u) - 5) for u in us[::-1]]
    s.poly(far + farb, shade(WOOD, .75, 1), flat=True)
    # deck
    near_top = [S(u, -wid(u), hz(u)) for u in us]
    deck = near_top + [S(u, wid(u), hz(u)) for u in us[::-1]]
    s.poly(deck, shade(SAND, .95), flat=False, tilt=.5)
    if detail:
        for u in range(-24, 34, 4):
            s.line(S(u, -wid(u) + 1, hz(u)), S(u, wid(u) - 1, hz(u)), shade(WOOD, 1.0))
    # near hull side
    wl = [S(u, -wid(u) * .75, 0) for u in us[::-1]]
    s.poly(near_top + wl, WOOD)
    # red wale stripe
    band = [S(u, -wid(u) - .2, hz(u) - 3) for u in us] + [S(u, -wid(u) - .2, hz(u) - 5.5) for u in us[::-1]]
    s.poly(band, RED, flat=True, ol=.8)
    for u in range(-18, 30, 6):  # oar ports
        p = S(u, -wid(u), hz(u) - 7)
        s.dot(p[0], p[1], INK)
    # bow ram and eye, stern aplustre
    bow = S(38, 0, 3); rm = S(46, 0, 1)
    s.poly([S(35, -3, 6), S(35, 3, 6), rm, S(35, -1, 0)], BRONZE)
    s.poly([S(-36, -3, hz(-36)), S(-36, 3, hz(-36)), S(-40, 0, hz(-36) + 7 * k)], GOLD)
    eye = S(31, -wid(31), hz(31) - 4)
    s.dot(eye[0], eye[1], FOAM)
    # mast and sail
    m0 = S(3, 0, hz(3)); mt = S(3, 0, hz(3) + 42)
    s.thick(m0, mt, 2.4 * k + .6, DWOOD, flat=True)
    top = hz(3) + 34; bot = hz(3) + 11
    sail = [S(3, -14, top), S(3, 14, top), S(3, 14, bot), S(3, 0, bot - 2), S(3, -14, bot)]
    s.poly(sail, RED, cut=(.3, .72), tilt=.25)
    if detail:
        for v in (-7, 0, 7):
            s.line(S(3, v, top), S(3, v, bot - 1), shade(RED, .78, 1))
    s.line(S(3, -16, top + 1), S(3, 16, top + 1), WOOD, 2 if detail else 1)
    s.line(S(3, -16, bot - 1), S(3, 16, bot - 1), WOOD)
    if detail:
        # stays, pennant
        s.line(mt, S(36, 0, hz(36) + 2), shade(DWOOD, 1.2))
        s.line(mt, S(-34, 0, hz(-34) + 6), shade(DWOOD, 1.2))
        pen = [mt, (mt[0] - 8 * k, mt[1] - 1), (mt[0] - 6 * k, mt[1] + 2)]
        s.poly(pen, GOLD, flat=True)
        for u in range(-18, 30, 7):  # near oars
            a = S(u, -wid(u) - .3, hz(u) - 7); b = S(u, -wid(u) - 10, -2)
            s.line(a, b, DWOOD)
            s.line((a[0], a[1] + 1), b, WOOD)
            s.rect(b[0] - 2, b[1] - 1, b[0] + 1, b[1] + 1, shade(WOOD, 1.25), flat=True, ol=.5)
    s.finish(); s.quantise(24)
    return s.img


# ===========================================================================
# props
# ===========================================================================
def flame(s, x, y, k=1.0):
    s.poly([(x - 5 * k, y), (x - 4 * k, y - 6 * k), (x - 1 * k, y - 10 * k), (x - 1 * k, y - 15 * k), (x + 2 * k, y - 9 * k),
            (x + 5 * k, y - 6 * k), (x + 5 * k, y)], FLAME1, flat=True, ol=.5)
    s.poly([(x - 3 * k, y), (x - 2 * k, y - 5 * k), (x + 0 * k, y - 9 * k), (x + 2 * k, y - 5 * k), (x + 3 * k, y)], FLAME2, flat=True, ol=.8)
    s.poly([(x - 1.5 * k, y), (x, y - 5 * k), (x + 1.5 * k, y)], FLAME3, flat=True, ol=1)


def smoke(s, x, y, n=4):
    for i in range(n):
        c = (200 - i * 14,) * 3
        s.ell(x + i * 2 + (i % 2), y - i * 6, 3 + i * .8, 3 + i * .8, c, flat=True, ol=.8)


def tent(s, cx, by, w, h, col):
    """A-frame tent seen 3/4: left plane lit, right plane shaded, door on the lit plane."""
    top = (cx, by - h)
    s.poly([(cx - w, by), (cx, by + w * .35), top], shade(col, 1.0), flat=True, ol=.5)
    s.poly([(cx, by + w * .35), (cx + w, by), top], shade(col, .72, 1), flat=True, ol=.5)
    s.poly([(cx - w * .32, by + w * .1 + 1), (cx, by + w * .22), (cx, by - h * .5), ], hx('3a2a22'), flat=True, ol=.7)
    s.line(top, (cx, by + w * .35), shade(col, .55, 1))
    s.poly([(cx - 2, by - h - 1), (cx + 2, by - h - 1), (cx, by - h - 5)], CLOAK, flat=True)
    s.line((cx, by - h), (cx, by - h - 8), DWOOD)


def camp_sprite():
    s = Spr(96, 96)
    s.shadow(48, 74, 40, 11, 70)
    s.ell(48, 74, 36, 10, hx('8a7a4a'), flat=True, ol=.7)       # trampled ground
    tent(s, 24, 66, 17, 24, CANVAS)
    tent(s, 71, 62, 15, 20, shade(CANVAS, .92))
    # logs seat + stones
    s.thick((32, 80), (44, 84), 4, WOOD)
    s.thick((56, 82), (68, 78), 4, WOOD)
    for i in range(8):
        a = i / 8 * 6.28
        s.ell(48 + math.cos(a) * 8, 72 + math.sin(a) * 3.2, 2.6, 2.1, STONE if i % 2 else DSTONE)
    s.thick((42, 72), (54, 70), 3, DWOOD, flat=True)
    flame(s, 48, 71, 1.0)
    smoke(s, 50, 52, 3)
    s.rect(40, 56, 42, 69, DWOOD, flat=True, ol=.8)   # spit
    s.finish(); s.quantise(24)
    return s.img


EAGLE = ["#.....#.#.....#",
         "##...##.##...##",
         "###..#####..###",
         "#####.###.#####",
         ".#############.",
         "..###########..",
         "....#######....",
         ".....#####.....",
         "......###......"]


def banner(state, W=96, H=96, pole_h=70, cx=34, base=88, k=1.0):
    s = Spr(W, H)
    s.shadow(cx + 2, base + 1, 15 * k, 4 * k, 70)
    top = base - pole_h
    # stone footing
    s.poly([(cx - 8 * k, base), (cx - 5 * k, base - 6 * k), (cx + 5 * k, base - 6 * k), (cx + 8 * k, base)], STONE)
    pw = max(2, round(3 * k))
    s.thick((cx, base - 3), (cx, top), pw, WOOD, tilt=0)
    fw, fh = 34 * k, 26 * k
    fx0, fy0 = cx + 2, top + 5 * k
    wave = lambda x: math.sin(x * .35) * 1.5 * k
    if state == 'open':
        col = GREY
        pts = [(fx0, fy0)]
        for i in range(1, 8):
            x = fx0 + fw * i / 7; pts.append((x, fy0 + wave(i) + (1 if i % 2 else 0)))
        # tattered lower edge
        low = []
        for i in range(7, -1, -1):
            x = fx0 + fw * i / 7 * (0.9 if i > 5 else 1)
            low.append((x, fy0 + fh - (7 * k if i in (7, 4, 1) else 0) - (3 * k if i % 2 else 0) + wave(i)))
        s.poly(pts + low, col, light=1.12, dark=.74)
        s.line((fx0 + 6 * k, fy0 + 7 * k), (fx0 + 10 * k, fy0 + 10 * k), shade(col, .6))
        for hole in ((fx0 + fw * .45, fy0 + fh * .4), (fx0 + fw * .7, fy0 + fh * .25)):
            s.dot(hole[0], hole[1], (0, 0, 0)); s.img.putpixel((int(hole[0]), int(hole[1])), (0, 0, 0, 0))
        s.dot(cx - 1, top + 1, shade(GREY, .8))
    else:
        pts = [(fx0, fy0)] + [(fx0 + fw * i / 7, fy0 + wave(i)) for i in range(1, 8)]
        low = [(fx0 + fw, fy0 + fh * .5), (fx0 + fw - 7 * k, fy0 + fh * .5 + wave(6)), (fx0 + fw, fy0 + fh)]
        low = [(fx0 + fw * i / 7, fy0 + fh + wave(i + 2)) for i in range(7, -1, -1)]
        s.poly(pts + low, CLOAK, light=1.18, dark=.7)
        s.line((fx0 + 2, fy0 + 3 * k), (fx0 + fw - 2, fy0 + 3 * k + wave(5)), GOLD)
        s.line((fx0 + 2, fy0 + fh - 3 * k), (fx0 + fw - 2, fy0 + fh - 3 * k + wave(9)), GOLD)
        s.ell(fx0 + fw * .5, fy0 + fh * .5, 5.5 * k, 5.5 * k, GOLD)
        s.ell(fx0 + fw * .5, fy0 + fh * .5, 2.5 * k, 2.5 * k, CLOAK, flat=True)
        s.dot(cx, top - 1, GOLD)
    if state == 'underway':
        s.ell(cx, top - 1, 2.6, 2.6, GOLD)
    if state == 'conquered':
        ex, ey = cx - 7, top - 11 * k
        for r, row in enumerate(EAGLE):
            for c, ch in enumerate(row):
                if ch == '#':
                    col = shade(GOLD, 1.1) if (c + r) % 5 == 0 else (GOLD if c < 8 else shade(GOLD, .8, 1))
                    s.dot(ex + c, ey + r, col)
        # laurel wreath around the pole below the flag
        wy = top + 36 * k + 2
        for i in range(11):
            a = math.pi * (0.35 + 1.3 * i / 10)
            for sx in (-1, 1):
                x = cx + sx * math.sin(a) * 7 * k * 1.1 - 0; y = wy + math.cos(a) * 7 * k * -1
                s.ell(x, y, 2.2, 1.4, LAUREL if i % 2 else shade(LAUREL, 1.2), flat=True, ol=.6)
        s.ell(cx, wy + 8 * k, 2, 2, CLOAK, flat=True)
        s.poly([(cx - 2, wy + 9 * k), (cx - 4, wy + 14 * k), (cx - 1, wy + 12 * k)], CLOAK, flat=True)
        s.poly([(cx + 2, wy + 9 * k), (cx + 4, wy + 14 * k), (cx + 1, wy + 12 * k)], CLOAK, flat=True)
    s.finish(); s.quantise(24)
    return s.img


def beacon_sprite():
    c = Canvas(96, 96, 48, 76, scale=1, seed=4)
    c.ground_shadow(30, 11, 70)
    # square tapering stone tower: stacked boxes
    tex = c.courses(ch=4, cw=6)
    c.box(-13, -13, 0, 13, 13, 22, STONE, tex)
    c.box(-11, -11, 22, 11, 11, 40, shade(STONE, 1.03), tex)
    c.box(-13, -13, 40, 13, 13, 44, TRAV, edge=.6)      # platform lip
    # door
    c.hole(('y', 13), -3, 3, 0, 8, depth_col=(40, 28, 26))
    # brazier
    c.box(-4, -4, 44, 4, 4, 47, DSTONE, edge=.6)
    img = c.img
    s = Spr(96, 96); s.img = img
    flame(s, 48, 29, 1.3)
    smoke(s, 51, 9, 3)
    s.img = outline_img(s.img)
    s.quantise(24)
    return s.img


def outline_img(img, col=OUTLINE):
    s = Spr(*img.size); s.img = img
    return s.finish(col)


def cart_sprite():
    c = Canvas(96, 96, 48, 66, scale=1, seed=7)
    c.ground_shadow(34, 10, 70)
    # draw-pole toward bottom-right
    c.line3((10, 0, 5), (34, 0, 3), DWOOD, 3)
    # far wheel hint behind bed
    # bed
    c.box(-18, -9, 6, 14, 9, 11, WOOD, c.courses(ch=3, cw=40, col=shade(WOOD, .7)))
    # side boards
    c.box(-18, -9, 11, 14, -7, 17, shade(WOOD, 1.0))
    c.box(-18, 7, 11, 14, 9, 17, shade(WOOD, 1.05), c.courses(ch=3, cw=40, col=shade(WOOD, .7)))
    c.box(12, -9, 11, 14, 9, 17, shade(WOOD, .9))
    # load: crate, sacks, amphora
    c.box(-14, -5, 11, -4, 4, 20, hx('b08a52'), c.courses(ch=3, cw=5, col=shade(hx('b08a52'), .7)))
    s = Spr(96, 96); s.img = c.img
    for (x, y, r) in ((50, 40, 6), (40, 43, 5.5)):
        s.ell(x, y, r, r * 1.15, hx('d6c89a'))
        s.line((x - 2, y - r), (x + 2, y - r + 1), shade(hx('d6c89a'), .6))
    # amphora
    s.poly([(58, 30), (64, 30), (66, 36), (65, 46), (61, 51), (57, 46), (56, 36)], TERRA)
    s.rect(59, 26, 63, 30, shade(TERRA, .9), flat=True)
    s.line((56, 33), (54, 38), shade(TERRA, .6)); s.line((66, 33), (68, 38), shade(TERRA, .6))
    # wheel on the lit (near) side: plane y = 9
    P = lambda x, z: c.P(x, 9, z)
    ctr = (-2, 7)
    wheel = [P(ctr[0] + math.cos(a / 10 * 6.283) * 11, ctr[1] + math.sin(a / 10 * 6.283) * 11) for a in range(24)] if False else None
    pts = [P(ctr[0] + math.cos(a * 6.2832 / 24) * 11, ctr[1] + math.sin(a * 6.2832 / 24) * 11) for a in range(24)]
    s.poly(pts, DWOOD, flat=False)
    pin = [P(ctr[0] + math.cos(a * 6.2832 / 24) * 8, ctr[1] + math.sin(a * 6.2832 / 24) * 8) for a in range(24)]
    s.poly(pin, hx('b08a52'), flat=True, ol=.5)
    hub = P(*ctr)
    for a in range(0, 8):
        t = a * 3.1416 / 4
        s.line(hub, P(ctr[0] + math.cos(t) * 8, ctr[1] + math.sin(t) * 8), DWOOD)
    s.ell(hub[0], hub[1], 2.5, 2.5, BRONZE, flat=True)
    # yoke
    e = c.P(34, 0, 3)
    s.ell(e[0], e[1], 3, 2, BRONZE, flat=True)
    s.img = outline_img(s.img); s.quantise(24)
    return s.img


def scroll_sprite():
    s = Spr(96, 96)
    s.shadow(48, 70, 36, 10, 70)
    # sheet: flat parallelogram on the ground (iso)
    sh = [(14, 52), (62, 36), (84, 50), (36, 68)]
    s.poly(sh, PAPER, tilt=.5)
    # little painted map: sea / land / route
    def blob(pts, col):
        s.poly(pts, col, flat=True, ol=.75)
    blob([(30, 54), (46, 49), (54, 53), (44, 60), (33, 60)], hx('7ca043'))
    blob([(50, 46), (62, 43), (70, 48), (58, 50)], hx('93b24f'))
    blob([(24, 57), (30, 55), (32, 60), (26, 62)], hx('7ca043'))
    s.line((34, 57), (44, 55), CLOAK); s.line((44, 55), (54, 49), CLOAK); s.line((54, 49), (63, 46), CLOAK)
    for x, y in ((34, 57), (54, 49), (63, 46)):
        s.dot(x, y, INK); s.dot(x + 1, y, INK)
    # compass rose dot
    s.ell(72, 51, 2, 1.2, GOLD, flat=True)
    # curled front roll (near edge)
    s.poly([(10, 54), (40, 72), (42, 77), (12, 59)], shade(PAPER, 1.0), tilt=.6)
    s.ell(11, 57, 3, 3.6, shade(PAPER, .9), flat=True)
    s.ell(41, 75, 3, 3.6, shade(PAPER, .75, 1), flat=True)
    # back roll
    s.poly([(60, 30), (88, 46), (88, 51), (60, 35)], shade(PAPER, 1.0), tilt=.6)
    s.ell(61, 33, 3, 3.5, shade(PAPER, .9), flat=True)
    s.ell(87, 49, 3, 3.5, shade(PAPER, .72, 1), flat=True)
    # wooden knobs
    s.ell(8, 55, 2.2, 2.6, WOOD, flat=True)
    s.ell(44, 77, 2.2, 2.6, WOOD, flat=True)
    # ribbon
    s.thick((22, 63), (23, 67), 3, CLOAK, flat=True)
    s.finish(); s.quantise(24)
    return s.img


# ===========================================================================
# icons (40x40, drawn directly, simplified)
# ===========================================================================
def icon_explorer():
    s = Spr(40, 40)
    s.thick((31, 36), (32, 7), 2, WOOD, tilt=0)
    s.ell(32, 6, 2, 2, BRONZE, flat=True)
    s.poly([(7, 38), (9, 24), (30, 24), (32, 38)], CLOAK)
    s.poly([(12, 38), (13, 26), (27, 26), (28, 38)], TUNIC)
    s.dot(25, 28, GOLD)
    s.ell(20, 19, 6.5, 7, SKIN)
    s.poly([(14, 17), (26, 17), (26, 14), (14, 14)], HAIR, flat=True, ol=.7)
    s.ell(20, 14, 14, 3.5, shade(STRAW, .92))
    s.ell(20, 11, 7, 5, STRAW)
    s.line((13, 13), (27, 13), DWOOD)
    s.dot(18, 20, INK); s.dot(18, 21, INK); s.dot(23, 20, INK); s.dot(23, 21, INK)
    s.finish(); s.quantise(16)
    return s.img


def icon_trireme():
    return ship_frame(40, 40, 20, 24, k=.36, detail=False)


def icon_camp():
    s = Spr(40, 40)
    tent(s, 14, 30, 11, 17, CANVAS)
    for i in range(6):
        a = i / 6 * 6.28
        s.ell(29 + math.cos(a) * 5, 32 + math.sin(a) * 2, 1.8, 1.4, STONE if i % 2 else DSTONE, flat=True, ol=.6)
    flame(s, 29, 31, .75)
    s.finish(); s.quantise(16)
    return s.img


def icon_banner(state):
    return banner(state, 40, 40, pole_h=32, cx=11, base=37, k=.5)


# ===========================================================================
def contact_sheet(out, files):
    ims = [Image.open(f).convert('RGBA') for f in files]
    for scale, name in ((1, 'sheet1x.png'), (2, 'sheet2x.png'), (64, 'sheet64.png')):
        cols = 8 if scale < 64 else 10
        tiles = []
        for im in ims:
            if scale == 64:
                im = im.resize((max(1, round(im.width * 64 / 96)), max(1, round(im.height * 64 / 96))), Image.NEAREST)
            elif scale == 2:
                im = im.resize((im.width * 2, im.height * 2), Image.NEAREST)
            tiles.append(im)
        cw = max(t.width for t in tiles) + 4; ch = max(t.height for t in tiles) + 4
        rows = (len(tiles) + cols - 1) // cols
        sheet = Image.new('RGB', (cw * cols, ch * rows), (96, 140, 70))
        for i, t in enumerate(tiles):
            sheet.paste(t, ((i % cols) * cw + 2, (i // cols) * ch + 2), t)
        sheet.save(os.path.join(out, name))


def main(out):
    os.makedirs(out, exist_ok=True)
    written = []

    def save(name, img):
        p = os.path.join(out, name + '.webp')
        img.save(p, 'WEBP', lossless=True, quality=100, method=6, exact=True)
        written.append(p)

    se = explorer_frame('se'); ne = explorer_frame('ne')
    save('explorer-se', se); save('explorer-sw', mirror(se))
    save('explorer-ne', ne); save('explorer-nw', mirror(ne))
    for n in range(4):
        f = explorer_frame('se', n)
        save(f'explorer-walk-se-{n + 1}', f); save(f'explorer-walk-sw-{n + 1}', mirror(f))
    h = horse_frame(); save('explorer-horse-se', h); save('explorer-horse-sw', mirror(h))
    t = ship_frame(); save('trireme-se', t); save('trireme-sw', mirror(t))
    save('camp', camp_sprite())
    for st in ('open', 'underway', 'conquered'):
        save(f'banner-{st}', banner(st))
    save('signal-fire', beacon_sprite()); save('supply-cart', cart_sprite()); save('map-scroll', scroll_sprite())
    save('icon-explorer', icon_explorer()); save('icon-trireme', icon_trireme()); save('icon-camp', icon_camp())
    for st in ('open', 'underway', 'conquered'):
        save(f'icon-banner-{st}', icon_banner(st))
    return written


if __name__ == '__main__':
    out = sys.argv[1] if len(sys.argv) > 1 else 'explorers'
    files = main(out)
    if os.environ.get('SHEET'):
        contact_sheet(os.environ['SHEET'], files)
    print(len(files), 'files', sum(os.path.getsize(f) for f in files), 'bytes')
