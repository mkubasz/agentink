"""Eight Ancient-Rome characters: 256x256 busts and 210x210 standing figures.
Run: python characters.py <out-dir>   (needs Pillow + numpy; original work, no external art).

Everything is painted with shaded polygons at low resolution (busts 128x128, figures 105x105),
light from the top-left like the building sprites, then upscaled 2x with nearest-neighbour.
"""
import sys, math, pathlib
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import numpy as np
from PIL import Image, ImageDraw
from lib import Canvas, shade, mix, hx, save_webp, OUTLINE, GOLD

BAND = (1.16, 1.0, .85, .68)


# ---------------------------------------------------------------- primitives
def _poly_mask(c, pts):
    m = Image.new('L', c.img.size, 0)
    ImageDraw.Draw(m).polygon([(round(x), round(y)) for x, y in pts], fill=255)
    return np.array(m) > 0


def spoly(c, pts, col, mode='lin', edge=.55, f=BAND, light=(.8, .35), dither=True):
    """Polygon with banded top-left lighting (4 tones, ordered dither between bands) and a dark edge."""
    a = _poly_mask(c, pts)
    ys, xs = np.nonzero(a)
    if len(xs) == 0:
        return
    x0, x1, y0, y1 = xs.min(), xs.max(), ys.min(), ys.max()
    if mode == 'lin':
        t = ((xs - x0) / max(1, x1 - x0)) * light[0] + ((ys - y0) / max(1, y1 - y0)) * light[1]
        t = t / (light[0] + light[1])
    else:
        lx, ly = x0 + .30 * (x1 - x0), y0 + .26 * (y1 - y0)
        d = np.hypot((xs - lx) / max(1, x1 - x0), (ys - ly) / max(1, y1 - y0))
        t = d / .95
    if dither:
        t = t + (((xs + ys) % 2) - .5) * .035
    band = np.clip((t * len(f)).astype(int), 0, len(f) - 1)
    cols = np.array([shade(col, k, .6) for k in f], dtype=np.uint8)
    arr = np.array(c.img)
    arr[ys, xs, :3] = cols[band]
    arr[ys, xs, 3] = 255
    c.img = Image.fromarray(arr)
    c.d = ImageDraw.Draw(c.img)
    if edge:
        p = [(round(x), round(y)) for x, y in pts]
        c.d.line(p + [p[0]], fill=shade(col, edge, 1) + (255,))


def sell(c, cx, cy, rx, ry, col, edge=.55, f=BAND, mode='rad', n=28):
    pts = [(cx + rx * math.cos(2 * math.pi * i / n), cy + ry * math.sin(2 * math.pi * i / n)) for i in range(n)]
    spoly(c, pts, col, mode, edge, f)


def limb(c, x0, y0, x1, y1, w0, w1, col, edge=.55, f=BAND):
    dx, dy = x1 - x0, y1 - y0
    L = math.hypot(dx, dy) or 1
    nx, ny = -dy / L, dx / L
    pts = [(x0 + nx * w0 / 2, y0 + ny * w0 / 2), (x1 + nx * w1 / 2, y1 + ny * w1 / 2),
           (x1 - nx * w1 / 2, y1 - ny * w1 / 2), (x0 - nx * w0 / 2, y0 - ny * w0 / 2)]
    spoly(c, pts, col, 'lin', edge, f, light=(1, .0))


def clipped(c, pts, fn):
    """Run fn(ImageDraw) on a scratch layer and keep only what falls inside pts."""
    layer = Image.new('RGBA', c.img.size, (0, 0, 0, 0))
    fn(ImageDraw.Draw(layer))
    m = Image.fromarray((_poly_mask(c, pts) * 255).astype(np.uint8))
    c.img.paste(layer, (0, 0), Image.composite(layer.split()[3], Image.new('L', c.img.size, 0), m))
    c.d = ImageDraw.Draw(c.img)


def line(c, p, col, w=1):
    c.d.line([(round(a), round(b)) for a, b in p], fill=col + (255,), width=w)


def dot(c, x, y, col):
    c.px(round(x), round(y), col)


def rect(c, x0, y0, x1, y1, col, **k):
    spoly(c, [(x0, y0), (x1, y0), (x1, y1), (x0, y1)], col, **k)


def scales(c, pts, col, step=3, dark=.62):
    """Overlapping scale armour pattern clipped to a shape."""
    a = _poly_mask(c, pts)
    ys, xs = np.nonzero(a)
    x0, x1, y0, y1 = xs.min(), xs.max(), ys.min(), ys.max()
    dk, lt = shade(col, dark, 1) + (255,), shade(col, 1.3) + (255,)

    def fn(d):
        r = 0
        for y in range(y0, y1 + step, step):
            off = step // 2 + 1 if r % 2 else 0
            for x in range(x0 - 4 + off, x1 + 4, step + 1):
                d.point((x + 1, y), fill=lt)
                d.point((x, y + 1), fill=dk); d.point((x + 1, y + 1), fill=dk); d.point((x + 2, y), fill=dk)
            r += 1
    clipped(c, pts, fn)


def stripes(c, pts, cols, horiz=True, w=3, gap=None):
    a = _poly_mask(c, pts)
    ys, xs = np.nonzero(a)
    x0, x1, y0, y1 = xs.min(), xs.max(), ys.min(), ys.max()
    def fn(d):
        k = 0
        rng = range(y0 - 2, y1 + 2, w) if horiz else range(x0 - 2, x1 + 2, w)
        for v in rng:
            col = cols[k % len(cols)]
            if col:
                if horiz: d.rectangle([x0 - 2, v, x1 + 2, v + w - 1], fill=col + (255,))
                else: d.rectangle([v, y0 - 2, v + w - 1, y1 + 2], fill=col + (255,))
            k += 1
    clipped(c, pts, fn)


def shadow_overlay(c, pts, a=70):
    """Darken part of the image under pts (soft form shadow, keeps alpha)."""
    m = _poly_mask(c, pts)
    arr = np.array(c.img).astype(float)
    opaque = arr[..., 3] > 0
    k = m & opaque
    arr[k, :3] = arr[k, :3] * (1 - a / 255 * .8) + np.array([30, 20, 50]) * (a / 255 * .2)
    c.img = Image.fromarray(arr.astype(np.uint8)); c.d = ImageDraw.Draw(c.img)


# --------------------------------------------------------------------- colours
H = hx
SK = dict(caesar=H('e2b48a'), cleo=H('cf9462'), hannibal=H('a8693a'), marcus=H('e9bf98'), centurion=H('d79c68'),
          legionary=H('e0aa7c'), carth=H('98602f'), gaul=H('f1c7a6'))
GOLDC = H('e6b93e'); BRONZE = H('b9803a'); STEEL = H('b3bcc6'); SILVER = H('d3dae2')
RED = H('b32a2a'); DRED = H('6e1c24'); PURPLE = H('72378f'); CREAM = H('f0e6cc'); LINEN = H('ece3cc')
TEAL = H('27768c'); LEAF = H('5a9a3c'); LEAF2 = H('86bb4c'); LEATHER = H('86562c'); DLEATHER = H('5a3a20')


# ---------------------------------------------------------------------- face
def head(c, cx, cy, r, sk, brow=H('3a2a20'), turn=-.12, jaw=.2, mouth=0, eye=H('3a2a1e'), lips=None,
         kohl=False, bad_eye=False, nose=1.0, brow_tilt=0, hollow=0):
    """Head of height 2r centred on (cx, cy). Face turned a little toward the light (left)."""
    rx = .80 * r
    big = r >= 14
    # neck
    spoly(c, [(cx - .40 * r, cy + .3 * r), (cx + .40 * r, cy + .3 * r), (cx + .46 * r, cy + 1.6 * r), (cx - .42 * r, cy + 1.6 * r)],
          shade(sk, .9, .15), 'lin', .6, light=(1, 0), f=(1.0, .94, .86, .78))
    # ears (far ear shows more because the face is turned left)
    sell(c, cx + rx * .96, cy + .08 * r, .15 * r, .21 * r, shade(sk, .9, .5))
    sell(c, cx - rx * .90, cy + .08 * r, .11 * r, .2 * r, sk)
    # face with a firm jaw
    pts = []
    n = 36
    for i in range(n):
        a = 2 * math.pi * i / n
        sa = math.sin(a)
        wx = math.cos(a) * rx * (1 - jaw * max(0, sa) ** 2)
        wy = sa * r * (1.0 if sa < 0 else 1.02)
        pts.append((cx + wx, cy + wy))
    spoly(c, pts, sk, 'rad', .6)
    fx = cx + turn * rx
    ey = cy + .04 * r
    # eyes
    for side in (-1, 1):
        ex = fx + side * .40 * rx * (1.0 if side < 0 else .92)
        wide = 1.0 if side < 0 else .86
        if big:
            ew, eh = .20 * rx * wide, .085 * r
            sell(c, ex, ey, ew, eh, H('f4f0e6'), edge=.0, f=(1, 1, .93, .88))
            ir = eh * .95
            icx = ex - side * .02 * rx - .04 * rx
            if bad_eye and side > 0:
                sell(c, icx, ey, ir, ir, H('7a8c96'), edge=.0, f=(1, .95, .9, .85)); dot(c, icx, ey, H('2a2a2a'))
            else:
                sell(c, icx, ey, ir, ir, eye, edge=.0, f=(1.1, 1, .85, .7))
                dot(c, icx, ey, H('120c08'))
            dot(c, icx - ir * .5, ey - ir * .5, H('ffffff'))
            line(c, [(ex - ew - 1, ey - eh * .2), (ex - ew * .3, ey - eh - .6), (ex + ew * .6, ey - eh - .6), (ex + ew + 1, ey)], shade(sk, .38, 1), 1)
            line(c, [(ex - ew, ey + eh + .8), (ex + ew, ey + eh + .8)], shade(sk, .82, .5), 1)
            if kohl:
                line(c, [(ex - ew - 1, ey - eh * .2), (ex - ew * .3, ey - eh - 1.4), (ex + ew * .6, ey - eh - 1.4), (ex + ew + 2, ey - eh * .6), (ex + ew + 5 * (1 if side > 0 else -1) * 0 + 4, ey - eh * 1.3)], H('141018'), 2)
                line(c, [(ex - ew, ey + eh + 1.2), (ex + ew + 2, ey + eh + .4)], H('141018'), 1)
                line(c, [(ex - ew, ey - eh - 4), (ex + ew, ey - eh - 4.5)], H('3a8a9a'), 1)
            # brows
            bt = brow_tilt
            bw = max(1, round(.05 * r))
            line(c, [(ex - ew - 1, ey - .27 * r + side * bt), (ex + ew * .2, ey - .31 * r), (ex + ew + 2, ey - .27 * r - side * bt + 1)], brow, bw + 1)
        else:
            ew = 1.5 if side < 0 else 1.0
            iy = round(ey)
            dot(c, ex - 1, iy, H('f2eee4')) if side < 0 else None
            dot(c, ex, iy, H('241810'))
            dot(c, ex, iy + 1, shade(sk, .8, .5))
            line(c, [(ex - 2 * (1 if side < 0 else .5), iy - 2.2), (ex + 1.4, iy - 2.2)], brow, 1)
            if kohl:
                dot(c, ex - 1, iy - 1, H('141018')); dot(c, ex + 1, iy - 1, H('141018'))
    # nose
    ny = cy + (.30 + .05 * (nose - 1)) * r
    line(c, [(fx + .02 * rx, ey + .02 * r), (fx + .1 * rx, ny - .05 * r)], shade(sk, .8, .6), 1)
    if big:
        line(c, [(fx - .02 * rx, ny + .02 * r), (fx + .16 * rx, ny + .02 * r)], shade(sk, .62, .8), 1)
        dot(c, fx - .12 * rx, ny - .04 * r, shade(sk, 1.1)); dot(c, fx - .1 * rx, ny - .1 * r, shade(sk, 1.15))
        dot(c, fx - .12 * rx, ny + .03 * r, shade(sk, .72, .8)); dot(c, fx + .14 * rx, ny + .03 * r, shade(sk, .72, .8))
    else:
        dot(c, fx + .1 * rx, ny, shade(sk, .7, .8)); dot(c, fx - .1 * rx, ny - 1, shade(sk, 1.12))
    # mouth
    my = cy + .55 * r
    lc = lips or mix(sk, H('9a3a3a'), .55)
    mw = .26 * rx
    if big:
        line(c, [(fx - mw, my - mouth * 1.2), (fx - mw * .3, my + .6), (fx + mw * .3, my + .6), (fx + mw, my - mouth * 1.2)], shade(lc, .55, 1), 1)
        line(c, [(fx - mw * .55, my + 2), (fx + mw * .55, my + 2)], lc if lips else shade(lc, 1.05), 1)
        dot(c, fx - mw * .1, my + 3.5, shade(sk, .8, .5))
        # cheek shadow on the far side + brow ridge shade
        sell(c, cx + rx * .62, cy + .28 * r, .28 * rx, .42 * r, shade(sk, .85, 1), edge=0, f=(1, 1, 1, 1)) if False else None
    else:
        line(c, [(fx - 2, my), (fx + 2, my)], shade(lc, .6, 1), 1)
        dot(c, fx, my + 1, shade(lc, 1.05))
    # cheekbone/jaw shade on the far (right) side
    if big:
        line(c, [(cx + rx * .72, cy + .15 * r), (cx + rx * .78, cy + .5 * r), (cx + rx * .5, cy + .85 * r)], shade(sk, .78, 1), 1)
        if hollow:
            line(c, [(fx - rx * .45, cy + .35 * r), (fx - rx * .35, cy + .6 * r)], shade(sk, .86, .6), 1)
    sell(c, cx + .04 * r, cy + 1.02 * r, .5 * r, .16 * r, shade(sk, .62, 1), edge=0, f=(1, 1, 1, 1)) if False else None
    return dict(fx=fx, ey=ey, rx=rx, my=my, ny=ny)


def hair_cap(c, cx, cy, r, col, top=-.2, side=.55, fringe=None, rx=None):
    """Cap of hair over the upper head. top: how far the hairline sits above brows (fraction of r)."""
    rx = rx or .86 * r
    pts = [(cx - rx * .99, cy + side * r)]
    for i in range(0, 19):
        a = math.pi + math.pi * i / 18
        pts.append((cx + rx * 1.04 * math.cos(a), cy + 1.06 * r * math.sin(a)))
    pts += [(cx + rx * .99, cy + side * r), (cx + rx * .8, cy - .30 * r), (cx, cy + top * r - .22 * r), (cx - rx * .8, cy - .32 * r)]
    spoly(c, pts, col, 'rad', .5)
    return pts


# ------------------------------------------------------------ head decorations
def laurel(c, cx, cy, r, col=LEAF, col2=LEAF2, width=1.7, ribbon=True):
    rx = .86 * r
    yc = cy - .46 * r
    n = 9 if r < 14 else 14
    for side in (-1, 1):
        for i in range(n):
            u = (i + .5) / n
            x = cx + side * rx * (.98 * u)
            y = yc + .24 * r * math.sqrt(max(0, 1 - u * u)) - .02 * r
            L = .17 * r * width + 1
            ang = math.atan2(-.5 * u, side) if side > 0 else math.atan2(-.5 * u, side)
            for k, (cc, off) in enumerate(((col, 0), (col2, -.1))):
                ox = L * .5 * math.cos(ang); oy = L * .5 * math.sin(ang)
                px, py = x, y + off * r * .9 * (1 if k else 0)
                w = max(.9, L * .38)
                pts = [(px - ox, py - oy), (px - oy * .0 + w * -math.sin(ang) * .6, py + w * math.cos(ang) * .6),
                       (px + ox, py + oy), (px + w * math.sin(ang) * .6, py - w * math.cos(ang) * .6)]
                if r < 14:
                    dot(c, px, py - (1 if k else 0), cc)
                    dot(c, px - side, py, shade(cc, .7, 1)) if not k else None
                else:
                    c.poly(pts, cc, shade(cc, .55, 1))
    if r >= 14:
        for i in range(0, n, 2):
            u = (i + .5) / n
            for side in (-1, 1):
                x = cx + side * rx * .98 * u; y = yc + .24 * r * math.sqrt(max(0, 1 - u * u)) - .06 * r
                dot(c, x, y, shade(LEAF2, 1.2))


def torc(c, cx, y, rx, ry, col=GOLDC, th=2):
    for a in range(200, 341, 4):
        x = cx + rx * math.cos(math.radians(a)); yy = y - ry * math.sin(math.radians(a)) * -1
        yy = y + ry * math.sin(math.radians(a - 180)) * -1
    pts = [(cx + rx * math.cos(math.radians(a)), y + ry * math.sin(math.radians(a))) for a in range(20, 161, 6)]
    line(c, pts, shade(col, .6, 1), th + 2)
    line(c, pts, col, th)
    line(c, [(x - .5, yy - .5) for x, yy in pts[: len(pts) // 2]], shade(col, 1.3), 1)
    for a in (20, 160):
        x, yy = cx + rx * math.cos(math.radians(a)), y + ry * math.sin(math.radians(a))
        c.ell(x, yy, th * .9 + .6, th * .9 + .6, shade(col, 1.1), shade(col, .55, 1))


def tufts(c, cx, cy, r, col, n, seed, reach=1.6, spread=75, drop=0.0, wid=.16):
    """Wild hair: clumps pointing up and outward from the crown, drawn back to front."""
    import random
    rg = random.Random(seed)
    items = []
    for k in range(n):
        u = (k + .5) / n * 2 - 1                       # -1 left .. 1 right
        ang = math.radians(-90 + u * spread + rg.uniform(-9, 9))
        L = r * (reach + rg.uniform(-.25, .3)) * (1 - .25 * abs(u) * 0 )
        base = (cx + r * .82 * math.sin(math.radians(u * 80)) * .9, cy - r * .55 + r * .5 * abs(u) ** 1.5)
        items.append((abs(u), base, ang, L, rg.random()))
    for _, (bx, by), ang, L, v in sorted(items, key=lambda t: -t[0]):
        tx, ty = bx + L * math.cos(ang), by + L * math.sin(ang) + drop * L
        w = r * wid
        nx, ny = -math.sin(ang), math.cos(ang)
        mx, my = bx + (tx - bx) * .55 + nx * w * .6, by + (ty - by) * .55 + ny * w * .6
        pts = [(bx - nx * w, by - ny * w), (mx - nx * w * .2, my - ny * w * .2), (tx, ty), (mx + nx * w * .9, my + ny * w * .9), (bx + nx * w, by + ny * w)]
        spoly(c, pts, shade(col, .88 + v * .26), 'lin', .55)


# ---------------------------------------------------------------------- busts
def bust_base(c, cx, top, W, col, slope=.28, bottom=128):
    top -= 3
    pts = [(cx - W / 2, bottom), (cx - W / 2 + 1, top + 20), (cx - W * .36, top + 6), (cx - W * .14, top),
           (cx + W * .14, top), (cx + W * .36, top + 6), (cx + W / 2 - 1, top + 20), (cx + W / 2, bottom)]
    spoly(c, pts, col, 'lin', .55, light=(1, .3))
    return pts


def bust_new(seed):
    return Canvas(128, 128, 64, 64, 2, seed)


def finish(c, grain=4):
    return c.finish(grain=grain, outline=True)


def bust_caesar():
    c = bust_new(11); sk = SK['caesar']
    # red paludamentum behind, gold cuirass in front
    bust_base(c, 64, 90, 116, shade(RED, .82, 1))
    cuir = [(14, 128), (16, 108), (24, 97), (46, 92), (82, 92), (104, 97), (112, 108), (114, 128)]
    spoly(c, cuir, H('d2a24c'), 'lin', .5, light=(1, .5))
    # muscle cuirass lines
    line(c, [(64, 102), (64, 128)], shade(H('d2a24c'), .62, 1), 1)
    for s in (-1, 1):
        line(c, [(64 + s * 4, 106), (64 + s * 18, 104), (64 + s * 30, 108)], shade(H('d2a24c'), .6, 1))
        line(c, [(64 + s * 4, 117), (64 + s * 17, 116), (64 + s * 26, 119)], shade(H('d2a24c'), .62, 1))
        dot(c, 64 + s * 17 - 1, 105, H('fbe39a')); dot(c, 64 + s * 17 - 2, 106, H('fbe39a'))
    # shoulder straps + tunic collar
    for s in (-1, 1):
        spoly(c, [(64 + s * 18, 92), (64 + s * 30, 93), (64 + s * 40, 100), (64 + s * 34, 104), (64 + s * 20, 97)], H('b88a36'), 'lin', .5)
    line(c, [(48, 91), (64, 99), (80, 91)], H('e8dfd0'), 2)
    # red cloak over right shoulder + gold fibula
    spoly(c, [(82, 90), (100, 94), (112, 108), (114, 128), (96, 128), (96, 108), (86, 99)], RED, 'lin', .5)
    c.ell(88, 98, 3.6, 3.6, GOLDC, shade(GOLDC, .5, 1)); dot(c, 87, 97, H('fff0b0'))
    # sash tied at chest
    # head
    f = head(c, 62, 56, 30, sk, brow=H('5a4630'), turn=-.14, jaw=.28, mouth=-.2, hollow=1, nose=1.2)
    # thin, combed-forward hair, receding temples
    hp = hair_cap(c, 62, 56, 30, H('a89270'), top=-.52, side=.28)
    for i in range(7):
        line(c, [(40 + i * 7, 34 - (i % 3) * 0), (45 + i * 6, 41 + abs(i - 3))], shade(H('a89270'), .7, 1), 1)
    for s in (-1, 1):  # temple wisps
        line(c, [(62 + s * 22, 40), (62 + s * 24, 52)], shade(H('a89270'), .75, 1), 1)
    # forehead lines
    line(c, [(50, 41), (58, 40)], shade(sk, .8, .6)); line(c, [(53, 44), (62, 43)], shade(sk, .8, .6))
    # worn cheeks, crows-feet
    line(c, [(77, 58), (80, 62)], shade(sk, .8, .6))
    laurel(c, 62, 56, 30)
    return finish(c)


def bust_cleopatra():
    c = bust_new(12); sk = SK['cleo']
    hair = H('1b1a28')
    # black wig (back mass) to shoulders
    spoly(c, [(24, 100), (26, 54), (36, 26), (64, 18), (92, 26), (102, 54), (104, 100), (86, 106), (42, 106)], hair, 'lin', .4, light=(1, .5))
    # dress shoulders
    base = bust_base(c, 64, 92, 98, LINEN)
    # gold wide collar (usekh): concentric arcs
    cx = 64
    def arc_pts(rx, ry, y0, a0=0, a1=180):
        return [(cx + rx * math.cos(math.radians(a)), y0 + ry * math.sin(math.radians(a))) for a in range(a0, a1 + 1, 6)]
    outer = arc_pts(44, 34, 92) ; inner = arc_pts(20, 12, 92)
    collar = outer + inner[::-1]
    spoly(c, collar, GOLDC, 'lin', .5, light=(1, .4))
    for k, (rx, ry, col) in enumerate(((38, 28, H('2a9aa8')), (32, 23, H('c8342e')), (26, 18, H('2a9aa8')))):
        pts = arc_pts(rx, ry, 92)
        line(c, pts, shade(col, .6, 1), 3); line(c, pts, col, 2)
        for a in range(6, 175, 12):
            x = cx + rx * math.cos(math.radians(a)); y = 92 + ry * math.sin(math.radians(a))
            dot(c, x, y, shade(GOLDC, 1.3))
    for a in range(6, 175, 8):
        x = cx + 44 * math.cos(math.radians(a)); y = 92 + 34 * math.sin(math.radians(a))
        c.ell(x, y, 1.4, 1.4, H('2a9aa8') if (a // 8) % 2 else H('c8342e'))
    # head
    f = head(c, 64, 56, 28, sk, brow=H('14121c'), turn=-.12, jaw=.34, mouth=.4, lips=H('b0323a'), kohl=True, eye=H('2a1a12'), nose=.9)
    # wig fringe + side locks
    rx = .86 * 28
    fr = [(64 - rx * 1.0, 60)]
    for i in range(0, 19):
        a = math.pi + math.pi * i / 18
        fr.append((64 + rx * 1.06 * math.cos(a), 56 + 1.08 * 28 * math.sin(a)))
    fr += [(64 + rx * 1.0, 60), (64 + rx * .92, 41), (64 + rx * .5, 37), (64, 36), (64 - rx * .5, 37), (64 - rx * .92, 41)]
    spoly(c, fr, hair, 'rad', .4)
    for s in (-1, 1):
        spoly(c, [(64 + s * rx * .97, 44), (64 + s * rx * 1.12, 50), (64 + s * rx * 1.12, 98), (64 + s * rx * .88, 98), (64 + s * rx * .9, 60)], hair, 'lin', .4)
    # hair sheen + gold beads
    line(c, [(44, 30), (54, 25), (66, 24)], H('4a4a6a'), 1); line(c, [(80, 28), (88, 33)], H('4a4a6a'), 1)
    for x in range(42, 88, 6):
        dot(c, x, 38 + abs(x - 64) // 8 * 0, GOLDC)
    # diadem band with uraeus
    line(c, [(40, 40), (50, 37), (64, 36), (78, 37), (88, 40)], shade(GOLDC, .6, 1), 4)
    line(c, [(40, 40), (50, 37), (64, 36), (78, 37), (88, 40)], GOLDC, 2)
    line(c, [(41, 39), (50, 36), (62, 35)], H('fff0b0'), 1)
    # uraeus cobra: hood + head + body curl
    spoly(c, [(60, 36), (68, 36), (70, 28), (64, 22), (58, 28)], H('d7a82e'), 'lin', .5)
    sell(c, 64, 21, 3.4, 3.6, GOLDC)
    line(c, [(62, 24), (66, 24)], H('7a5a10'), 1); dot(c, 64, 20, H('c8342e'))
    line(c, [(64, 28), (64, 35)], shade(GOLDC, .6, 1), 1)
    # earrings
    c.ell(37, 66, 1.8, 2.6, GOLDC, shade(GOLDC, .5, 1)); c.ell(91, 66, 1.8, 2.6, GOLDC, shade(GOLDC, .5, 1))
    return finish(c)


def bust_hannibal():
    c = bust_new(13); sk = SK['hannibal']
    bust_base(c, 64, 92, 116, DRED)
    # cloak folds + bronze scale cuirass
    cuir = [(24, 128), (26, 110), (34, 100), (50, 95), (78, 95), (94, 100), (102, 110), (104, 128)]
    spoly(c, cuir, H('a97a3a'), 'lin', .5, light=(1, .5))
    scales(c, cuir, H('a97a3a'), 3)
    # dark cloak over shoulders in front, bronze brooch
    spoly(c, [(8, 128), (10, 104), (22, 96), (36, 94), (28, 106), (24, 128)], H('7e2128'), 'lin', .5)
    spoly(c, [(120, 128), (118, 104), (106, 96), (92, 94), (100, 106), (104, 128)], H('5a161c'), 'lin', .5)
    c.ell(34, 100, 3.6, 3.6, H('c89a4a'), H('5a3a14')); dot(c, 33, 99, H('f6dd9a'))
    # linen collar
    line(c, [(46, 94), (64, 104), (82, 94)], H('d8cba8'), 2)
    # head: stern, bearded stubble, one pale eye
    f = head(c, 62, 56, 30, sk, brow=H('1c1410'), turn=-.12, jaw=.24, mouth=-.6, eye=H('1c1410'), bad_eye=True, brow_tilt=1.6, hollow=1)
    # short black curly beard along jaw + sideburn
    beard = H('221914')
    bp = [(40, 62), (44, 82), (54, 90), (64, 92), (76, 88), (86, 78), (86, 62), (80, 74), (72, 70), (64, 72), (54, 70), (46, 74)]
    # upper beard shape that leaves mouth free
    spoly(c, bp, beard, 'rad', .4)
    # re-draw mouth over beard
    line(c, [(55, 74), (62, 75.5), (70, 75), (74, 73)], H('5a2a2a'), 1)
    line(c, [(57, 77.5), (68, 77.5)], H('7a3a3a'), 1)
    for i in range(14):  # curls
        x = 44 + i * 3; y = 76 + 11 * math.sin(i / 13 * math.pi) + 1
        dot(c, x, y, H('3c2c24')); dot(c, x + 1, y + 1, H('0e0a08'))
    # scar over the left (viewer's right) eye
    line(c, [(76, 40), (79, 52), (77, 61)], H('8a4a3a'), 1)
    line(c, [(77, 41), (80, 52)], H('c8806a'), 1)
    # bronze helmet with cheek pieces and short dark-red crest
    helm = [(30, 56), (30, 40), (36, 26), (48, 17), (64, 14), (80, 17), (92, 26), (98, 40), (98, 56), (90, 56), (88, 44), (64, 38), (40, 44), (38, 56)]
    spoly(c, helm, H('b88236'), 'lin', .5, light=(1, .6))
    # brow band + rivets
    line(c, [(38, 41), (50, 37), (64, 36), (78, 37), (90, 41)], H('7a521e'), 3)
    line(c, [(39, 40), (50, 36), (62, 35)], H('f0cf86'), 1)
    for x in (44, 54, 64, 74, 84):
        dot(c, x, 37 + abs(x - 64) // 10, H('f4d890'))
    # cheek guards
    spoly(c, [(30, 50), (38, 48), (42, 66), (36, 72), (30, 64)], H('a07030'), 'lin', .5)
    spoly(c, [(98, 50), (90, 48), (86, 66), (92, 72), (98, 64)], H('906426'), 'lin', .5)
    # crest ridge + horsehair
    spoly(c, [(60, 15), (68, 15), (68, 8), (60, 8)], H('8a5a22'), 'lin', .5)
    for i in range(-14, 15):
        h = 14 - abs(i) * .55
        line(c, [(64 + i * .9, 9), (64 + i * 1.15 - 3, 9 - h * .9 + 3 + abs(i) * .2)], (H('a02a30') if i % 3 else H('6e1a22')), 1)
    line(c, [(62, 18), (60, 30)], H('f0cf86'), 1)
    return finish(c)


def bust_marcus():
    c = bust_new(14); sk = SK['marcus']
    # tunic + toga (cream) with purple border, military fibula at the right shoulder
    bust_base(c, 64, 92, 114, H('7a3d92'))
    toga = [(8, 128), (12, 106), (26, 97), (46, 92), (60, 108), (70, 110), (84, 94), (102, 98), (114, 108), (118, 128)]
    spoly(c, toga, CREAM, 'lin', .5, light=(1, .45))
    # folds
    for pts in ([(24, 128), (30, 108), (40, 99)], [(40, 128), (46, 112), (52, 104)], [(96, 128), (96, 112), (90, 102)]):
        line(c, pts, shade(CREAM, .78, 1), 1)
    # purple edge band (clavus) along the drape
    line(c, [(12, 108), (26, 99), (46, 94), (60, 110), (70, 112), (84, 96), (102, 100), (114, 110)], PURPLE, 4)
    line(c, [(12, 107), (26, 98), (46, 93)], H('a566c6'), 1)
    # visible purple tunic neck
    spoly(c, [(46, 93), (60, 108), (64, 112), (70, 110), (82, 93), (70, 97), (58, 97)], H('7a3d92'), 'lin', .5)
    c.ell(96, 98, 3.6, 3.6, GOLDC, shade(GOLDC, .5, 1)); dot(c, 95, 97, H('fff0b0'))
    f = head(c, 62, 56, 30, sk, brow=H('8a7c68'), turn=-.12, jaw=.22, mouth=0, eye=H('4a3a2a'), brow_tilt=-.6)
    # grey-brown curly hair + full beard
    hair = H('9a7c58')
    hair_cap(c, 62, 56, 30, hair, top=-.5, side=.5)
    for k in range(34):
        a = math.pi * (1.06 + .88 * k / 33)
        x = 62 + 27 * math.cos(a); y = 56 + 31 * math.sin(a) + 2
        c.ell(x, y, 3.4, 3.2, hair, shade(hair, .55, 1)); dot(c, x - 1, y - 1, shade(hair, 1.3))
    for k in range(9):  # fringe curls
        x = 40 + k * 6.2; y = 36 + abs(k - 4) * 1.3
        c.ell(x, y, 3.6, 3.0, hair, shade(hair, .55, 1)); dot(c, x - 1, y - 1, shade(hair, 1.3))
    beard = H('a89a86')
    bp = [(37, 58), (38, 76), (46, 90), (60, 99), (72, 98), (84, 88), (90, 76), (89, 58), (82, 70), (72, 68), (64, 70), (54, 68), (44, 72)]
    spoly(c, bp, beard, 'rad', .5)
    for k in range(18):
        t = k / 17
        x = 40 + t * 48; y = 78 + 17 * math.sin(t * math.pi) - 1
        c.ell(x, y, 3, 2.8, beard, shade(beard, .6, 1)); dot(c, x - 1, y - 1, shade(beard, 1.25))
    # moustache + mouth
    spoly(c, [(50, 71), (62, 69), (74, 71), (70, 76), (62, 74), (54, 76)], H('9a8c78'), 'lin', .5)
    line(c, [(56, 78), (68, 78)], H('5a3a38'), 1)
    # calm brow lines
    line(c, [(48, 41), (58, 40)], shade(sk, .82, .6)); line(c, [(70, 40), (80, 41)], shade(sk, .82, .6))
    laurel(c, 62, 56, 30, col=H('6aa040'), col2=H('a6c860'))
    return finish(c)


def bust_centurion():
    c = bust_new(15); sk = SK['centurion']
    bust_base(c, 64, 92, 116, H('b32a2a'))
    arm = [(10, 128), (12, 106), (24, 96), (44, 92), (84, 92), (104, 96), (116, 106), (118, 128)]
    spoly(c, arm, SILVER, 'lin', .5, light=(1, .5))
    scales(c, arm, SILVER, 3, .7)
    # shoulder cape of scale + phalerae (decorative discs) + red tunic neck
    for k, x in enumerate((44, 64, 84)):
        c.ell(x, 112, 5.4, 5.4, H('e6c25a') if k != 1 else H('f4e0a0'), shade(GOLDC, .5, 1)); c.ell(x, 112, 2.4, 2.4, shade(GOLDC, .8, 1))
        dot(c, x - 2, 110, H('fffbe0'))
    line(c, [(44, 106), (44, 98), (64, 98), (64, 106), (84, 98), (84, 106)], shade(LEATHER, 1, 1), 1)
    line(c, [(46, 93), (64, 101), (82, 93)], H('b32a2a'), 3)
    # vine staff held at right edge
    limb(c, 112, 128, 116, 70, 5, 5, H('b58b4a'))
    c.ell(114, 69, 3.2, 3.2, H('d6b46a'), shade(H('b58b4a'), .5, 1))
    f = head(c, 62, 58, 30, sk, brow=H('3a2418'), turn=-.12, jaw=.3, mouth=-.5, brow_tilt=1.2, hollow=1)
    # stubble
    stub = shade(sk, .72, .7)
    for y in range(72, 90, 2):
        for x in range(46, 82, 2):
            if (x + y) % 4 == 0 and ((x - 62) / 20) ** 2 + ((y - 60) / 28) ** 2 < 1:
                dot(c, x, y, stub)
    # helmet with cheek flaps, brow band
    helm = [(30, 58), (30, 40), (38, 26), (52, 19), (64, 18), (76, 19), (90, 26), (98, 40), (98, 58), (90, 56), (88, 46), (64, 40), (40, 46), (38, 56)]
    spoly(c, helm, SILVER, 'lin', .5, light=(1, .6))
    line(c, [(37, 43), (50, 39), (64, 38), (78, 39), (91, 43)], H('9aa4ae'), 3)
    line(c, [(38, 42), (50, 38), (62, 37)], H('ffffff'), 1)
    spoly(c, [(30, 52), (38, 50), (42, 68), (35, 74), (30, 66)], H('a6aeb8'), 'lin', .5)
    spoly(c, [(98, 52), (90, 50), (86, 68), (93, 74), (98, 66)], H('8c96a2'), 'lin', .5)
    # transverse crest: a fan from ear to ear over the dome
    cr = [(24, 30), (40, 12), (64, 5), (88, 12), (104, 30), (96, 32), (82, 22), (64, 18), (46, 22), (32, 32)]
    cr = [(22, 34), (30, 18), (46, 8), (64, 4), (82, 8), (98, 18), (106, 34), (98, 32), (90, 24), (64, 16), (38, 24), (30, 32)]
    spoly(c, cr, RED, 'lin', .45, light=(1, .8))
    for i in range(-20, 21):
        x = 64 + i * 2
        t = i / 20
        yb = 17 + 14 * abs(t) ** 1.8; yt = 4 + 26 * abs(t) ** 2.0
        line(c, [(x, yb), (x + t * 3, yt)], (H('d8483c') if i % 3 == 0 else shade(RED, .8, 1)), 1)
    line(c, [(30, 32), (46, 22), (64, 17), (82, 22), (98, 32)], H('7a1a1e'), 1)
    for x in (40, 64, 88):
        dot(c, x, 24 if x != 64 else 18, GOLDC)
    return finish(c)


def bust_legionary():
    c = bust_new(16); sk = SK['legionary']
    bust_base(c, 64, 92, 116, H('b32a2a'))
    # segmentata: curved horizontal plates + shoulder guards
    for k in range(4):
        y = 98 + k * 8
        plate = [(16 + k * 3, y + 9), (18 + k * 3, y), (46, y - 2 - (k == 0) * 2), (64, y + 2), (82, y - 2 - (k == 0) * 2), (110 - k * 3, y), (112 - k * 3, y + 9), (64, y + 11)]
        spoly(c, plate, STEEL, 'lin', .45, light=(.4, 1))
        for x in range(26, 104, 8):
            dot(c, x, y + 4, H('f6e6b0'))
    for s in (-1, 1):
        for k in range(3):
            spoly(c, [(64 + s * (28 + k * 5), 92 + k * 3), (64 + s * (40 + k * 6), 96 + k * 4), (64 + s * (47 + k * 6), 106 + k * 4), (64 + s * (36 + k * 5), 100 + k * 3)], H('b8c0ca') if s < 0 else H('9ca6b2'), 'lin', .45)
    line(c, [(48, 92), (64, 99), (80, 92)], H('b32a2a'), 3)
    # scutum edge at left, pilum at right
    limb(c, 114, 128, 118, 22, 3, 3, H('9a7040'))
    spoly(c, [(116, 22), (120, 22), (119, 8), (117, 8)], H('c8d0d8'), 'lin', .45)
    f = head(c, 62, 58, 29, sk, brow=H('4a3020'), turn=-.12, jaw=.28, mouth=-.2, hollow=0)
    # short hair/stubble
    stub = shade(sk, .7, .7)
    for y in range(74, 90, 2):
        for x in range(48, 78, 2):
            if (x + y) % 4 == 0 and ((x - 62) / 18) ** 2 + ((y - 62) / 26) ** 2 < 1:
                dot(c, x, y, stub)
    # galea: bowl, brass brow, neck guard, cheek guards
    helm = [(30, 58), (30, 42), (38, 28), (52, 20), (64, 18), (76, 20), (90, 28), (98, 42), (98, 58), (90, 56), (88, 46), (64, 41), (40, 46), (38, 56)]
    spoly(c, helm, H('a9b3be'), 'lin', .5, light=(1, .7))
    line(c, [(36, 44), (50, 40), (64, 39), (78, 40), (92, 44)], H('c89a3a'), 3)
    line(c, [(37, 43), (50, 39), (62, 38)], H('f6dc8a'), 1)
    # brass knob + neck guard
    c.ell(64, 18, 3, 3, H('d8aa44'), shade(H('d8aa44'), .5, 1)); dot(c, 63, 17, H('fff0b8'))
    spoly(c, [(98, 54), (104, 62), (104, 80), (94, 74)], H('8c96a2'), 'lin', .5)
    spoly(c, [(30, 52), (38, 50), (42, 68), (35, 74), (30, 66)], H('c0c8d2'), 'lin', .5)
    spoly(c, [(98, 52), (90, 50), (86, 68), (93, 74), (98, 66)], H('9ca6b2'), 'lin', .5)
    # plate ridges on dome
    line(c, [(64, 21), (64, 39)], H('8890a0'), 1); line(c, [(46, 25), (44, 41)], H('8890a0'), 1); line(c, [(82, 25), (84, 41)], H('7a8290'), 1)
    return finish(c)


def bust_carthaginian():
    c = bust_new(17); sk = SK['carth']
    bust_base(c, 64, 92, 116, TEAL)
    # linen cuirass with teal straps and fringed pteruges
    lin = [(14, 128), (16, 106), (26, 96), (46, 92), (82, 92), (102, 96), (112, 106), (114, 128)]
    spoly(c, lin, LINEN, 'lin', .5, light=(1, .5))
    stripes(c, lin, [None, shade(LINEN, .86, .6)], horiz=True, w=3)
    for x in range(20, 112, 10):
        line(c, [(x, 100 + abs(x - 64) // 16), (x, 128)], shade(LINEN, .78, 1), 1)
    for s in (-1, 1):
        spoly(c, [(64 + s * 18, 92), (64 + s * 30, 93), (64 + s * 38, 104), (64 + s * 30, 108), (64 + s * 20, 98)], H('2a8aa0'), 'lin', .5)
    line(c, [(14, 112), (114, 112)], H('c8342e'), 2)
    # round bronze shield edge at the left with sun disc
    sell(c, 12, 116, 24, 26, H('c08a3c'), edge=.5)
    sell(c, 12, 116, 15, 17, H('2a8aa0'), edge=.5, f=(1.05, 1, .9, .8))
    sell(c, 12, 116, 6, 7, H('e6c25a'))
    # spear at the right
    limb(c, 112, 128, 116, 26, 3, 3, H('8a5a2c'))
    spoly(c, [(113, 28), (119, 28), (116, 8)], H('c8d0d8'), 'lin', .45)
    f = head(c, 62, 58, 29, sk, brow=H('1a120e'), turn=-.12, jaw=.26, mouth=.1, eye=H('1a120e'), brow_tilt=.6, hollow=0)
    # curly black beard short + sideburn
    beard = H('1e1612')
    spoly(c, [(40, 66), (42, 80), (52, 89), (64, 91), (76, 88), (84, 79), (86, 66), (80, 76), (72, 72), (64, 74), (54, 72), (46, 77)], beard, 'rad', .4)
    line(c, [(56, 76), (62, 77.5), (70, 77), (74, 75)], H('6a3030'), 1)
    for i in range(12):
        x = 44 + i * 3.4; y = 78 + 10 * math.sin(i / 11 * math.pi)
        dot(c, x, y, H('3c2c24')); dot(c, x + 1, y + 1, H('0a0806'))
    # Punic helmet: tall conical bronze with turned-up point, cheek guards
    helm = [(30, 60), (30, 44), (36, 30), (46, 18), (58, 8), (66, 2), (72, 8), (84, 18), (92, 30), (98, 44), (98, 60), (90, 58), (88, 48), (64, 42), (40, 48), (38, 58)]
    spoly(c, helm, H('c18c3c'), 'lin', .5, light=(1, .7))
    line(c, [(36, 46), (50, 42), (64, 41), (78, 42), (92, 46)], H('8a5c22'), 3)
    line(c, [(37, 45), (50, 41), (62, 40)], H('f6dc8a'), 1)
    for y, w in ((22, 12), (30, 18), (38, 22)):
        line(c, [(64 - w + 3, y), (64 + w, y)], H('9a6a2a'), 1)
    line(c, [(64, 4), (61, 40)], H('f2d488'), 1)
    spoly(c, [(30, 54), (38, 52), (42, 70), (35, 75), (30, 68)], H('b0802e'), 'lin', .5)
    spoly(c, [(98, 54), (90, 52), (86, 70), (93, 75), (98, 68)], H('8e6422'), 'lin', .5)
    c.ell(66, 2, 3, 3, H('c8342e'), H('6a1a1a'))
    c.ell(98, 74, 1.6, 2.4, GOLDC, shade(GOLDC, .5, 1))
    return finish(c)


def bust_gaul():
    c = bust_new(18); sk = SK['gaul']
    hair = H('e08a28')
    # wild hair behind: big mass + clumps
    sell(c, 62, 50, 32, 30, shade(hair, .8), edge=.5)
    tufts(c, 62, 56, 30, hair, 9, 7, reach=.7, spread=85, drop=.12, wid=.36)
    for s_ in (-1, 1):
        spoly(c, [(62 + s_ * 22, 48), (62 + s_ * 36, 56), (62 + s_ * 39, 90), (62 + s_ * 33, 100), (62 + s_ * 29, 94), (62 + s_ * 25, 70)], shade(hair, .85), 'lin', .5)
        for j in range(4):
            line(c, [(62 + s_ * (27 + j), 58 + j * 3), (62 + s_ * (32 + j), 92)], shade(hair, 1.2 - j * .1), 1)
    # bare shoulders, checked cloak over right shoulder
    bust_base(c, 64, 92, 112, shade(sk, .98))
    spoly(c, [(50, 98), (64, 106), (78, 98), (74, 104), (64, 108), (54, 104)], shade(sk, .86, 1), 'lin', .5)  # collarbone shade
    line(c, [(46, 98), (58, 106)], shade(sk, .8, 1), 1); line(c, [(82, 98), (70, 106)], shade(sk, .8, 1), 1)
    cl = [(78, 92), (100, 96), (112, 108), (116, 128), (86, 128), (90, 106)]
    spoly(c, cl, H('2f7a4a'), 'lin', .5)
    stripes(c, cl, [None, H('d6b43a'), None, None, H('b32a2a'), None], horiz=False, w=3)
    stripes(c, cl, [None, None, H('c8342e'), None, None, None, H('f2d878')], horiz=True, w=4)
    c.ell(80, 97, 3.6, 3.6, GOLDC, shade(GOLDC, .5, 1))
    # long oval shield edge at the left, with boss
    for s_ in (-1, 1):  # pectoral shading
        line(c, [(64 + s_ * 6, 112), (64 + s_ * 18, 114), (64 + s_ * 32, 108)], shade(sk, .8, .5), 1)
        line(c, [(64 + s_ * 8, 113), (64 + s_ * 20, 116)], shade(sk, .9, .4), 1)
    line(c, [(64, 104), (64, 128)], shade(sk, .82, .5), 1)
    f = head(c, 62, 56, 29, sk, brow=H('c8741c'), turn=-.12, jaw=.24, mouth=-.2, eye=H('4a7a9a'), brow_tilt=1.2)
    # shaggy fringe tufts over forehead
    hp = hair_cap(c, 62, 56, 29, hair, top=-.45, side=.4)
    for k in range(10):
        x = 38 + k * 5.6; yb = 40 + (k % 2) * 4 + abs(k - 4.5) * .8
        spoly(c, [(x - 3.2, yb - 6), (x + 3.2, yb - 6), (x + 1, yb + 4)], shade(hair, 1.0 - (k % 3) * .07), 'lin', .55)
    # long drooping moustache + stubble chin
    mo = H('e8982e')
    for s in (-1, 1):
        spoly(c, [(62 + s * 2, 70), (62 + s * 12, 70), (62 + s * 24, 78), (62 + s * 29, 100), (62 + s * 21, 98), (62 + s * 14, 82), (62 + s * 4, 77)], shade(mo, .96 if s < 0 else .78), 'lin', .5)
        line(c, [(62 + s * 8, 72), (62 + s * 20, 80), (62 + s * 24, 94)], shade(mo, 1.25), 1)
    line(c, [(58, 79), (66, 79)], H('6a3030'), 1)
    for x in range(54, 72, 3):
        dot(c, x, 88, shade(hair, .9))
    # gold torc with terminals
    torc(c, 64, 92, 20, 9, GOLDC, 3)
    return finish(c)


# -------------------------------------------------------------------- figures
def fig_new(seed):
    c = Canvas(105, 105, 52, 94, 2, seed)
    c.ground_shadow(24, 7, 80, 52, 92)
    return c


def legs(c, y0, y1, col, boot=None, gap=7, w=9, bare=True):
    """Two legs, left foot a little forward. Returns foot y."""
    for k, x in enumerate((52 - gap - w / 2 - 1, 52 + gap - w / 2 + 1)):
        yb = y1 + (1 if k == 0 else -1)
        limb(c, x + w / 2, y0, x + w / 2 + (-1 if k == 0 else 1), yb, w, w - 1, col)
        if boot:
            spoly(c, [(x - 1, yb - 4), (x + w + 1, yb - 4), (x + w + 2, yb + 2), (x - 2, yb + 2)], boot, 'lin', .5)
            line(c, [(x, yb - 3), (x + w, yb - 3)], shade(boot, 1.3), 1)


def foot(c, x, y, col):
    spoly(c, [(x - 5, y - 3), (x + 4, y - 3), (x + 6, y + 1), (x - 6, y + 1)], col, 'lin', .5)


def fig_head(c, sk, cy=27, r=10, **k):
    return head(c, 53, cy, r, sk, **k)


def fig_caesar():
    c = fig_new(21); sk = SK['caesar']
    # cloak behind
    spoly(c, [(36, 38), (70, 38), (80, 78), (68, 90), (38, 90), (26, 78)], shade(RED, .82, 1), 'lin', .5)
    legs(c, 70, 90, sk, boot=H('8a5a2e'))
    # tunic + pteruges
    spoly(c, [(36, 62), (68, 62), (72, 76), (32, 76)], H('f0e3c8'), 'lin', .5)
    for x in range(34, 70, 6):
        spoly(c, [(x, 64), (x + 5, 64), (x + 5, 78), (x, 78)], H('a46a32'), 'lin', .5)
        dot(c, x + 2, 77, GOLDC)
    # cuirass
    cu = [(37, 38), (67, 38), (68, 52), (66, 66), (38, 66), (36, 52)]
    spoly(c, cu, H('d2a24c'), 'lin', .5, light=(1, .5))
    line(c, [(52, 42), (52, 64)], shade(H('d2a24c'), .62, 1), 1)
    for s in (-1, 1):
        line(c, [(52 + s * 3, 49), (52 + s * 10, 48), (52 + s * 13, 51)], shade(H('d2a24c'), .62, 1))
        dot(c, 52 + s * 7 - 1, 46, H('fbe39a'))
    # red sash
    spoly(c, [(37, 58), (67, 58), (67, 62), (37, 62)], RED, 'lin', .5)
    spoly(c, [(60, 60), (66, 60), (68, 72), (62, 72)], RED, 'lin', .5)
    # arms: right arm raised pointing, left arm down
    limb(c, 36, 41, 30, 58, 6, 5, sk); sell(c, 29, 60, 3, 3, sk)
    limb(c, 68, 41, 76, 52, 6, 5, sk); sell(c, 78, 52, 3.2, 3.2, sk)
    limb(c, 36, 40, 33, 50, 8, 7, H('d2a24c'))
    # red cloak over the right shoulder & fibula
    spoly(c, [(60, 36), (72, 40), (80, 60), (74, 76), (68, 70), (66, 46)], RED, 'lin', .5)
    c.ell(62, 40, 2.4, 2.4, GOLDC, shade(GOLDC, .5, 1))
    # scroll in hand
    spoly(c, [(28, 54), (31, 54), (31, 68), (28, 68)], H('efe0b8'), 'lin', .5)
    fig_head(c, sk, brow=H('5a4630'), jaw=.28, mouth=-.2)
    hair_cap(c, 53, 27, 10, H('a89270'), top=-.5, side=.3)
    laurel(c, 53, 27, 10)
    return finish(c, 5)


def fig_cleopatra():
    c = fig_new(22); sk = SK['cleo']
    hair = H('1b1a28')
    spoly(c, [(43, 22), (47, 15), (53, 13), (59, 15), (63, 22), (66, 36), (68, 58), (60, 60), (46, 60), (38, 58), (40, 36)], hair, 'lin', .4)
    # long linen sheath dress (legs hidden) with pleats
    dress = [(38, 40), (66, 40), (70, 66), (74, 90), (30, 90), (34, 66)]
    spoly(c, dress, LINEN, 'lin', .5, light=(1, .3))
    for x in range(35, 72, 5):
        line(c, [(x, 66), (x - (52 - x) * .12, 90)], shade(LINEN, .8, 1), 1)
    # gold girdle + blue sash
    spoly(c, [(38, 56), (66, 56), (67, 61), (37, 61)], GOLDC, 'lin', .5)
    for x in range(40, 66, 5):
        dot(c, x, 58, H('2a9aa8'))
    spoly(c, [(50, 61), (56, 61), (56, 86), (50, 86)], H('2a9aa8'), 'lin', .5)
    line(c, [(53, 62), (53, 86)], GOLDC, 1)
    foot(c, 44, 91, GOLDC); foot(c, 61, 91, GOLDC)
    # arms bare, bracelets; one holds a golden flail/sceptre
    limb(c, 38, 42, 33, 58, 5, 4, sk); sell(c, 32, 60, 2.6, 2.6, sk)
    limb(c, 67, 42, 72, 56, 5, 4, sk); sell(c, 73, 58, 2.6, 2.6, sk)
    for (x, y) in ((33, 55), (72, 53)):
        c.ell(x, y, 2.8, 1.4, GOLDC)
    limb(c, 74, 30, 74, 62, 2, 2, GOLDC)
    sell(c, 74, 28, 2.8, 2.8, H('2a9aa8'))
    # collar
    outer = [(52 + 17 * math.cos(math.radians(a)), 40 + 11 * math.sin(math.radians(a))) for a in range(0, 181, 12)]
    inner = [(52 + 6 * math.cos(math.radians(a)), 40 + 3 * math.sin(math.radians(a))) for a in range(0, 181, 12)]
    spoly(c, outer + inner[::-1], GOLDC, 'lin', .5)
    line(c, [(52 + 12 * math.cos(math.radians(a)), 40 + 7.5 * math.sin(math.radians(a))) for a in range(0, 181, 12)], H('2a9aa8'), 1)
    line(c, [(52 + 9 * math.cos(math.radians(a)), 40 + 5 * math.sin(math.radians(a))) for a in range(0, 181, 12)], H('c8342e'), 1)
    fig_head(c, sk, jaw=.32, mouth=.3, brow=H('14121c'), kohl=True, lips=H('b0323a'))
    # wig fringe
    fr = [(43, 27)]
    for i in range(0, 19):
        a = math.pi + math.pi * i / 18
        fr.append((53 + 8.2 * 1.06 * math.cos(a), 27 + 10.2 * math.sin(a)))
    fr += [(63, 27), (62, 21), (53, 18.5), (44, 21)]
    spoly(c, fr, hair, 'rad', .4)
    line(c, [(44, 20.5), (53, 18), (62, 20.5)], GOLDC, 2)
    spoly(c, [(51, 18.5), (55, 18.5), (56, 13), (53, 10), (50, 13)], GOLDC, 'lin', .5)
    dot(c, 53, 11, H('c8342e')); dot(c, 52, 11, H('7a5a10'))
    return finish(c, 5)


def fig_hannibal():
    c = fig_new(23); sk = SK['hannibal']
    # dark red cloak, long, behind
    spoly(c, [(34, 36), (72, 36), (84, 82), (70, 91), (36, 91), (22, 82)], shade(DRED, .9, 1), 'lin', .5)
    legs(c, 70, 90, sk, boot=H('3a2a1e'))
    spoly(c, [(36, 62), (68, 62), (72, 76), (32, 76)], H('3a2a38'), 'lin', .5)  # dark tunic
    for x in range(34, 70, 6):
        spoly(c, [(x, 70), (x + 5, 70), (x + 5, 78), (x, 78)], H('8a5a2a'), 'lin', .5)
    cu = [(37, 38), (67, 38), (69, 52), (66, 66), (38, 66), (35, 52)]
    spoly(c, cu, H('a97a3a'), 'lin', .5, light=(1, .5)); scales(c, cu, H('a97a3a'), 3)
    spoly(c, [(36, 60), (68, 60), (68, 64), (36, 64)], H('2c2220'), 'lin', .5)
    c.ell(52, 62, 2.4, 2, GOLDC, shade(GOLDC, .5, 1))
    # cloak over left shoulder in front
    spoly(c, [(32, 38), (44, 38), (42, 54), (36, 78), (26, 74)], DRED, 'lin', .5)
    c.ell(42, 41, 2.4, 2.4, H('c89a4a'), H('5a3a14'))
    limb(c, 36, 41, 30, 56, 6, 5, sk); sell(c, 29, 58, 3, 3, sk)
    limb(c, 68, 41, 76, 50, 6, 5, sk); sell(c, 78, 51, 3.2, 3.2, sk)
    # spear on right
    limb(c, 79, 20, 80, 90, 2.5, 2.5, H('7a5226'))
    spoly(c, [(77, 22), (82, 22), (79.5, 8)], H('c8d0d8'), 'lin', .45)
    # sheathed sword on hip
    spoly(c, [(60, 62), (63, 62), (66, 78), (63, 78)], H('2a1e18'), 'lin', .5)
    fig_head(c, sk, brow=H('1c1410'), mouth=-.5, eye=H('1c1410'), bad_eye=True, brow_tilt=1.2, jaw=.26)
    # short beard
    spoly(c, [(46, 30), (48, 36), (53, 39), (58, 36), (60, 30), (57, 33), (53, 32), (49, 33)], H('221914'), 'rad', .4)
    # bronze helmet + dark red crest
    helm = [(43, 30), (43, 24), (46, 17), (53, 13), (60, 17), (63, 24), (63, 30), (60, 29), (59, 24), (53, 21), (47, 24), (46, 29)]
    spoly(c, helm, H('b88236'), 'lin', .5, light=(1, .6))
    line(c, [(46, 22), (53, 20), (60, 22)], H('7a521e'), 1)
    spoly(c, [(47, 22), (50, 20), (49, 31), (46, 32)], H('a07030'), 'lin', .5) if False else None
    for i in range(-6, 7):
        line(c, [(53 + i * .7, 14), (53 + i * .95 - 2, 8 - 4 + abs(i) * .5)], (H('a02a30') if i % 2 else H('6e1a22')), 1)
    return finish(c, 5)


def fig_marcus():
    c = fig_new(24); sk = SK['marcus']
    legs(c, 72, 90, sk, boot=H('7a5030'))
    # tunic (purple) and cream toga draping to the knee
    spoly(c, [(36, 38), (68, 38), (72, 74), (70, 82), (34, 82), (32, 74)], H('7a3d92'), 'lin', .5, light=(1, .3))
    toga = [(34, 40), (50, 38), (56, 52), (66, 58), (72, 74), (70, 82), (36, 82), (30, 72)]
    spoly(c, toga, CREAM, 'lin', .5, light=(1, .35))
    for pts in ([(40, 54), (38, 81)], [(48, 60), (46, 81)], [(60, 66), (60, 81)]):
        line(c, pts, shade(CREAM, .78, 1), 1)
    line(c, [(34, 40), (50, 38), (56, 52), (66, 58), (72, 78)], PURPLE, 3)
    line(c, [(35, 40), (50, 38)], H('a566c6'), 1)
    spoly(c, [(60, 50), (72, 54), (72, 66), (62, 70)], shade(CREAM, .92), 'lin', .5)
    limb(c, 36, 42, 31, 60, 7, 6, shade(CREAM, .95)); sell(c, 30, 62, 3, 3, sk)
    limb(c, 68, 44, 74, 62, 6, 5, shade(CREAM, .85)); sell(c, 75, 64, 3, 3, sk)
    # scroll
    spoly(c, [(26, 60), (34, 60), (34, 64), (26, 64)], H('e8d8b0'), 'lin', .5)
    c.ell(25, 62, 1.8, 2.4, H('d6c08c'), H('7a6a40'))
    fig_head(c, sk, brow=H('8a7c68'), mouth=0, jaw=.22, eye=H('4a3a2a'))
    hair = H('9a7c58')
    hair_cap(c, 53, 27, 10, hair, top=-.5, side=.5)
    for k in range(10):
        a = math.pi * (1.05 + .9 * k / 9)
        c.ell(53 + 8.5 * math.cos(a), 27 + 9.8 * math.sin(a) + 1, 2.2, 2.1, hair, shade(hair, .55, 1))
    beard = H('a89a86')
    spoly(c, [(44, 28), (45, 36), (50, 40), (56, 40), (61, 36), (62, 28), (58, 33), (53, 32), (48, 33)], beard, 'rad', .5)
    for k in range(7):
        c.ell(46 + k * 2.6, 35 + 4 * math.sin(k / 6 * math.pi), 1.8, 1.8, beard, shade(beard, .6, 1))
    laurel(c, 53, 27, 10, col=H('6aa040'), col2=H('a6c860'))
    return finish(c, 5)


def fig_centurion():
    c = fig_new(25); sk = SK['centurion']
    spoly(c, [(36, 38), (70, 38), (78, 76), (68, 86), (36, 86), (28, 76)], shade(RED, .82, 1), 'lin', .5)  # cloak
    legs(c, 70, 90, sk, boot=H('6a4426'))
    # silver greaves
    for x in (41, 59):
        spoly(c, [(x, 78), (x + 7, 78), (x + 6, 91), (x + 1, 91)], H('c9d0d8'), 'lin', .5)
    spoly(c, [(36, 62), (68, 62), (72, 76), (32, 76)], H('c0392b'), 'lin', .5)
    for x in range(34, 70, 5):
        spoly(c, [(x, 68), (x + 4, 68), (x + 4, 78), (x, 78)], H('8a5a2e'), 'lin', .5)
    cu = [(36, 38), (68, 38), (69, 52), (66, 65), (38, 65), (35, 52)]
    spoly(c, cu, SILVER, 'lin', .5, light=(1, .5)); scales(c, cu, SILVER, 3, .72)
    for x in (44, 52, 60):
        c.ell(x, 50, 2.2, 2.2, H('e6c25a'), shade(GOLDC, .5, 1))
    spoly(c, [(36, 60), (68, 60), (68, 64), (36, 64)], H('7a4f1e'), 'lin', .5)
    limb(c, 36, 41, 30, 55, 6, 5, sk); sell(c, 29, 57, 3, 3, sk)
    limb(c, 68, 41, 76, 52, 6, 5, sk); sell(c, 78, 53, 3.2, 3.2, sk)
    limb(c, 79, 30, 80, 90, 3, 3, H('b58b4a'))
    sell(c, 79, 30, 2.6, 2.6, H('d6b46a'))
    # gladius on the hip
    spoly(c, [(58, 64), (62, 64), (64, 78), (61, 78)], H('3b2a20'), 'lin', .5)
    fig_head(c, sk, brow=H('3a2418'), mouth=-.4, jaw=.3, brow_tilt=1)
    helm = [(43, 31), (43, 24), (46, 17), (53, 14), (60, 17), (63, 24), (63, 31), (60, 30), (59, 24), (53, 21), (47, 24), (46, 30)]
    spoly(c, helm, SILVER, 'lin', .5, light=(1, .6))
    # transverse crest
    cr = [(39, 22), (43, 14), (49, 9), (53, 8), (57, 9), (63, 14), (67, 22), (63, 20), (53, 15), (43, 20)]
    spoly(c, cr, RED, 'lin', .45, light=(1, .8))
    for i in range(-13, 14):
        t = i / 13
        line(c, [(53 + i * .95, 15 + 3 * abs(t)), (53 + i * 1.05, 8 + 8 * abs(t) ** 2)], (H('d8483c') if i % 3 == 0 else shade(RED, .8, 1)), 1)
    return finish(c, 5)


def fig_legionary():
    c = fig_new(26); sk = SK['legionary']
    legs(c, 70, 90, sk, boot=H('6a4426'))
    spoly(c, [(36, 60), (68, 60), (72, 76), (32, 76)], H('b32a2a'), 'lin', .5)
    for x in range(34, 70, 5):
        spoly(c, [(x, 68), (x + 4, 68), (x + 4, 78), (x, 78)], H('8a5a2e'), 'lin', .5)
        dot(c, x + 2, 77, H('d8aa44'))
    # segmentata plates
    for k in range(5):
        y = 38 + k * 5
        spoly(c, [(37 - (k == 0) * 1, y + 5), (38, y), (66, y), (67 + (k == 0) * 1, y + 5)], STEEL, 'lin', .45, light=(.4, 1))
        dot(c, 44, y + 2, H('f6e6b0')); dot(c, 60, y + 2, H('f6e6b0'))
    for s in (-1, 1):
        spoly(c, [(52 + s * 10, 36), (52 + s * 17, 38), (52 + s * 19, 46), (52 + s * 11, 44)], STEEL if s < 0 else H('94a0ac'), 'lin', .45)
    limb(c, 68, 42, 74, 54, 6, 5, sk); sell(c, 75, 56, 3, 3, sk)
    # pilum on the right
    limb(c, 79, 18, 80, 92, 2.4, 2.4, H('8a5a2c'))
    spoly(c, [(78.5, 18), (81.5, 18), (80, 6)], H('d8dee6'), 'lin', .45)
    line(c, [(80, 18), (80, 32)], H('9aa4ae'), 1)
    fig_head(c, sk, brow=H('4a3020'), mouth=-.1, jaw=.3)
    helm = [(43, 31), (43, 24), (46, 17), (53, 13), (60, 17), (63, 24), (63, 31), (60, 30), (59, 24), (53, 21), (47, 24), (46, 30)]
    spoly(c, helm, H('a9b3be'), 'lin', .5, light=(1, .7))
    line(c, [(45, 24), (53, 21), (61, 24)], H('c89a3a'), 1)
    spoly(c, [(61, 29), (66, 33), (65, 38), (60, 34)], H('8c96a2'), 'lin', .5)
    # scutum on the left (big, curved, red, gold wings & boss)
    sh = [(18, 40), (36, 36), (38, 80), (24, 86), (16, 66)]
    spoly(c, sh, RED, 'lin', .45, light=(1, .5))
    line(c, [(18, 40), (36, 36), (38, 80), (24, 86), (16, 66), (18, 40)], H('e6c25a'), 1)
    c.ell(28, 60, 4.4, 4.4, H('e6c25a'), shade(GOLDC, .5, 1)); c.ell(28, 60, 2, 2, H('fff0b8'))
    for dy in (-1, 1):
        line(c, [(27, 60 + dy * 5), (21, 60 + dy * 9)], H('e6c25a'), 1)
        line(c, [(29, 60 + dy * 5), (34, 60 + dy * 9)], H('e6c25a'), 1)
    line(c, [(28, 40), (28, 55)], H('e6c25a'), 1); line(c, [(28, 65), (28, 84)], H('e6c25a'), 1)
    limb(c, 36, 42, 33, 56, 6, 5, sk); sell(c, 34, 57, 3, 3, sk)
    return finish(c, 5)


def fig_carthaginian():
    c = fig_new(27); sk = SK['carth']
    legs(c, 72, 90, sk, boot=H('5a3a20'))
    spoly(c, [(36, 60), (68, 60), (72, 78), (32, 78)], TEAL, 'lin', .5)
    for x in range(34, 70, 5):
        spoly(c, [(x, 72), (x + 4, 72), (x + 4, 82), (x, 82)], H('ece3cc'), 'lin', .5)
    cu = [(37, 38), (67, 38), (68, 52), (66, 66), (38, 66), (36, 52)]
    spoly(c, cu, LINEN, 'lin', .5, light=(1, .5))
    stripes(c, cu, [None, shade(LINEN, .86, .6)], horiz=True, w=3)
    for s in (-1, 1):
        spoly(c, [(52 + s * 9, 37), (52 + s * 16, 39), (52 + s * 15, 48), (52 + s * 9, 46)], H('2a8aa0'), 'lin', .5)
    line(c, [(37, 56), (67, 56)], H('c8342e'), 2)
    limb(c, 68, 42, 74, 54, 6, 5, sk); sell(c, 75, 55, 3.2, 3.2, sk)
    # spear
    limb(c, 79, 22, 80, 92, 2.4, 2.4, H('8a5a2c'))
    spoly(c, [(77.5, 24), (82.5, 24), (80, 8)], H('c8d0d8'), 'lin', .45)
    # sword at the hip (short, curved)
    spoly(c, [(60, 62), (63, 62), (66, 76), (63, 76)], H('3b2a20'), 'lin', .5)
    fig_head(c, sk, brow=H('1a120e'), mouth=.1, eye=H('1a120e'), jaw=.26)
    spoly(c, [(46, 30), (48, 36), (53, 38.5), (58, 36), (60, 30), (57, 33), (53, 32), (49, 33)], H('1e1612'), 'rad', .4)
    helm = [(43, 31), (43, 25), (46, 17), (50, 10), (54, 4), (57, 10), (61, 17), (63, 25), (63, 31), (60, 30), (59, 24), (53, 21), (47, 24), (46, 30)]
    spoly(c, helm, H('c18c3c'), 'lin', .5, light=(1, .7))
    line(c, [(45, 22), (53, 20), (61, 22)], H('8a5c22'), 1)
    c.ell(54, 4, 1.8, 1.8, H('c8342e'))
    # round shield (left) bronze with teal ring and sun disc
    sell(c, 27, 60, 13, 14, H('c08a3c'), edge=.5)
    sell(c, 27, 60, 9, 10, H('2a8aa0'), edge=.5, f=(1.05, 1, .9, .8))
    sell(c, 27, 60, 4, 4.5, H('e6c25a'))
    limb(c, 37, 42, 33, 54, 6, 5, sk)
    return finish(c, 5)


def fig_gaul():
    c = fig_new(28); sk = SK['gaul']
    hair = H('e08a28')
    sell(c, 53, 26, 11.5, 11, shade(hair, .8), edge=.5)
    tufts(c, 53, 27, 10, hair, 7, 5, reach=.6, spread=85, drop=.12, wid=.38)
    for s_ in (-1, 1):
        spoly(c, [(53 + s_ * 8, 26), (53 + s_ * 12, 30), (53 + s_ * 13, 42), (53 + s_ * 10, 44), (53 + s_ * 9, 34)], shade(hair, .85), 'lin', .5)
    # striped/checked trousers
    for k, x in enumerate((41.5, 62)):
        pts = [(x - 5, 64), (x + 5, 64), (x + 5.5, 90), (x - 5.5, 90)]
        spoly(c, pts, H('2f7a4a'), 'lin', .5)
        stripes(c, pts, [None, None, H('d6b43a'), None, H('b32a2a')], horiz=False, w=2)
        stripes(c, pts, [None, None, None, H('7ad1a0')], horiz=True, w=5)
        spoly(c, [(x - 6, 86), (x + 6, 86), (x + 7, 92), (x - 7, 92)], H('6a4426'), 'lin', .5)
    # belt + bare torso
    spoly(c, [(37, 38), (67, 38), (67, 52), (65, 64), (39, 64), (37, 52)], shade(sk, .98), 'lin', .5, light=(1, .5))
    for (x, y) in ((46, 48), (58, 48)):
        c.ell(x, y, 1.4, 1.2, shade(sk, .82, .5))
    line(c, [(52, 52), (52, 60)], shade(sk, .86, .8), 1)
    spoly(c, [(37, 60), (67, 60), (67, 66), (37, 66)], H('6a4426'), 'lin', .5)
    c.ell(52, 63, 2.4, 2, GOLDC, shade(GOLDC, .5, 1))
    # checked cloak on the right shoulder
    cl = [(58, 36), (70, 38), (76, 56), (70, 66), (64, 50)]
    spoly(c, cl, H('2f7a4a'), 'lin', .5); stripes(c, cl, [None, H('d6b43a'), None, H('b32a2a')], horiz=False, w=3)
    limb(c, 36, 42, 31, 56, 6.5, 5.5, sk); sell(c, 30, 58, 3.2, 3.2, sk)
    limb(c, 68, 42, 75, 53, 6.5, 5.5, sk); sell(c, 77, 55, 3.4, 3.4, sk)
    limb(c, 36, 41, 35, 50, 8, 7, shade(sk, 1.02)) if False else None
    # long sword (right), blade up
    limb(c, 79, 18, 79, 54, 3, 3, H('c8d0d8'))
    line(c, [(79, 20), (79, 52)], H('f0f4f8'), 1)
    spoly(c, [(74, 54), (84, 54), (84, 57), (74, 57)], GOLDC, 'lin', .5)
    limb(c, 79, 57, 79, 64, 2.6, 2.6, DLEATHER)
    # long oval shield (left), blue with white spine and boss
    sh = [(28 + 10.5 * math.cos(a_ := math.radians(t)) * (1 if True else 0), 63 + 31 * math.sin(a_)) for t in range(0, 360, 12)]
    spoly(c, sh, H('2a5a9a'), 'lin', .45, light=(1, .5))
    line(c, sh + [sh[0]], H('d8dee6'), 1)
    line(c, [(28, 34), (28, 92)], H('d8dee6'), 2)
    sell(c, 28, 62, 4.6, 4.6, H('c8d0d8')); sell(c, 28, 62, 2, 2, H('f0f4f8'))
    for y in (46, 78):
        line(c, [(21, y), (35, y)], H('7ab0e8'), 1)
    fig_head(c, sk, brow=H('c8741c'), mouth=-.1, eye=H('4a7a9a'), jaw=.24)
    # fringe tufts
    hair_cap(c, 53, 27, 10, hair, top=-.45, side=.4)
    for k in range(6):
        x = 46 + k * 2.4
        spoly(c, [(x - 1.8, 20), (x + 1.8, 20), (x + .5, 25.5)], shade(hair, 1 - (k % 3) * .07), 'lin', .55)
    mo = H('e8982e')
    for s in (-1, 1):
        spoly(c, [(53 + s * 1, 31), (53 + s * 6, 31), (53 + s * 10, 35), (53 + s * 11, 44), (53 + s * 8, 43), (53 + s * 6, 36), (53 + s * 2, 34)], shade(mo, .96 if s < 0 else .78), 'lin', .5)
    torc(c, 53, 39, 8, 3.5, GOLDC, 2)
    return finish(c, 5)


CHARS = {
    'caesar': (bust_caesar, fig_caesar), 'cleopatra': (bust_cleopatra, fig_cleopatra),
    'hannibal': (bust_hannibal, fig_hannibal), 'marcus-aurelius': (bust_marcus, fig_marcus),
    'centurion': (bust_centurion, fig_centurion), 'legionary': (bust_legionary, fig_legionary),
    'carthaginian': (bust_carthaginian, fig_carthaginian), 'gaul': (bust_gaul, fig_gaul),
}

if __name__ == '__main__':
    out = pathlib.Path(sys.argv[1]); out.mkdir(parents=True, exist_ok=True)
    only = sys.argv[2:] or list(CHARS)
    for cid in only:
        b, f = CHARS[cid]
        save_webp(b(), out / f'portrait-{cid}.webp', QUALITY if (QUALITY := 80) else 80)
        save_webp(f(), out / f'figure-{cid}.webp', 80)
    print('ok')
