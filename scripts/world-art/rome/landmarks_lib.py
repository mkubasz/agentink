"""Helpers for the landmark sprites (192x192 native, saved 2x = 384x384). Original code, part of AgentInk.

Same 2:1 isometric projection and top-left light as lib.Canvas; adds per-pixel lit solids of revolution,
elliptical walls with arcades, water, terrain and trees. Python + Pillow + numpy only."""
import math, pathlib, sys
import numpy as np
from PIL import Image, ImageDraw
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from lib import *  # noqa: F401,F403

W = 192
OX, OY = 96, 142

# light: toward the sun, in world axes (x right-down, y left-down, z up). Left face (+y) lit, right face (+x) shaded.
LIGHT = np.array([0.30, 0.55, 0.78])
LIGHT = LIGHT / np.linalg.norm(LIGHT)

def new(seed, oy=OY):
    return Canvas(W, W, OX, oy, 2, seed)

def lit(d):
    """Lambert-ish brightness factor from n.L (matches Canvas.box faces: .98 left, .70 right, 1.14 top)."""
    return np.clip(0.36 + 1.12 * np.clip(d, 0, 1), 0.45, 1.3)

def blend(c, arr, mask):
    """Composite an (H,W,3) float array under mask onto the canvas image."""
    rgba = np.zeros((c.h, c.w, 4), np.uint8)
    rgba[..., :3] = np.clip(arr, 0, 255).astype(np.uint8)
    rgba[..., 3] = (mask * 255).astype(np.uint8)
    c.img = Image.alpha_composite(c.img, Image.fromarray(rgba, 'RGBA'))
    c.d = ImageDraw.Draw(c.img)

def grid(c):
    ys, xs = np.mgrid[0:c.h, 0:c.w]
    return xs.astype(float) + .5 - c.ox, ys.astype(float) + .5 - c.oy   # u, v relative to ground origin

def revolve(c, cx, cy, z0, prof, col, colfn=None, top_col=None, tol=1.1, ao=True, dz=.5):
    """Solid of revolution around the vertical axis at world (cx,cy), standing on z0.
    prof = [(z, r), ...] relative to z0 (np.interp; repeat z for steps). Lit per pixel."""
    u, v = grid(c)
    su, sv = c.P(cx, cy, 0)[0] - c.ox, c.P(cx, cy, 0)[1] - c.oy
    zs = np.array([p[0] for p in prof], float); rs = np.array([p[1] for p in prof], float)
    ztop = zs.max()
    best = np.full(u.shape, -1.0); found = np.zeros(u.shape, bool)
    HZ = np.zeros(u.shape); R = np.zeros(u.shape); DX = np.zeros(u.shape); DY = np.zeros(u.shape)
    z = ztop
    while z >= 0:
        p = float(np.interp(z, zs, rs))
        # ground z-level: world z = z0+z ; s = 2(v + zworld) where v measured from ground origin
        s = 2 * (v - sv + z0 + z)
        x = (s + (u - su)) / 2; y = (s - (u - su)) / 2
        r = np.hypot(x, y)
        hit = (~found) & (r <= p)
        HZ[hit] = z; R[hit] = r[hit]; DX[hit] = x[hit]; DY[hit] = y[hit]; found |= hit
        z -= dz
    if not found.any():
        return
    # profile slope for the side normal
    zz = HZ
    pz = np.interp(zz, zs, rs); pz2 = np.interp(zz + 1.0, zs, rs); pz1 = np.interp(zz - 1.0, zs, rs)
    slope = (pz2 - pz1) / 2.0
    safe = np.maximum(R, 1e-3)
    nx = DX / safe; ny = DY / safe; nz = -slope
    top = (R < pz - tol)
    nx = np.where(top, 0, nx); ny = np.where(top, 0, ny); nz = np.where(top, 1, nz)
    nn = np.sqrt(nx**2 + ny**2 + nz**2); nx, ny, nz = nx/nn, ny/nn, nz/nn
    f = lit(nx*LIGHT[0] + ny*LIGHT[1] + nz*LIGHT[2])
    phi = np.arctan2(DY, DX)
    if colfn is not None:
        base = colfn(zz, phi, R, top)
    else:
        base = np.ones(u.shape + (3,)) * np.array(col, float)
    if top_col is not None:
        base = np.where(top[..., None], np.array(top_col, float), base)
    if ao:
        f = f * (0.82 + 0.18 * np.clip(zz / 6.0, 0, 1))
    arr = base * f[..., None]
    arr = np.where(f[..., None] > 1.0, arr + (f[..., None] - 1.0) * 40, arr)
    blend(c, arr, found)

def banded(cols_by_z, courses=0.0, ribs=0, rib_amt=.16, speck=0.0):
    """Colour function: cols_by_z = [(z_upto, colour), ...]; optional course lines and radial ribs."""
    def fn(zz, phi, R, top):
        out = np.zeros(zz.shape + (3,))
        prev = -1e9
        for zt, col in cols_by_z:
            m = (zz >= prev) & (zz < zt) if zt < 1e8 else (zz >= prev)
            out[m] = col; prev = zt
        out[zz >= prev] = cols_by_z[-1][1]
        if courses:
            k = (zz / courses) % 1.0
            out = out * np.where(k < .14, .78, 1.0)[..., None]
        if ribs:
            k = np.abs(np.sin(phi * ribs / 2))
            out = out * (1 - rib_amt * (k < .12))[..., None]
        return out
    return fn

S2 = math.sqrt(.5)

def epos(cx, cy, a, b, t):
    """World point on an ellipse whose long axis a runs along the screen's horizontal (rotated 45 deg)."""
    r = math.radians(t); ca, sb = a*math.cos(r), b*math.sin(r)
    return (cx + (ca + sb)*S2, cy + (-ca + sb)*S2)

def enrm(a, b, t):
    """Outward unit normal (world x,y) at parameter t."""
    r = math.radians(t); na, nb = math.cos(r)/a, math.sin(r)/b
    nx, ny = (na + nb)*S2, (-na + nb)*S2; l = math.hypot(nx, ny)
    return nx/l, ny/l

def ring_pts(c, cx, cy, a, b, t0, t1, z, step=2):
    t = t0; out = []
    while t <= t1 + 1e-9:
        out.append(c.P(*epos(cx, cy, a, b, t), z)); t += step
    return out

def drum_ring(c, cx, cy, R, z, col, w=1):
    pts = ring_pts(c, cx, cy, R, R, 0, 180, z, 3)
    c.d.line([(round(p), round(q)) for p, q in pts], fill=col + (255,), width=w)

def ell_wall(c, cx, cy, a, b, z0, z1, col, t0=0, t1=180, hfun=None, tex=None, inner=False, step=1.0):
    """Vertical wall on a (rotated) ellipse between parameter angles. inner=True draws the inside face of the
    far half (t in 180..360). hfun(t)->wall top z; tex(t, z0, zt)->colour or None."""
    t = t0
    while t < t1:
        tm = t + step/2
        nx, ny = enrm(a, b, tm)
        if inner: nx, ny = -nx, -ny
        f = float(lit(nx*LIGHT[0] + ny*LIGHT[1]))
        zt = hfun(tm) if hfun else z1
        base = (tex(tm, z0, zt) if tex else None) or col
        fc = tuple(max(0, min(255, int(v*f + ((f-1)*40 if f > 1 else 0)))) for v in base)
        pa = epos(cx, cy, a, b, t); pb = epos(cx, cy, a, b, t + step)
        c.poly([c.P(*pa, z0), c.P(*pb, z0), c.P(*pb, zt), c.P(*pa, zt)], fc)
        t += step

def ell_arches(c, cx, cy, a, b, z0, z1, n, depth=(46, 32, 30), dt_frac=.34, zs_frac=.55, hfun=None,
               t_from=0, t_to=180, glow=None, offset=0.0, frame=None):
    """n arched openings around the ellipse (evenly spaced in t); only those on the viewer-facing half are drawn."""
    for k in range(n):
        tt = (360.0 * (k + .5) / n + offset) % 360
        if not (t_from + 4 < tt < t_to - 4): continue
        if hfun and z1 > hfun(tt) - 2: continue
        dt = 360.0 / n * dt_frac
        zs = z0 + (z1 - z0) * zs_frac
        pts = [(tt - dt, z0), (tt + dt, z0)]
        for i in range(0, 11):
            u_ = math.pi * i / 10
            pts.append((tt + dt*math.cos(u_), zs + (z1 - zs)*math.sin(u_)))
        scr = [c.P(*epos(cx, cy, a, b, q), z) for q, z in pts]
        c.poly(scr, depth, frame)
        if glow:
            c.poly([c.P(*epos(cx, cy, a, b, q), z) for q, z in
                    [(tt - dt*.7, z0), (tt + dt*.7, z0), (tt + dt*.7, z0 + (zs - z0)*.4), (tt - dt*.7, z0 + (zs - z0)*.4)]], glow)

def ell_pilasters(c, cx, cy, a, b, z0, z1, n, col, w=1.6, offset=0.0, hfun=None, t_from=0, t_to=180):
    """Vertical piers (half columns) between arches: lit strips at the arch boundaries."""
    for k in range(n):
        tt = (360.0 * k / n + offset) % 360
        if not (t_from + 2 < tt < t_to - 2): continue
        zt = hfun(tt) if hfun else z1
        nx, ny = enrm(a, b, tt)
        f = float(lit(nx*LIGHT[0] + ny*LIGHT[1]))
        fc = tuple(max(0, min(255, int(v*f*1.05 + ((f-1)*40 if f > 1 else 0)))) for v in col)
        pa = epos(cx, cy, a, b, tt - w); pb = epos(cx, cy, a, b, tt + w)
        c.poly([c.P(*pa, z0), c.P(*pb, z0), c.P(*pb, min(z1, zt)), c.P(*pa, min(z1, zt))], fc)

def ell_fill(c, cx, cy, a, b, z, col, edge=None):
    c.poly(ring_pts(c, cx, cy, a, b, 0, 360, z, 3), col, edge)

def ell_band(c, cx, cy, a, b, z, col, w=1, t0=0, t1=180):
    pts = ring_pts(c, cx, cy, a, b, t0, t1, z, 3)
    c.d.line([(round(p), round(q)) for p, q in pts], fill=col + (255,), width=w)

# --- ground, water, plants ------------------------------------------------
def ground(c, r, col=TRAV, shadow=True, curb=True, grass=None, a=None, b=None):
    """Diamond footprint (half-extent r in world units) with a soft shadow falling to the lower right."""
    if shadow:
        sh = Image.new('RGBA', c.img.size, (0, 0, 0, 0)); d = ImageDraw.Draw(sh)
        for i, al in enumerate((14, 18, 22)):
            k = 1 - i*.1
            d.polygon([c.P(-r*k+6, -r*k+6, 0), c.P(r*k+9, -r*k+3, 0), c.P(r*k+8, r*k+8, 0), c.P(-r*k+3, r*k+9, 0)], fill=(40, 28, 40, al))
        from PIL import ImageFilter
        sh = sh.filter(ImageFilter.GaussianBlur(3.2))
        c.img = Image.alpha_composite(sh, c.img); c.d = ImageDraw.Draw(c.img)
    if grass:
        c.poly([c.P(-r, -r), c.P(r, -r), c.P(r, r), c.P(-r, r)], shade(grass, .92))
        for _ in range(int(r*r*.22)):
            x = c.rng.uniform(-r, r); y = c.rng.uniform(-r, r)
            sx, sy = c.P(x, y); c.px(sx, sy, shade(grass, c.rng.choice([.8, 1.1, 1.18])))
    pts = [c.P(-r, -r), c.P(r, -r), c.P(r, r), c.P(-r, r)]
    if curb:
        # slab with a visible lip on the two front faces
        c.box(-r, -r, -1, r, r, 1.5, col, edge=.7)
        c.poly([c.P(-r+1, -r+1, 1.5), c.P(r-1, -r+1, 1.5), c.P(r-1, r-1, 1.5), c.P(-r+1, r-1, 1.5)], shade(col, 1.0))
    else:
        c.poly(pts, shade(col, .95))
    for _ in range(int(r*r*.16)):
        x = c.rng.uniform(-r*.95, r*.95); y = c.rng.uniform(-r*.95, r*.95)
        sx, sy = c.P(x, y, 1.5); c.px(sx, sy, shade(col, c.rng.choice([.84, .9, 1.1])))

def water_poly(c, pts_world, z=0, base=WATER, n=60, foam=True):
    pts = [c.P(x, y, z) for x, y in pts_world]
    c.poly(pts, base)
    xs = [p[0] for p in pts]; ys = [p[1] for p in pts]
    img = Image.new('L', c.img.size, 0); ImageDraw.Draw(img).polygon([(round(a), round(b)) for a, b in pts], fill=255)
    m = img.load()
    for _ in range(n):
        x = c.rng.uniform(min(xs), max(xs)); y = c.rng.uniform(min(ys), max(ys))
        if 0 <= int(x) < c.w-4 and 0 <= int(y) < c.h and m[int(x), int(y)] and m[int(x)+3, int(y)]:
            col = shade(base, c.rng.choice([1.22, 1.35, .86]))
            c.d.line([(round(x), round(y)), (round(x)+c.rng.randint(2, 4), round(y))], fill=col + (255,))

def sea_ring(c, cx, cy, a, b, z, base=WATER, n=80):
    pts = ring_pts(c, cx, cy, a, b, 0, 360, z, 4)
    c.poly(pts, base)
    img = Image.new('L', c.img.size, 0); ImageDraw.Draw(img).polygon([(round(p), round(q)) for p, q in pts], fill=255)
    m = img.load()
    xs = [p[0] for p in pts]; ys = [p[1] for p in pts]
    for _ in range(n):
        x = c.rng.uniform(min(xs), max(xs)); y = c.rng.uniform(min(ys), max(ys))
        if m[int(x), int(y)] and m[min(c.w-1, int(x)+3), int(y)]:
            c.d.line([(round(x), round(y)), (round(x)+c.rng.randint(2, 4), round(y))], fill=shade(base, c.rng.choice([1.3, 1.2, .85])) + (255,))

def cypress(c, x, y, h=22, w=3.2, col=CYP):
    sx, sy = c.P(x, y, 0)
    c.ell(sx+2, sy+1, w*1.5, w*.6, (40, 40, 40))
    c.d.rectangle([round(sx)-1, round(sy)-3, round(sx), round(sy)], fill=DWOOD + (255,))
    for i in range(int(h)):
        t = i / h
        ww = w * (math.sin(math.pi * min(1, .25 + t*.85)) ** .8) + .6
        yy = sy - 3 - i
        c.d.line([(round(sx - ww), round(yy)), (round(sx + ww), round(yy))], fill=shade(col, 1.2 - .5*(1-t)*0 - .25*(.5-abs(.5 - t))) + (255,))
    for i in range(int(h)):
        t = i / h
        ww = w * (math.sin(math.pi * min(1, .25 + t*.85)) ** .8) + .6
        yy = sy - 3 - i
        c.d.line([(round(sx + ww*.35), round(yy)), (round(sx + ww), round(yy))], fill=shade(col, .72, 1) + (255,))

def pine(c, x, y, h=24, r=9):
    sx, sy = c.P(x, y, 0)
    c.ell(sx+3, sy+1, r, r*.35, (40, 40, 40))
    c.d.rectangle([round(sx)-1, round(sy)-h//2, round(sx), round(sy)], fill=DWOOD + (255,))
    c.blob(sx, sy - h, r, shade(PINE, .55, 1), PINE, shade(PINE, 1.35), .6)

def bush(c, x, y, r=5, col=OLIVE):
    sx, sy = c.P(x, y, 0)
    c.blob(sx, sy - r*.6, r, shade(col, .6, 1), col, shade(col, 1.25), .5)

def palm(c, x, y, h=24):
    sx, sy = c.P(x, y, 0)
    for i in range(h):
        c.d.point((round(sx + i*.07), round(sy - i)), fill=hx('8a6a3a') + (255,))
    tx, ty = sx + h*.07, sy - h
    for ang in (-2.6, -2.0, -1.2, -.5, .1, .8, 1.5):
        ex = tx + math.cos(ang) * 10; ey = ty + 5 - abs(math.sin(ang)) * 3 - (ang < -1.5 and 1 or 0)
        c.d.line([(round(tx), round(ty)), (round(tx + (ex-tx)*.5), round(ty - 3)), (round(ex), round(ey))], fill=hx('4a8a3a') + (255,), width=1)
        c.d.line([(round(tx), round(ty) - 1), (round(ex), round(ey) - 1)], fill=hx('6aa84a') + (255,))

# --- composite architectural helpers ----------------------------------------
def colonnade_y(c, y, x0, x1, n, z0, z1, r=2.0, col=MARBLE):
    for i in range(n):
        x = x0 + (x1 - x0) * i / max(1, n-1)
        c.column(x, y, z0, z1, r, col)

def colonnade_x(c, x, y0, y1, n, z0, z1, r=2.0, col=MARBLE):
    for i in range(n):
        y = y0 + (y1 - y0) * i / max(1, n-1)
        c.column(x, y, z0, z1, r, col)

def arcade_y(c, y, x0, x1, n, zb, zs, depth=(46, 32, 30), frame=None, fill=0.72, glow=None):
    """n arched openings on the +y face between x0..x1 (equal pitch)."""
    pitch = (x1 - x0) / n; w = pitch * fill
    for i in range(n):
        m = x0 + pitch * (i + .5)
        c.hole(('y', y), m - w/2, m + w/2, zb, zs, depth_col=depth, frame=frame, glow=glow)

def arcade_x(c, x, y0, y1, n, zb, zs, depth=(36, 26, 26), frame=None, fill=0.72):
    pitch = (y1 - y0) / n; w = pitch * fill
    for i in range(n):
        m = y0 + pitch * (i + .5)
        c.hole(('x', x), m - w/2, m + w/2, zb, zs, depth_col=depth, frame=frame)

def tile_roof_texture(c, pts_screen, col):
    pass

def finish(c, grain=5, outline=True):
    return c.finish(grain=grain, outline=outline)

def ground_ell(c, a, b, col=TRAV, shadow=True, grass=None, thick=2.0):
    """Elliptical footprint plate (long axis horizontal on screen) with soft shadow to the lower right."""
    from PIL import ImageFilter
    if shadow:
        sh = Image.new('RGBA', c.img.size, (0, 0, 0, 0)); d = ImageDraw.Draw(sh)
        for i, al in enumerate((14, 18, 24)):
            k = 1 - i*.08
            d.polygon([(p+9, q+4) for p, q in ring_pts(c, 0, 0, a*k+2, b*k+2, 0, 360, 0, 4)], fill=(40, 28, 40, al))
        sh = sh.filter(ImageFilter.GaussianBlur(3.4))
        c.img = Image.alpha_composite(sh, c.img); c.d = ImageDraw.Draw(c.img)
    # side wall of the plate (front half)
    ell_wall(c, 0, 0, a, b, -1, thick, shade(col, .8), step=2)
    base = grass or col
    ell_fill(c, 0, 0, a, b, thick, shade(base, 1.0))
    for _ in range(int(a*b*.07)):
        t = c.rng.uniform(0, 360); rr = math.sqrt(c.rng.random())
        x, y = epos(0, 0, a*rr, b*rr, t); sx, sy = c.P(x, y, thick)
        c.px(sx, sy, shade(base, c.rng.choice([.84, .9, 1.1, 1.18])))

def rw(cx, cy, p, q):
    """Screen-aligned ('frontal') frame: p runs along the screen horizontal, q towards the viewer."""
    return (cx + (p + q)*S2, cy + (-p + q)*S2)

def rbox(c, cx, cy, p0, p1, q0, q1, z0, z1, col, top=None, edge=.6):
    """Box in the frontal frame: only the front face (+q, lit) and the top are visible."""
    f = lambda p, q, z: (*rw(cx, cy, p, q), z)
    c.quad3([f(p0, q1, z0), f(p1, q1, z0), f(p1, q1, z1), f(p0, q1, z1)], shade(col, 1.0), edge)
    c.quad3([f(p0, q0, z1), f(p1, q0, z1), f(p1, q1, z1), f(p0, q1, z1)], top or shade(col, 1.14), edge)

def rhole(c, cx, cy, q, p0, p1, zb, zs, depth=(40, 28, 26), frame=None):
    r = (p1 - p0)/2; mid = (p0 + p1)/2
    pts = [(p0, zb), (p1, zb)] + [(mid + r*math.cos(math.pi*i/12), zs + r*math.sin(math.pi*i/12)) for i in range(13)]
    c.poly([c.P(*rw(cx, cy, p, q), z) for p, z in pts], depth, frame)

def rcol(c, cx, cy, p, q, z0, z1, r=2.0, col=MARBLE, **k):
    c.column(*rw(cx, cy, p, q), z0, z1, r, col, **k)

def ground_rect(c, x0, y0, x1, y1, col=TRAV, grass=None, shadow=True, thick=2):
    from PIL import ImageFilter
    if shadow:
        sh = Image.new('RGBA', c.img.size, (0, 0, 0, 0)); d = ImageDraw.Draw(sh)
        for i, al in enumerate((14, 18, 24)):
            k = i*1.2
            d.polygon([c.P(x0+8-k, y0+8-k), c.P(x1+10+k, y0+4-k), c.P(x1+9+k, y1+9+k), c.P(x0+4-k, y1+10+k)], fill=(40, 28, 40, al))
        sh = sh.filter(ImageFilter.GaussianBlur(3.2))
        c.img = Image.alpha_composite(sh, c.img); c.d = ImageDraw.Draw(c.img)
    base = grass or col
    c.box(x0, y0, -1, x1, y1, thick, col, edge=.7)
    c.poly([c.P(x0+1, y0+1, thick), c.P(x1-1, y0+1, thick), c.P(x1-1, y1-1, thick), c.P(x0+1, y1-1, thick)], shade(base, 1.0))
    for _ in range(int((x1-x0)*(y1-y0)*.12)):
        x = c.rng.uniform(x0+2, x1-2); y = c.rng.uniform(y0+2, y1-2)
        c.px(*c.P(x, y, thick), shade(base, c.rng.choice([.84, .9, 1.1, 1.18])))

def merlons(c, x0, y0, x1, y1, z, col, side='y', n=None, w=2.2, h=3):
    if side == 'y':
        n = n or int((x1-x0)/4)
        for i in range(n):
            x = x0 + (x1-x0)*(i+.5)/n
            c.box(x-w/2, y1-2.4, z, x+w/2, y1, z+h, col, edge=.7)
    else:
        n = n or int((y1-y0)/4)
        for i in range(n):
            y = y0 + (y1-y0)*(i+.5)/n
            c.box(x1-2.4, y-w/2, z, x1, y+w/2, z+h, col, edge=.7)

def awning(c, y, x0, x1, z, col, depth=4):
    c.quad3([(x0, y, z), (x1, y, z), (x1, y+depth, z-3), (x0, y+depth, z-3)], col, .6)
    c.quad3([(x0, y+depth, z-3), (x1, y+depth, z-3), (x1, y+depth, z-5.5), (x0, y+depth, z-5.5)], shade(col, .8), .6)
