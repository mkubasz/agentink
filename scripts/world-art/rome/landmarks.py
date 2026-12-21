"""22 landmark sprites (384x384 WebP) for the Rome world pack. Run: python landmarks.py <outdir> [ids...]
Original procedural art (Python + Pillow + numpy): 2:1 isometric, light from the top left, soft ground shadow."""
import sys, pathlib, math, json
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from landmarks_lib import *

REG = {}
def landmark(fn):
    REG[fn.__name__.replace('_', '-')] = fn
    return fn

def col(h): return hx(h)
BRICK = hx('b8663f'); TRAVD = hx('b9a782'); MARB = hx('ece6d6'); ROOFT = hx('b9502e'); DARK = (40, 28, 26)

# ---------------------------------------------------------------- Rome ------
@landmark
def colosseum():
    c = new(101, 128)
    a, b = 54, 40
    ground_ell(c, a+8, b+6, hx('c4b494'))
    # inside: far wall (inner face), cavea, arena
    zt = 52
    def ruin(t):  # outer ring stays full on the left, steps down on the right side
        if 18 < t < 62: return 52 - 10*min(1, (t-18)/12) - 10*(1 if t > 40 else 0)
        return 52
    ell_wall(c, 0, 0, a-3, b-3, 0, 52, shade(TRAV, .8), t0=180, t1=360, inner=True, step=1)
    ell_wall(c, 0, 0, a-3, b-3, 0, 40, shade(TRAV, .9), t0=180, t1=360, inner=True, step=1)
    # seating rings stepping down to the arena
    steps = 7
    for i in range(steps):
        k = 1 - .1*(i+1); z = 38 - i*4.2
        ell_fill(c, 0, 0, (a-6)*k+1, (b-6)*k+1, z, shade(hx('d8c8a4') if i % 2 else hx('c7b48c'), 1.0 - i*.015))
        ell_band(c, 0, 0, (a-6)*k+1, (b-6)*k+1, z, shade(TRAV, .65), 1, 0, 180)
    ell_fill(c, 0, 0, 30, 20, 4, hx('d6bf86'))
    for _ in range(90):
        t = c.rng.uniform(0, 360); rr = math.sqrt(c.rng.random()); x, y = epos(0, 0, 30*rr, 20*rr, t)
        c.px(*c.P(x, y, 4), shade(hx('d6bf86'), c.rng.choice([.85, 1.1])))
    # hypogeum hint: dark cross trenches
    ell_band(c, 0, 0, 16, 9, 4, hx('8a6b3e'), 1, 0, 360)
    # outer front wall, three arcades and an attic
    t_a = lambda t: 1.0
    def facade(tm, z0, zt): return None
    ell_wall(c, 0, 0, a, b, 0, 52, TRAV, hfun=ruin, step=1)
    # ruined edge: expose a lighter inner core where the outer wall is lower
    for z0, z1 in ((0, 15), (16, 30), (31, 43)):
        n = 40
        ell_pilasters(c, 0, 0, a, b, z0, z1, n, shade(TRAV, 1.12), 1.7, hfun=ruin, offset=0)
        ell_arches(c, 0, 0, a, b, z0 + 2, z1 - 1, n, hfun=ruin, depth=(52, 38, 34) if z0 else (36, 26, 24), zs_frac=.55, dt_frac=.30)
        ell_band(c, 0, 0, a+.5, b+.5, z1 + .5, shade(TRAV, .72), 1)
        ell_band(c, 0, 0, a+.5, b+.5, z1 + 1.5, shade(TRAV, 1.2), 1)
    # attic windows
    for k in range(40):
        tt = 360.0*(k+.5)/40
        if 3 < tt < 177 and 52 - 10 > 0 and ruin(tt) > 50:
            p = [c.P(*epos(0, 0, a, b, tt - 1.2), 45), c.P(*epos(0, 0, a, b, tt + 1.2), 45), c.P(*epos(0, 0, a, b, tt + 1.2), 49), c.P(*epos(0, 0, a, b, tt - 1.2), 49)]
            c.poly(p, (60, 46, 42))
    ell_band(c, 0, 0, a+.5, b+.5, 52, shade(TRAV, 1.2), 1)
    ell_band(c, 0, 0, a+.5, b+.5, 51, shade(TRAV, .7), 1)
    # velarium masts on the rim (left, intact side)
    for tt in range(6, 100, 10):
        x, y = epos(0, 0, a-1, b-1, tt)
        if ruin(tt) > 50:
            sx, sy = c.P(x, y, 52); c.d.line([(round(sx), round(sy)), (round(sx), round(sy)-5)], fill=DWOOD + (255,), width=1)
    return finish(c)

def pantheon_drum(c):
    pass

@landmark
def pantheon():
    c = new(102, 120)
    ground(c, 36, hx('cfc2a4'))
    # rotunda: drum + stepped dome
    cx, cy = -6, -14
    drum = banded([(1e9, BRICK)], courses=3.2)
    def drumcol(zz, phi, R, top):
        base = drum(zz, phi, R, top)
        # marble band under the dome
        base[zz > 27] = np.array(TRAV, float)
        return base
    revolve(c, cx, cy, 0, [(0, 22), (30, 22), (30, 23.5), (33, 23.5), (33, 21.5)], BRICK, colfn=drumcol)
    # stepped dome: concrete with coffers rings, copper-tinted rim
    prof = [(0, 21.5)]
    H = 28.0
    for i in range(1, 41):
        t = i/40; ang = t*math.pi/2
        prof.append((H*math.sin(ang)*.82, 21.5*math.cos(ang)*.98 + 2.0*(1-t)*0))
    # stepped rings = repeated z with slightly larger r each step
    st = []
    for i in range(0, 7):
        z = i*3.2; r = 21.5*math.cos(math.asin(min(.98, z/ (H*.82+.001))))
        st += [(z, r+1.2), (z+3.0, r+.2)]
    st.append((H*.8, 6.5)); st.append((H*.8, 6.0)); st.append((H*.86, 5.6))
    domecol = lambda zz, phi, R, top: np.ones(zz.shape+(3,)) * np.array(hx('b8b4a4'), float) * (1 - .12*(((zz/3.2) % 1.0) < .18))[..., None]
    revolve(c, cx, cy, 33, st, hx('b8b4a4'), colfn=domecol, top_col=(30, 28, 32), tol=1.4)
    # oculus
    sx, sy = c.P(cx, cy, 33 + H*.86); c.ell(sx, sy, 6.5, 3.3, (22, 22, 28), hx('c8bfa8'))
    # portico: pediment, 8 columns (front), podium, steps
    px0, px1, py0, py1 = -4, 26, 6, 28
    c.box(px0-2, py0-2, 0, px1+2, py1+2, 4, TRAV, c.courses(3, 8))
    for i in range(4):
        c.box(px0+8-i*2.5, py1+2+i*1.5, 0, px1-8+i*2.5, py1+3.5+i*1.5, 3.6 - i*.8, shade(TRAV, 1.05 - i*.03))
    # portico block behind columns
    c.box(px0+1, py0, 4, px1-1, py1-8, 38, hx('c9b99a'), c.courses(4, 8, shade(TRAV, .8)))
    # column rows: front row (y = py1) and sides
    colonnade_y(c, py1-1, px0+3, px1-3, 8, 4, 36, 2.1, MARB)
    for yy in (py1-14, py1-7):
        pass
    for yy in (py1-14, py1-7): 
        c.column(px0+3, yy, 4, 36, 2.1, MARB); c.column(px1-3, yy, 4, 36, 2.1, MARB)
    # entablature + pediment
    c.box(px0-1, py0, 38, px1+1, py1+1, 42, MARB, c.courses(2, 8, shade(MARB, .8)))
    c.gable(px0-1, py0, px1+1, py1+1, 42, 12, hx('c8b090'), 'y', 1, 2, gcol=shade(MARB, 1.05))
    for q in (-3, 0, 3):
        c.px(*c.P((px0+px1)/2+q*2, py1+1, 47), shade(MARB, .7))
    cypress(c, -26, 16, 20); cypress(c, 20, -22, 22); bush(c, -22, 24, 4)
    return finish(c)

@landmark
def pharos_alexandria():
    c = new(103, 164)
    water_poly(c, [(-44, -44), (44, -44), (44, 44), (-44, 44)], -1, hx('3a8fb4'), n=120)
    ground(c, 32, hx('cbbd9c'))
    # sea around the island (below plate): paint water diamonds at the sides
    c.box(-24, -24, 0, 24, 24, 12, hx('d5c8a6'), c.courses(4, 8))   # podium wall
    c.box(-18, -18, 12, 18, 18, 14, hx('e0d4b4'))
    # three stages: square, octagon, round, lantern
    s1 = hx('e3dcc8')
    c.box(-14, -14, 14, 14, 14, 62, s1, c.courses(4, 7, shade(s1, .8)))
    for z in (28, 42, 54):
        c.hole(('y', 14), -2.2, 2.2, z-5, z-2, depth_col=(70, 58, 52))
        c.quad3([(14, -2.2, z-5), (14, 2.2, z-5), (14, 2.2, z-1), (14, -2.2, z-1)], (66, 54, 48), 0)
    c.box(-16, -16, 62, 16, 16, 65, shade(s1, 1.02))
    # octagon (approximated by revolve with 8-facet shading -> use a narrower square rotated look)
    revolve(c, 0, 0, 65, [(0, 10.5), (36, 10.5), (36, 12), (38, 12)], s1,
            colfn=banded([(1e9, hx('e6dfcb'))], courses=4.0, ribs=8, rib_amt=.18), top_col=hx('f0ead8'))
    for z in (80, 92):
        sx, sy = c.P(0, 10.4, 65 + z - 65); c.ell(sx-5, sy+2, 1.3, 2.4, (60, 48, 44))
    # lantern pavilion + fire
    revolve(c, 0, 0, 103, [(0, 6.5), (11, 6.5), (11, 7.5), (13, 7.5)], hx('d8cfb8'),
            colfn=banded([(1e9, hx('d8cfb8'))], ribs=8, rib_amt=.4), top_col=hx('e8e0cc'))
    for k in range(6):
        ang = math.radians(k*60 + 20)
        c.column(math.cos(ang)*5.5, math.sin(ang)*5.5, 104, 113, 1.0, hx('c8b890'), flutes=False, cap=False)
    sx, sy = c.P(0, 0, 112); c.ell(sx, sy, 4.2, 2.1, hx('e8641c')); c.ell(sx, sy-1, 3, 3.5, hx('f6b02c')); c.ell(sx, sy-2, 1.6, 2.4, hx('fff1a8'))
    revolve(c, 0, 0, 116, [(0, 7.5), (1.5, 7.5), (1.5, 6), (4, 3), (8, 0.6)], BRONZE, colfn=None, tol=.6)
    # Triton statue on top
    sx, sy = c.P(0, 0, 124); c.d.line([(round(sx), round(sy)), (round(sx), round(sy)-6)], fill=BRONZE + (255,), width=2)
    c.ell(sx, sy-8, 2, 2, shade(BRONZE, 1.2))
    # harbour sea bits
    return finish(c)

@landmark
def forum_romanum():
    c = new(104, 136)
    ground_rect(c, -42, -38, 42, 38, hx('d3c6a6'))
    for i in range(-40, 42, 8):
        c.line3((i, -36, 2), (i, 36, 2), shade(hx('d3c6a6'), .9))
    for j in range(-36, 38, 8):
        c.line3((-40, j, 2), (40, j, 2), shade(hx('d3c6a6'), .9))
    c.box(-6, -36, 2, 40, -12, 22, hx('dccfae'), c.courses(4, 8))
    arcade_x(c, 40, -34, -14, 3, 4, 14, depth=(66, 50, 44))
    c.gable(-6, -36, 40, -12, 22, 8, ROOFT, 'x', 1, 3)
    c.box(-40, -34, 2, -10, -4, 10, TRAV, c.courses(3, 8))
    for i in range(4):
        c.box(-34+i*2, -4+i*1.5, 2, -16-i*2, -2.5+i*1.5, 9-i*2.2, shade(TRAV, 1.05))
    c.box(-36, -30, 10, -14, -8, 34, hx('d2c6a8'))
    colonnade_y(c, -8, -35, -15, 6, 10, 32, 1.9, MARB)
    for yy in (-14, -20, -26):
        c.column(-35, yy, 10, 32, 1.9, MARB); c.column(-15, yy, 10, 32, 1.9, MARB)
    c.box(-38, -32, 32, -12, -6, 36, MARB)
    c.gable(-38, -32, -12, -6, 36, 10, hx('c8a888'), 'y', 1, 2, gcol=shade(MARB, 1.0))
    c.box(2, 8, 2, 30, 18, 8, TRAV, c.courses(3, 6))
    for xx in (5, 11, 17, 23, 28):
        c.box(xx-1, 18, 5, xx+1, 21.5, 7, BRONZE)
        c.ell(*c.P(xx, 21.5, 6), 1.4, 1.4, shade(BRONZE, 1.25))
    c.box(2, 8, 8, 30, 18, 9, shade(TRAV, 1.1))
    c.box(-6, 20, 2, 0, 26, 5, TRAV); c.column(-3, 23, 5, 40, 1.8, MARB)
    c.box(-6, 20, 40, 0, 26, 43, MARB); c.ell(*c.P(-3, 23, 47), 2.2, 2.6, GOLD, shade(GOLD, .6))
    c.box(30, -6, 2, 40, 6, 28, MARB, c.courses(4, 7, shade(MARB, .8)))
    c.hole(('y', 6), 32, 38, 2, 14, depth_col=(70, 58, 52))
    c.box(29, -7, 28, 41, 7, 31, MARB); c.box(31, -5, 31, 39, 5, 35, hx('d8b84a'))
    for p in ((-38, 34), (-26, 34), (38, 30), (-2, 34)):
        cypress(c, p[0], p[1], 20)
    return finish(c)

@landmark
def triumphal_arch():
    c = new(105, 150)
    ground_rect(c, -34, -16, 34, 18, hx('cfc2a4'))
    base = MARB
    c.box(-28, -9, 2, 28, 9, 48, base, c.courses(4, 9, shade(base, .78)))
    c.hole(('y', 9), -8, 8, 2, 29, depth_col=(86, 72, 64), glow=hx('f2e2b0'), frame=hx('8c8472'))
    c.hole(('y', 9), -23, -14, 2, 20, depth_col=(86, 72, 64), frame=hx('8c8472'))
    c.hole(('y', 9), 14, 23, 2, 20, depth_col=(86, 72, 64), frame=hx('8c8472'))
    c.quad3([(28, -6, 14), (28, 6, 14), (28, 6, 40), (28, -6, 40)], shade(base, .58, 1), .5)
    c.quad3([(28, -5, 17), (28, 5, 17), (28, 5, 26), (28, -5, 26)], shade(base, .5, 1), 0)
    for xx in (-18.5, 18.5):
        sx, sy = c.P(xx, 9, 33); c.ell(sx, sy, 5, 5, hx('d9d0b4'), shade(base, .6))
        c.ell(sx, sy, 2.8, 2.8, hx('b49b6c'))
    for xx in (-27, -11, 11, 27):
        c.box(xx-3, 9, 2, xx+3, 13, 8, base)
        c.column(xx, 11, 8, 40, 2.2, MARB)
    c.box(-31, -10, 48, 31, 14, 53, base, c.courses(3, 9))
    c.box(-24, -8, 53, 24, 12, 66, base, c.courses(3, 9, shade(base, .8)))
    c.quad3([(-18, 12.1, 56), (18, 12.1, 56), (18, 12.1, 63), (-18, 12.1, 63)], hx('c79c3a'), .55)
    for xx in range(-16, 17, 4):
        c.line3((xx, 12.2, 58), (xx+2, 12.2, 58), shade(GOLD, 1.1)); c.line3((xx, 12.2, 61), (xx+3, 12.2, 61), shade(GOLD, 1.1))
    c.box(-26, -9, 66, 26, 13, 69, base)
    c.box(-13, 0, 69, 13, 5, 72, BRONZE)
    for xx in (-10, -5, 5, 10):
        c.box(xx-1.5, 1, 72, xx+1.5, 3.2, 79, shade(BRONZE, 1.12))
        c.ell(*c.P(xx, 2, 81), 1.8, 1.8, shade(BRONZE, 1.2), shade(BRONZE, .5))
    c.box(-3, 0, 72, 3, 3, 80, hx('8a5f26')); c.ell(*c.P(0, 1.5, 83), 2.4, 2.4, shade(BRONZE, 1.2), shade(BRONZE, .5))
    cypress(c, -33, 17, 18); cypress(c, 33, 16, 18)
    return finish(c)

@landmark
def aqueduct():
    c = new(106, 130)
    ground_rect(c, -52, -12, 52, 14, hx('9a8a68'), grass=hx('8aae54'))
    L = hx('d1c19a')
    c.box(-50, -6, 2, 50, 6, 24, L, c.courses(4, 9, shade(L, .78)))
    n1 = 6; pitch = 100/n1
    for i in range(n1):
        m = -50 + pitch*(i+.5)
        c.hole(('y', 6), m-5.2, m+5.2, 2, 14, depth_col=(70, 60, 52), frame=hx('8c8472'))
    c.hole(('x', 50), -3.2, 3.2, 2, 14, depth_col=(70, 60, 52))
    c.box(-50, -5, 24, 50, 5, 44, shade(L, 1.04), c.courses(4, 9, shade(L, .78)))
    n2 = 12; p2 = 100/n2
    for i in range(n2):
        m = -50 + p2*(i+.5)
        c.hole(('y', 5), m-2.9, m+2.9, 24, 34, depth_col=(70, 60, 52), frame=hx('8c8472'))
    c.box(-50, -6, 24, 50, 6, 26, shade(L, 1.08))
    c.box(-50, -5.5, 44, 50, 5.5, 47, shade(L, .98))
    c.quad3([(-50, -3.5, 47), (50, -3.5, 47), (50, 3.5, 47), (-50, 3.5, 47)], hx('4fa6c8'), 0)
    for k in range(6):
        c.line3((50, -1+k*.4, 46-k*.4), (50, -1+k*.4, 37), hx('7cc4e0'))
    for p in (-46, -20, 18, 44):
        bush(c, p, 10, 4, OLIVE)
    cypress(c, 46, 11, 20); cypress(c, -48, 12, 20)
    return finish(c)

@landmark
def thermae():
    c = new(107, 136)
    ground_rect(c, -42, -40, 42, 40, hx('cdbf9f'), grass=hx('9fb668'))
    c.box(-40, -38, 2, 40, -34, 20, hx('d9c9a4'), c.courses(4, 8))
    c.box(-40, -38, 2, -36, 36, 20, hx('d3c29c'), c.courses(4, 8))
    B = hx('c77a52')
    c.box(-22, -30, 2, 24, -4, 34, B, c.courses(4, 9, shade(B, .78)))
    arcade_y(c, -4, -21, 23, 4, 8, 24, depth=(48, 34, 30), frame=hx('e6d6b0'), fill=.55)
    c.gable(-22, -30, 24, -4, 34, 14, hx('9a5a3a'), 'x', 2, 3)
    c.box(-6, -18, 34, 8, -4, 46, shade(B, 1.05), c.courses(4, 8))
    c.hole(('y', -4), -3, 5, 37, 42, depth_col=(48, 34, 30), frame=hx('e6d6b0'))
    c.gable(-6, -18, 8, -4, 46, 8, hx('8a4c34'), 'x', 1, 2)
    revolve(c, 30, 14, 2, [(0, 13), (22, 13), (22, 14), (24, 14), (24, 12)], B,
            colfn=banded([(1e9, B)], courses=4.0))
    st = []
    for i in range(0, 5):
        z = i*3; r = 12*math.cos(math.asin(min(.95, z/16)))
        st += [(z, r+.8), (z+2.8, r+.1)]
    st += [(15, 3.5), (17, 2)]
    revolve(c, 30, 14, 26, st, hx('9aa0a6'), colfn=banded([(1e9, hx('9aa0a6'))], courses=3.0), tol=1.2)
    for ang in (30, 60, 90, 120):
        px_, py_ = 30 + 13*math.cos(math.radians(ang)), 14 + 13*math.sin(math.radians(ang))
        sx, sy = c.P(px_, py_, 14)
        c.d.rectangle([round(sx)-1, round(sy)-6, round(sx)+1, round(sy)+1], fill=DARK + (255,))
    c.box(-40, 24, 2, 0, 38, 3, TRAV)
    water_poly(c, [(-36, 26), (-4, 26), (-4, 36), (-36, 36)], 3, hx('58b6d0'), n=40)
    colonnade_y(c, 38, -38, 0, 6, 2, 22, 1.6, MARB)
    c.box(-40, 36, 22, 2, 40, 25, TRAV)
    cypress(c, 38, 34, 22); cypress(c, 14, 36, 20); bush(c, 22, 32, 4)
    return finish(c)

@landmark
def insula():
    c = new(108, 154)
    ground_rect(c, -34, -26, 34, 26, hx('a8997a'))
    P = hx('e3c58e')
    c.box(-24, -18, 2, 18, 12, 66, P)
    for i in range(4):
        m = -24 + 42*(i+.5)/4
        c.hole(('y', 12), m-4.2, m+4.2, 2, 13, depth_col=(66, 40, 30), frame=hx('8a5a30'))
        awning(c, 12, m-5, m+5, 20, [RED, hx('d0a030')][i % 2], 3)
    for z in (22, 40, 58):
        c.box(-25, -19, z, 19, 13, z+1.6, hx('b88a5a'), edge=.7)
    for fl, z in enumerate((26, 44)):
        for i in range(6):
            m = -24 + 42*(i+.5)/6
            c.quad3([(m-2, 12, z), (m+2, 12, z), (m+2, 12, z+9), (m-2, 12, z+9)], hx('4a3228'), .5)
            c.line3((m, 12, z), (m, 12, z+9), shade(P, .7))
        if fl == 0:
            c.box(-24, 12, z-1, 18, 15, z, hx('7a5430'))
            for xx in range(-24, 19, 3):
                c.box(xx, 14.4, z, xx+.7, 15, z+3, DWOOD)
    for i in range(6):
        m = -24 + 42*(i+.5)/6
        c.quad3([(m-1.8, 12, 56), (m+1.8, 12, 56), (m+1.8, 12, 63), (m-1.8, 12, 63)], hx('4a3228'), .5)
    for yy in (-14, -4, 6):
        for z in (14, 30, 48):
            c.quad3([(18, yy-2, z), (18, yy+2, z), (18, yy+2, z+8), (18, yy-2, z+8)], hx('382620'), .5)
    c.gable(-24, -18, 18, 12, 66, 10, ROOFT, 'x', 3, 4)
    c.box(20, -10, 2, 34, 18, 26, hx('d8b480'), c.courses(4, 8, shade(hx('d8b480'), .85)))
    c.hole(('y', 18), 24, 31, 2, 12, depth_col=(66, 40, 30), frame=hx('8a5a30'))
    c.gable(20, -10, 34, 18, 26, 7, hx('a8502e'), 'y', 2, 3)
    for p in ((-28, 14), (-30, 20)):
        c.ell(*c.P(p[0], p[1], 4), 2.2, 3.2, hx('c8683c'), shade(hx('c8683c'), .6))
    return finish(c)

@landmark
def domus_villa():
    c = new(109, 142)
    ground_rect(c, -38, -38, 38, 38, hx('cdbf9f'), grass=hx('94b160'))
    W = hx('e8d2a8'); PL = hx('d9a49a')
    c.box(-34, -34, 2, 34, -16, 20, W, c.courses(5, 9, shade(W, .85)))
    c.gable(-34, -34, 34, -16, 20, 12, ROOFT, 'x', 2, 3)
    c.box(-34, -16, 2, -18, 28, 18, PL, c.courses(5, 9, shade(PL, .85)))
    c.gable(-34, -16, -18, 28, 18, 11, hx('b34a2c'), 'y', 2, 3)
    c.poly([c.P(-18, -16, 2), c.P(34, -16, 2), c.P(34, 34, 2), c.P(-18, 34, 2)], hx('d5c3a0'))
    water_poly(c, [(2, 2), (16, 2), (16, 14), (2, 14)], 2.6, hx('5db7d6'), n=18)
    c.box(1, 1, 2, 17, 2, 4, MARB); c.box(1, 14, 2, 17, 15, 4, MARB); c.box(1, 2, 2, 2, 14, 4, MARB); c.box(16, 2, 2, 17, 14, 4, MARB)
    c.box(8, 8, 4, 10, 10, 11, MARB); c.ell(*c.P(9, 9, 13), 2, 2.4, MARB, shade(MARB, .6))
    for yy in range(-8, 34, 9):
        c.column(34, yy, 2, 18, 1.6, hx('f0e6d0'))
    for xx in range(-10, 35, 9):
        c.column(xx, 34, 2, 18, 1.6, hx('f0e6d0'))
    c.box(33, -16, 18, 36, 36, 21, hx('dcc9a8'))
    c.quad3([(-18, 36.5, 21), (37, 36.5, 21), (37, 30, 26), (-18, 30, 26)], hx('b9502e'), .6)
    for p in ((-10, 20), (26, 26), (-12, 28)):
        bush(c, p[0], p[1], 3.6, DGRASS)
    cypress(c, -34, 32, 20); cypress(c, 36, -30, 22)
    return finish(c)

@landmark
def theatre():
    c = new(110, 136)
    ground_ell(c, 70, 50, hx('c8ba98'))
    a, b = 56, 44
    for i in range(9):
        k = 1 - i*.085; z = 28 - i*2.8
        pts = ring_pts(c, 0, -4, a*k, b*k, 180, 360, z, 3)
        c.poly(pts + [pts[0]], shade(hx('d9ccaa') if i % 2 == 0 else hx('cabc98'), 1.0 + .02*i))
        c.d.line([(round(p), round(q)) for p, q in pts], fill=shade(TRAV, .66) + (255,), width=1)
    c.poly(ring_pts(c, 0, -4, a*.28, b*.28, 180, 360, 10.8, 3), hx('b99468'))
    cx, cy = 0, -4
    rbox(c, cx, cy, -52, 52, 6, 22, 2, 34, hx('d4b890'))
    for k in range(9):
        m = -45 + k*11.2
        rhole(c, cx, cy, 22, m-3.2, m+3.2, 4, 17, depth=(60, 40, 34), frame=hx('8a6a48'))
        if k % 2 == 0: rhole(c, cx, cy, 22, m-3.2, m+3.2, 21, 29, depth=(60, 40, 34), frame=hx('8a6a48'))
    for k in range(10):
        m = -50 + k*11.2
        rbox(c, cx, cy, m-1.2, m+1.2, 22, 24, 2, 34, hx('ece0c4'))
    rbox(c, cx, cy, -54, 54, 6, 26, 34, 37, hx('c06a3f'), top=hx('d27a4a'))
    for k in range(7):
        m = -42 + k*14
        rbox(c, cx, cy, m-1, m+1, 24, 25, 37, 41, MARB)
    cypress(c, -64, 8, 20); cypress(c, 62, 10, 20)
    return finish(c)

@landmark
def circus_maximus():
    c = new(111, 118)
    a, b = 54, 30
    ground_ell(c, a+10, b+10, hx('c8ba98'))
    ell_wall(c, 0, 0, a-2, b-2, 0, 20, shade(TRAV, .8), t0=180, t1=360, inner=True, step=1)
    for i in range(5):
        k = 1 - .06*(i+1); z = 18 - i*3
        ell_fill(c, 0, 0, a*k, b*k, z, hx('d6c8a4') if i % 2 else hx('c6b48c'))
        ell_band(c, 0, 0, a*k, b*k, z, shade(TRAV, .65), 1, 0, 180)
    ell_fill(c, 0, 0, a*.7, b*.62, 3, hx('d9bf82'))
    for _ in range(160):
        t = c.rng.uniform(0, 360); rr = math.sqrt(c.rng.random()); x, y = epos(0, 0, a*.7*rr, b*.62*rr, t)
        c.px(*c.P(x, y, 3), shade(hx('d9bf82'), c.rng.choice([.85, 1.1])))
    # spina: long low barrier with obelisks, turning posts
    rbox(c, 0, 0, -30, 30, -2, 2, 3, 6, hx('d8cdb0'))
    for p in (-22, 0, 22):
        rbox(c, 0, 0, p-1.2, p+1.2, -1, 1, 6, 22 if p == 0 else 12, hx('c08a58'))
    for p in (-33, 33):
        rbox(c, 0, 0, p-1.5, p+1.5, -2, 2, 3, 10, hx('c9a05a'))
    # chariots (tiny coloured pairs)
    for p, qq, cc in ((-14, 10, RED), (-4, 12, hx('3b6fb0')), (8, 11, hx('4a9a4a')), (20, 9, hx('e0e0e0'))):
        rbox(c, 0, 0, p-1.5, p+1.5, qq-1, qq+1, 3, 6, cc, edge=.5)
    ell_wall(c, 0, 0, a, b, 0, 22, TRAV, step=1)
    ell_pilasters(c, 0, 0, a, b, 0, 20, 60, shade(TRAV, 1.12), 1.4)
    ell_arches(c, 0, 0, a, b, 2, 12, 60, dt_frac=.3, depth=(40, 28, 26))
    ell_arches(c, 0, 0, a, b, 13, 20, 60, dt_frac=.3, depth=(60, 44, 38))
    ell_band(c, 0, 0, a+.5, b+.5, 22, shade(TRAV, 1.2), 1)
    ell_band(c, 0, 0, a+.5, b+.5, 20, shade(TRAV, .7), 1)
    return finish(c)

def temple_front(c, x0, x1, y0, y1, z0, hcol, nfront, nside, h=30, stylobate=5, roof=ROOFT, colr=2.0, mat=MARB, ped=12):
    c.box(x0-4, y0-4, z0, x1+4, y1+4, z0+stylobate, shade(mat, .95), c.courses(2.5, 8, shade(mat, .8)))
    for i in range(3):
        c.box(x0+6+i*0, y1+4+i*1.6, z0, x1-6, y1+5.6+i*1.6, z0+stylobate-1.6*i-.6, shade(mat, 1.05))
    zt = z0 + stylobate
    c.box(x0+2, y0, zt, x1-2, y1-2, zt+h, hcol, c.courses(4, 8, shade(hcol, .8)))
    colonnade_y(c, y1, x0+1.5, x1-1.5, nfront, zt, zt+h, colr, mat)
    for k in range(1, nside):
        yy = y0 + (y1-y0)*(nside-1-k)/(nside-1) if False else y1 - (y1-y0)*k/nside
        c.column(x0+1.5, yy, zt, zt+h, colr, mat); c.column(x1-1.5, yy, zt, zt+h, colr, mat)
    c.box(x0-1, y0-1, zt+h, x1+1, y1+2, zt+h+4, mat, c.courses(2, 8, shade(mat, .8)))
    c.gable(x0-1, y0-1, x1+1, y1+2, zt+h+4, ped, roof, 'y', 1, 3, gcol=shade(mat, 1.02))

@landmark
def capitoline_temple():
    c = new(112, 140)
    ground_rect(c, -40, -38, 40, 42, hx('c9bc9c'))
    c.box(-34, -32, 2, 34, 36, 16, hx('cbb892'), c.courses(4, 9, shade(hx('cbb892'), .8)))
    for i in range(6):
        c.box(-9+i*0, 36+i*1.4, 2, 9, 37.4+i*1.4, 15 - i*2.4, shade(hx('d3c29c'), 1.05))
    temple_front(c, -28, 28, -28, 30, 16, hx('d9a78a'), 6, 6, h=30, stylobate=0, roof=hx('b8502e'), colr=2.3, mat=hx('efe3c8'), ped=13)
    # gilded acroterion + quadriga on the ridge, red-ochre painted pediment centre
    sx, sy = c.P(0, 30, 62); c.ell(sx, sy-2, 3, 3, GOLD, shade(GOLD, .6))
    cypress(c, -37, 40, 18); cypress(c, 37, 40, 18); bush(c, -30, 40, 4)
    return finish(c)

@landmark
def ostia_harbour():
    c = new(113, 138)
    water_poly(c, [(-44, -44), (44, -44), (44, 44), (-44, 44)], -2, hx('3f93b8'), n=140)
    # quays (L shape: back and right)
    c.box(-44, -44, -2, 44, -10, 4, hx('c9bb9b'), c.courses(3, 8))
    c.box(14, -10, -2, 44, 44, 4, hx('c9bb9b'), c.courses(3, 8))
    # warehouses (horrea) on the back quay
    H = hx('c98a5e')
    for k, x0 in enumerate((-40, -14)):
        c.box(x0, -40, 4, x0+22, -14, 24, H, c.courses(4, 8, shade(H, .8)))
        arcade_y(c, -14, x0+1, x0+21, 3, 4, 14, depth=(50, 34, 28), fill=.6)
        c.gable(x0, -40, x0+22, -14, 24, 8, ROOFT, 'x', 1, 3)
    c.box(14, -38, 4, 40, -14, 30, hx('dcc7a0'), c.courses(4, 8))
    c.gable(14, -38, 40, -14, 30, 8, hx('a8502e'), 'x', 1, 3)
    arcade_y(c, -14, 15, 39, 4, 4, 15, depth=(50, 34, 28), fill=.6)
    # treadwheel crane on the right quay
    c.box(30, 10, 4, 32, 12, 40, WOOD); c.box(24, 10.5, 36, 40, 11.5, 38, DWOOD)
    c.line3((25, 11, 37), (25, 11, 22), hx('d8cfa8'))
    c.box(23, 9, 16, 27, 13, 22, hx('8a5a30'))
    c.ell(*c.P(35, 11, 24), 5, 5, hx('a8845a'), DWOOD)
    # lighthouse stub on the right end
    revolve(c, 36, 34, 4, [(0, 5), (22, 3.5), (22, 4.5), (24, 4.5)], hx('e0d2b0'), colfn=banded([(1e9, hx('e0d2b0'))], courses=4))
    sx, sy = c.P(36, 34, 28); c.ell(sx, sy, 3, 1.6, hx('f6b02c'))
    # ships: merchantmen
    def ship(x, y, hull=hx('7a4a2a'), sail=hx('efe5c8')):
        pts = [c.P(x-10, y, 0), c.P(x+10, y, 0), c.P(x+14, y-3, 3), c.P(x-14, y-3, 3)]
        c.poly([c.P(x-12, y, 3), c.P(x+12, y, 3), c.P(x+8, y+3, -1), c.P(x-8, y+3, -1)], hull, shade(hull, .5))
        c.poly([c.P(x-12, y, 3), c.P(x+12, y, 3), c.P(x+12, y-1, 4.5), c.P(x-12, y-1, 4.5)], shade(hull, 1.3))
        c.box(x-.8, y-.8, 3, x+.8, y+.8, 30, DWOOD)
        c.quad3([(x-9, y, 14), (x+9, y, 14), (x+8, y, 28), (x-8, y, 28)], sail, .6)
        c.line3((x-9, y, 14), (x+9, y, 14), RED, 2)
    ship(-4, 14); ship(2, 34, hx('5a3a20'), hx('d8c8a0'))
    for xx in (-30, -20, 4):
        c.box(xx, -12, 4, xx+3, -9, 7, hx('8a6a40'))
    return finish(c)

@landmark
def city_gate_walls():
    c = new(114, 132)
    ground_rect(c, -46, -14, 46, 18, hx('b3a384'), grass=hx('8fae5a'))
    S = hx('c8b488')
    c.box(-46, -8, 2, 46, 8, 22, S, c.courses(4, 8, shade(S, .78)))
    merlons(c, -46, -8, -14, 8, 22, S, 'y', 8)
    merlons(c, 14, -8, 46, 8, 22, S, 'y', 8)
    c.box(44, -8, 22, 46, 8, 25, shade(S, 1.0))
    # gatehouse
    c.box(-14, -10, 2, 14, 10, 40, shade(S, 1.05), c.courses(4, 8, shade(S, .78)))
    c.hole(('y', 10), -6, 6, 2, 20, depth_col=(30, 22, 20), frame=hx('6a5a44'))
    c.quad3([(-5, 10.2, 2), (5, 10.2, 2), (5, 10.2, 19), (-5, 10.2, 19)], hx('4a3a2c'), 0)
    for xx in range(-5, 6, 2):
        c.line3((xx, 10.3, 3), (xx, 10.3, 20), hx('8a6a3a'))
    arcade_y(c, 10, -12, 12, 3, 26, 33, depth=(30, 22, 20), fill=.5) if False else None
    for xx in (-9, 9):
        c.hole(('y', 10), xx-2, xx+2, 28, 33, depth_col=(30, 22, 20))
    merlons(c, -14, -10, 14, 10, 40, S, 'y', 6)
    # flanking round towers with conical roofs
    for tx in (-22, 22):
        revolve(c, tx, 2, 2, [(0, 12), (46, 12), (46, 13.5), (49, 13.5), (49, 11)], S, colfn=banded([(1e9, S)], courses=4.0))
        revolve(c, tx, 2, 51, [(0, 12.5), (14, 0.5)], ROOFT, colfn=banded([(1e9, ROOFT)], courses=2.6), tol=.5)
        sx, sy = c.P(tx - 3, 2 + 12, 34); c.d.rectangle([round(sx)-1, round(sy)-3, round(sx)+1, round(sy)+2], fill=DARK + (255,))
    # banner above the gate
    c.box(-.6, 0, 40, .6, 1.2, 58, DWOOD)
    c.quad3([(0, .6, 57), (0, .6, 47), (8, .6, 45), (8, .6, 55)], RED, .5)
    cypress(c, -46, 14, 18); bush(c, 38, 14, 4)
    return finish(c)

@landmark
def castra():
    c = new(115, 136)
    ground_rect(c, -42, -42, 42, 42, hx('b39a68'), grass=hx('b6a26a'))
    def post_line(a, b, fixed, along, z=18):
        n = int(abs(b-a)/2.4)
        for i in range(n+1):
            p = a + (b-a)*i/n
            x, y = (p, fixed) if along == 'x' else (fixed, p)
            c.box(x-1.2, y-1.2, 2, x+1.2, y+1.2, z+(i % 2), WOOD if i % 2 else shade(WOOD, .9))
    c.box(-40, -42, 0, 40, -38, 4, hx('8c7448')); c.box(-42, -42, 0, -38, 40, 4, hx('8c7448'))
    post_line(-40, 40, -40, 'x'); post_line(-40, 40, -40, 'y')
    # barracks rows (contubernia) + principia
    for r in range(3):
        for k in range(2):
            x0 = -32 + r*0; y0 = -32 + k*16 + r*0
    for r in range(3):
        y0 = -30 + r*14
        c.box(-34, y0, 2, -8, y0+8, 10, hx('d6bf8e'), c.courses(4, 8, shade(hx('d6bf8e'), .85)))
        c.gable(-34, y0, -8, y0+8, 10, 5, hx('a8502e'), 'x', 1, 3)
    c.box(6, -26, 2, 32, -6, 16, hx('d8c7a0'), c.courses(4, 8, shade(hx('d8c7a0'), .85)))
    c.gable(6, -26, 32, -6, 16, 8, ROOFT, 'x', 1, 3)
    c.box(8, -4, 2, 12, 0, 40, DWOOD)
    c.quad3([(12, -3, 38), (12, -3, 28), (12, 4, 27), (12, 4, 37)], RED, .5)
    sx, sy = c.P(10, -2, 42); c.ell(sx, sy, 2.4, 2.4, GOLD, shade(GOLD, .6))
    # tents row
    for k in range(4):
        x = 2 + k*9
        c.pyramid(x, 12, 4, 2, 9, hx('e6dcc0'), 0, 0)
    # watchtowers at corners and front gate towers
    for (tx, ty) in ((-40, -40), (40, -40), (-40, 40)):
        c.box(tx-5, ty-5, 2, tx+5, ty+5, 32, hx('8a6a40'), c.courses(4, 5, shade(hx('8a6a40'), .7)))
        c.box(tx-6, ty-6, 32, tx+6, ty+6, 35, DWOOD)
        c.pyramid(tx, ty, 4.5, 35, 9, hx('a8502e'), 1, 2)
    # front right wall with gate (porta praetoria)
    post_line(-34, 6, 40, 'x') if False else None
    for tx in (-8, 8):
        c.box(tx-5, 36, 2, tx+5, 46, 34, hx('cbb98e'), c.courses(4, 8, shade(hx('cbb98e'), .78)))
        merlons(c, tx-5, 36, tx+5, 46, 34, hx('cbb98e'), 'y', 3, 2.4)
    c.hole(('y', 46), -3, 3, 2, 16, depth_col=(30, 22, 20), frame=hx('5a4a34')) if False else None
    c.box(-4, 36, 22, 4, 46, 28, hx('cbb98e'))
    post_line(-40, -13, 40, 'x') if False else None
    for i in range(0, 5):
        c.box(-34+i*4.4, 38, 2, -32+i*4.4, 40, 16+(i % 2), WOOD)
    for i in range(0, 5):
        c.box(18+i*4.4, 38, 2, 20+i*4.4, 40, 16+(i % 2), WOOD)
    return finish(c)

@landmark
def mausoleum():
    c = new(116, 150)
    ground_rect(c, -40, -40, 40, 40, hx('b7ae90'), grass=hx('8fae5a'))
    T = hx('d9cba6')
    revolve(c, 0, 0, 2, [(0, 33), (16, 33), (16, 31), (17, 31), (17, 25), (30, 25), (30, 23), (31, 23), (31, 15)], T,
            colfn=banded([(1e9, T)], courses=4.0))
    # earth-and-green mound with a bronze statue on top
    def mound(zz, phi, R, top):
        out = np.ones(zz.shape+(3,))*np.array(hx('5f8a3c'), float)
        out[zz < 4] = np.array(T, float)
        return out
    revolve(c, 0, 0, 33, [(0, 15), (6, 13), (12, 9), (17, 5)], hx('5f8a3c'), colfn=mound, top_col=hx('6a9a44'), tol=1.0)
    for ang in range(0, 360, 36):
        x = 25*math.cos(math.radians(ang)); y = 25*math.sin(math.radians(ang))
        cypress(c, x, y, 14, 2.4) if math.sin(math.radians(ang)) > -.2 else None
    c.box(-1.2, -1.2, 50, 1.2, 1.2, 58, hx('e6dcc0'))
    c.ell(*c.P(0, 0, 62), 2.4, 3.2, BRONZE, shade(BRONZE, .5))
    # entrance doorway and two bronze pillars
    c.hole(('y', 33) if False else ('y', 31), -3, 3, 2, 10, depth_col=(40, 30, 28))
    for p in (-9, 9):
        c.box(p-1, 33, 2, p+1, 35, 30, hx('b0803c'))
        c.ell(*c.P(p, 34, 32), 1.8, 1.4, GOLD)
    return finish(c)

@landmark
def carthage_cothon():
    c = new(117, 112)
    R = 44
    ground_ell(c, R*1.0+4, R*1.0+4, hx('c5b490'), grass=hx('b8a874'))
    # quay wall + circular water
    ell_wall(c, 0, 0, R-6, R-6, 0, 2.5, hx('a89873'), step=2)
    sea_ring(c, 0, 0, R-7, R-7, 2.5, hx('2f86ac'))
    # outer ring warehouses and quay
    for ang in range(0, 360, 20):
        x, y = epos(0, 0, R+0, R+0, ang)
    # island platform
    revolve(c, 0, 0, 2, [(0, 17), (4, 17), (4, 17.5), (6, 17.5)], hx('c7b794'), colfn=banded([(1e9, hx('c7b794'))], courses=3.0), top_col=hx('d6c8a4'))
    # radial ship sheds on the island (tile roofed small boxes)
    for k in range(12):
        ang = math.radians(k*30 + 15)
        x, y = 12.5*math.cos(ang), 12.5*math.sin(ang)
        if math.sin(ang) + math.cos(ang) < -1.2: continue
        c.box(x-2.6, y-2.6, 8, x+2.6, y+2.6, 12, hx('c9a070'), edge=.6)
        c.gable(x-2.6, y-2.6, x+2.6, y+2.6, 12, 3, ROOFT, 'x', 0.8, 1)
    # admiral's tower in the middle (round with dome)
    revolve(c, 0, 0, 8, [(0, 7), (22, 7), (22, 8.2), (24, 8.2), (24, 6)], hx('e0d3b2'), colfn=banded([(1e9, hx('e0d3b2'))], courses=4.0))
    revolve(c, 0, 0, 32, [(0, 7.2), (5, 5), (9, 2), (11, 0.6)], hx('b8502e'), colfn=banded([(1e9, hx('b8502e'))], courses=2.5), tol=.5)
    # ships in the ring: triremes
    def trireme(x, y):
        c.poly([c.P(x-9, y, 3), c.P(x+9, y, 3), c.P(x+6, y+2.5, 1), c.P(x-6, y+2.5, 1)], hx('6a3a22'), shade(hx('6a3a22'), .5))
        c.poly([c.P(x-9, y, 3), c.P(x+9, y, 3), c.P(x+9, y-1, 4.5), c.P(x-9, y-1, 4.5)], hx('b04a3a'))
        for xx in range(-7, 8, 3):
            c.line3((x+xx, y+1, 3), (x+xx+1, y+3.5, 0.5), hx('d8c8a0'))
        c.box(x-.5, y-.5, 3, x+.5, y+.5, 14, DWOOD)
        c.quad3([(x-5, y, 8), (x+5, y, 8), (x+4, y, 14), (x-4, y, 14)], hx('c24a3a'), .6)
    trireme(-2, 33); trireme(-34, 6) if False else None
    for k in (150, 210, 330):
        x, y = 28*math.cos(math.radians(k)), 28*math.sin(math.radians(k))
        trireme(x, y)
    # quay: ring of dockside sheds with red roofs along outer edge (back half)
    for k in range(0, 360, 24):
        ang = math.radians(k)
        x, y = (R+2)*math.cos(ang), (R+2)*math.sin(ang)
        if math.sin(ang) + math.cos(ang) > .7: continue
    # harbour mouth towers at the front
    for p in ((-10, 41), (10, 41)):
        c.box(p[0]-3, p[1]-3, 2, p[0]+3, p[1]+3, 20, hx('d8c8a0'), c.courses(4, 5))
        merlons(c, p[0]-3, p[1]-3, p[0]+3, p[1]+3, 20, hx('d8c8a0'), 'y', 2, 2, 2.5)
    # warehouses ring on the back and sides
    for (x0, y0) in ((-36, -42), (-20, -42), (-2, -42), (16, -42), (34, -34), (34, -14), (-42, -30), (-42, -12)):
        c.box(x0, y0, 2, x0+12, y0+8, 12, hx('d3b384'), c.courses(4, 7))
        c.gable(x0, y0, x0+12, y0+8, 12, 5, hx('a8502e'), 'x', 1, 2)
    return finish(c)

@landmark
def parthenon():
    c = new(118, 136)
    # Acropolis rock
    ground_rect(c, -42, -40, 42, 40, hx('9a8a6a'), grass=hx('b2a780'), thick=3)
    for _ in range(40):
        x = c.rng.uniform(-42, 42); sx, sy = c.P(x, 41, 0); c.px(sx, sy-c.rng.randint(0, 3), hx('7a6a50'))
    c.box(-42, 40, -12, 42, 42, 3, hx('8a7a5a'))
    c.box(-42, -40, -12, -40, 42, 3, hx('7d6e50')) if False else None
    temple_front(c, -22, 22, -34, 28, 3, hx('e6d4a8'), 8, 13, h=28, stylobate=5, roof=hx('c9a888'), colr=1.8, mat=hx('f3e7c6'), ped=10)
    olive = (c.P(32, 34)); bush(c, 32, 34, 4); bush(c, -34, 34, 4); cypress(c, 34, -30, 16)
    return finish(c)

@landmark
def library_alexandria():
    c = new(119, 140)
    ground_rect(c, -42, -38, 42, 40, hx('d9c796'))
    S = hx('ead9ae')
    c.box(-38, -34, 2, 38, -8, 30, S, c.courses(4, 9, shade(S, .85)))
    c.box(-14, -34, 30, 14, -8, 46, shade(S, 1.04), c.courses(4, 9, shade(S, .8)))
    for xx in (-8, 0, 8):
        c.hole(('y', -8), xx-2.2, xx+2.2, 33, 40, depth_col=(50, 40, 40), frame=hx('9c8a62'))
    c.gable(-14, -34, 14, -8, 46, 8, hx('c7864a'), 'x', 1, 3)
    c.gable(-38, -34, -14, -8, 30, 6, hx('c7864a'), 'x', 1, 3) if False else None
    # blue-gold frieze
    c.quad3([(-38, -7.9, 24), (38, -7.9, 24), (38, -7.9, 28), (-38, -7.9, 28)], hx('2f6fa8'), .5)
    for xx in range(-36, 37, 4):
        c.line3((xx, -7.8, 26), (xx+2, -7.8, 26), GOLD)
    colonnade_y(c, 4, -36, 36, 10, 2, 28, 1.9, hx('f1e6c8'))
    for xx in (-36, 36):
        for yy in (-6, -14):
            pass
    c.box(-39, -10, 28, 39, 7, 31, hx('e2d1a6'))
    c.quad3([(-39, 8, 31), (39, 8, 31), (39, 8, 28), (-39, 8, 28)], hx('d4c090'), .5)
    # forecourt with palms, obelisk, and scroll-like roundel emblem
    c.box(20, 20, 2, 24, 24, 4, hx('c9b88c')); c.box(21.2, 21.2, 4, 22.8, 22.8, 30, hx('c09a64'))
    c.pyramid(22, 22, 1.2, 30, 5, GOLD, 0, 0)
    for p in ((-34, 24), (-18, 30), (34, 32), (6, 34)):
        palm(c, p[0], p[1], 26)
    return finish(c)

@landmark
def jerusalem_temple():
    c = new(120, 142)
    ground_rect(c, -42, -42, 42, 42, hx('d6c9a6'))
    L = hx('e2d2a8')
    c.box(-40, -40, 2, 40, 40, 14, L, c.courses(5, 14, shade(L, .75)))
    for k in range(7):
        c.box(-8, 40+k*1.2, 2, 8, 41.2+k*1.2, 13-k*1.8, shade(L, 1.05))
    c.box(-34, -34, 14, 34, 34, 24, shade(L, 1.05), c.courses(4, 12, shade(L, .78)))
    # royal stoa colonnade on the front-left and right walls
    colonnade_y(c, 34, -32, 32, 12, 24, 36, 1.5, hx('f1e6c8'))
    colonnade_x(c, 34, -32, 32, 12, 24, 36, 1.5, hx('f1e6c8'))
    c.box(-34, 33, 36, 35, 36, 38, hx('d2b078')); c.quad3([(-36, 37, 38), (36, 37, 38), (36, 33, 42), (-36, 33, 42)], hx('b9733c'), .6) if False else None
    # inner court + sanctuary
    c.box(-22, -26, 24, 22, 20, 34, shade(L, 1.08), c.courses(4, 10, shade(L, .8)))
    for k in range(4):
        c.box(-6, 20+k*1.2, 24, 6, 21.2+k*1.2, 33-k*2.2, shade(L, 1.05))
    # sanctuary: white body, golden facade wider than the body
    c.box(-14, -24, 34, 14, 10, 62, hx('f3ecd8'), c.courses(4, 9, shade(hx('f3ecd8'), .85)))
    c.box(-18, 10, 34, 18, 14, 66, hx('e8c24a'), edge=.7)
    for xx in (-15, 15):
        c.quad3([(xx-2, 14.1, 38), (xx+2, 14.1, 38), (xx+2, 14.1, 56), (xx-2, 14.1, 56)], hx('c89a2a'), .5)
    c.hole(('y', 14), -4, 4, 34, 50, depth_col=(70, 40, 20), frame=hx('9a6a20'))
    for xx in (-6, -2, 2, 6):
        pass
    c.box(-19, 9, 66, 19, 15, 69, hx('f0d060'))
    for xx in range(-17, 18, 3):
        c.box(xx-.2, 14.4, 69, xx+.2, 14.8, 73, hx('c8c0a8'))
    c.box(-14, -24, 62, 14, 10, 64, hx('f0d060'))
    # altar with smoke at the front court
    c.box(-4, 26, 24, 4, 32, 28, hx('b8a888'))
    c.smoke(*c.P(0, 29, 30), 4, (200, 196, 190))
    cypress(c, -38, 38, 20); palm(c, 38, 38, 22) if False else None
    return finish(c)

@landmark
def gallic_oppidum():
    c = new(121, 134)
    ground_rect(c, -42, -42, 42, 42, hx('8a6a40'), grass=hx('7a9a48'))
    # earth rampart ring + palisade
    def posts(a, b, fixed, along, z=22):
        n = int(abs(b-a)/2.2)
        for i in range(n+1):
            p = a + (b-a)*i/n
            x, y = (p, fixed) if along == 'x' else (fixed, p)
            c.box(x-1.1, y-1.1, 2, x+1.1, y+1.1, z+(i*7 % 5), WOOD if i % 2 else shade(WOOD, .85))
            sx, sy = c.P(x, y, z+(i*7 % 5)); c.poly([(sx-1.6, sy+.5), (sx+1.6, sy+.5), (sx, sy-3)], shade(WOOD, 1.2))
    posts(-40, 40, -40, 'x'); posts(-40, 40, -40, 'y')
    # round thatched huts
    def hut(x, y, R=7, wall=8, roof=14):
        revolve(c, x, y, 2, [(0, R), (wall, R)], hx('b99a68'), colfn=banded([(1e9, hx('b99a68'))], courses=1.8))
        revolve(c, x, y, 2+wall, [(0, R+1.4), (roof, .5)], hx('d3b45c'), colfn=banded([(1e9, hx('d3b45c'))], courses=2.4), tol=.5)
        c.ell(*c.P(x-R*.4, y+R, 4), 1.6, 2.4, DARK)
    hut(-22, -20); hut(2, -26, 6, 7, 12); hut(24, -14); hut(-26, 4, 6, 7, 12); hut(-2, -4, 10, 9, 20)
    hut(24, 12, 6, 7, 12); hut(-14, 24, 7, 8, 13)
    # watchtower at the gate + gate posts
    c.box(-6, 34, 2, 6, 44, 6, hx('7a5a34'))
    for xx in (-8, 8):
        c.box(xx-2.5, 34, 2, xx+2.5, 40, 40, hx('7a5430'), c.courses(3, 5, shade(hx('7a5430'), .7)))
        c.box(xx-4, 32, 40, xx+4, 42, 43, DWOOD)
        c.pyramid(xx, 37, 5, 43, 9, hx('d3b45c'), 1, 1)
    c.box(-8, 34, 30, 8, 40, 34, hx('6a4828'))
    posts(-40, -12, 40, 'x', 18); posts(14, 40, 40, 'x', 18)
    posts(-40, 40, 40, 'y', 18)
    # carnyx standard with a boar
    c.box(-1.4+10, 6, 2, 10+0, 7, 36, DWOOD) if False else None
    c.box(12, 0, 2, 13, 1, 38, DWOOD); c.quad3([(13, .2, 36), (13, .2, 28), (13, 7, 27), (13, 7, 35)], hx('3b6fb0'), .5)
    return finish(c)

@landmark
def egyptian_pyramids():
    c = new(122, 138)
    SD = hx('dcc48c')
    ground_rect(c, -44, -44, 44, 44, hx('b89a5a'), grass=SD)
    for i in range(14):
        x = c.rng.uniform(-40, 30); y = c.rng.uniform(-40, 40)
        sx, sy = c.P(x, y, 2); c.d.line([(round(sx), round(sy)), (round(sx)+8, round(sy)-1)], fill=shade(SD, .9) + (255,))
    PY = hx('e6d09a')
    def pyr(x, y, r, h):
        c.pyramid(x, y, r, 2, h, PY, 6, 0)
        c.box(x-r*.1, y+r, 2, x+r*.1, y+r+.3, 6, DARK) if False else None
    pyr(-30, -12, 15, 46); pyr(2, -32, 12, 36); pyr(28, 2, 7, 21)
    # sphinx (front-left): lion body along y, head to the front
    LN = hx('d4b070')
    c.box(-36, 10, 2, -26, 28, 9, LN, c.courses(4, 7, shade(LN, .8)))
    c.box(-35, 28, 2, -27, 38, 5, shade(LN, .95))
    c.box(-33, 24, 8, -27, 32, 16, shade(LN, 1.05))
    c.box(-34, 30, 12, -26, 35, 22, shade(LN, 1.08))  # head
    c.box(-35, 29, 10, -25, 33, 24, hx('3b6fb0'), edge=.6) if False else None
    for k in range(5):
        c.box(-35.5, 30, 14+k*1.6, -24.5, 33, 15.2+k*1.6, hx('c8963c') if k % 2 else hx('3b7fb8'), edge=.8)
    c.box(-31.8, 35, 14, -28.2, 35.8, 19, hx('e8c08c'), edge=.7)
    palm(c, 30, 32, 26); palm(c, 36, 24, 22); palm(c, -38, -36, 24); bush(c, 12, 36, 4, hx('7a9a48'))
    return finish(c)

def fit(im, maxw=320, maxh=360):
    """Scale down (never up) so the opaque part is at most maxw wide; centre it, bottom at 378."""
    a = im.split()[3].point(lambda v: 255 if v > 60 else 0)
    x0, y0, x1, y1 = a.getbbox()
    k = min(1.0, maxw / (x1 - x0), maxh / (y1 - y0))
    if k >= 0.999 and (x1 - x0) <= maxw:
        return im
    im2 = im.resize((round(384*k), round(384*k)), Image.LANCZOS)
    out = Image.new('RGBA', (384, 384), (0, 0, 0, 0))
    bx0, bx1, by1 = x0*k, x1*k, y1*k
    out.paste(im2, (round(192 - (bx0+bx1)/2), round(min(378, 378) - by1)), im2)
    return out

def main(argv):
    out = pathlib.Path(argv[1]); out.mkdir(parents=True, exist_ok=True)
    ids = argv[2:] or list(REG)
    for i in ids:
        im = fit(REG[i]())
        save_webp(im, out / f"{i}.webp", 82)
        print(i, (out / f"{i}.webp").stat().st_size)

if __name__ == '__main__':
    main(sys.argv)
