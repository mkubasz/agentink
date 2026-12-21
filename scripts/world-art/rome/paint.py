"""Small painterly renderer used by characters.py (Pillow + numpy + scipy). Original code, part of AgentInk.

Every part is a boolean mask; `Painter.shape` lights it as a rounded volume (height field from the distance
transform -> normals -> Lambert with the key light at the top-left, cool shadows, warm bounce from below-right),
adds an optional specular term and subtle painterly noise, and draws a dark, base-tinted inner outline.
Everything is rendered at `ss` times the final size and box-filtered down (smooth anti-aliasing, no dither).
"""
import math, builtins
import numpy as np
from PIL import Image, ImageDraw
from scipy.ndimage import gaussian_filter, distance_transform_edt, binary_erosion

LIGHT = np.array([-0.52, -0.62, 0.60], np.float32)
LIGHT /= np.linalg.norm(LIGHT)
BOUNCE = np.array([0.55, 0.62], np.float32)


def rgb(c):
    return np.array(c[:3], np.float32)


def cool_shadow(c, t):
    """Darken towards a blue-violet shadow tone (t 0..1)."""
    c = np.asarray(c, np.float32)
    sh = c * np.array([.50, .45, .62]) + np.array([6, 2, 16])
    return c * (1 - t) + sh * t


def warm_light(c, t):
    c = np.asarray(c, np.float32)
    li = np.minimum(255, c * 1.22 + np.array([26, 15, 2]))
    return c * (1 - t) + li * t


def spline(pts, closed=True, n=10):
    """Catmull-Rom through pts."""
    p = [np.array(q, np.float32) for q in pts]
    m = len(p)
    out = []
    rng = range(m) if closed else range(m - 1)
    for i in rng:
        if closed:
            p0, p1, p2, p3 = p[(i - 1) % m], p[i], p[(i + 1) % m], p[(i + 2) % m]
        else:
            p0, p1, p2, p3 = p[max(i - 1, 0)], p[i], p[i + 1], p[min(i + 2, m - 1)]
        for k in range(n):
            t = k / n
            out.append(0.5 * ((2 * p1) + (-p0 + p2) * t + (2 * p0 - 5 * p1 + 4 * p2 - p3) * t * t
                              + (-p0 + 3 * p1 - 3 * p2 + p3) * t ** 3))
    if not closed:
        out.append(p[-1])
    return [tuple(map(float, q)) for q in out]


class Painter:
    def __init__(self, size, ss=4, seed=1):
        self.n, self.ss = size, ss
        self.W = size * ss
        self.rgb = np.zeros((self.W, self.W, 3), np.float32)
        self.a = np.zeros((self.W, self.W), np.float32)
        r = np.random.default_rng(seed)
        self.rng = r
        base = r.normal(size=(self.W, self.W)).astype(np.float32)
        self.noise = gaussian_filter(base, ss * 2.2) * 9 + gaussian_filter(base * 0 + r.normal(size=base.shape).astype(np.float32), ss * .7) * 2.2
        self.noise /= max(1e-6, float(np.abs(self.noise).max()))
        self.fine = r.normal(size=(self.W, self.W)).astype(np.float32)

    # ----------------------------------------------------------- masks
    # design-space transform: x_px = (x * sc + ox) * ss  (lets one drawing routine serve two output scales)
    sc, ox, oy = 1.0, 0.0, 0.0

    def view(self, sc=1.0, ox=0.0, oy=0.0):
        self.sc, self.ox, self.oy = sc, ox, oy

    def T(self, x, y):
        return ((x * self.sc + self.ox) * self.ss, (y * self.sc + self.oy) * self.ss)

    def mk(self, fn):
        im = Image.new('L', (self.W, self.W), 0)
        fn(ImageDraw.Draw(im), self.T, self.sc * self.ss)
        return np.asarray(im) > 127

    def poly(self, pts, smooth=True, n=10):
        pp = spline(pts, True, n) if smooth else pts
        return self.mk(lambda d, T, s: d.polygon([T(x, y) for x, y in pp], fill=255))

    def ell(self, cx, cy, rx, ry, rot=0.0):
        pts = []
        cr, sr = math.cos(rot), math.sin(rot)
        for i in range(72):
            a = i / 72 * 6.2832
            x, y = rx * math.cos(a), ry * math.sin(a)
            pts.append((cx + x * cr - y * sr, cy + x * sr + y * cr))
        return self.poly(pts, smooth=False)

    def rect(self, x0, y0, x1, y1):
        return self.mk(lambda d, T, s: d.rectangle([*T(x0, y0), *T(x1, y1)], fill=255))

    def cap(self, p0, p1, r0, r1=None):
        r1 = r0 if r1 is None else r1
        (x0, y0), (x1, y1) = p0, p1
        dx, dy = x1 - x0, y1 - y0
        L = math.hypot(dx, dy) or 1
        nx, ny = -dy / L, dx / L
        quad = [(x0 + nx * r0, y0 + ny * r0), (x1 + nx * r1, y1 + ny * r1), (x1 - nx * r1, y1 - ny * r1), (x0 - nx * r0, y0 - ny * r0)]

        def f(d, T, s):
            d.polygon([T(x, y) for x, y in quad], fill=255)
            for (x, y), r in (((x0, y0), r0), ((x1, y1), r1)):
                px, py = T(x, y)
                d.ellipse([px - r * s, py - r * s, px + r * s, py + r * s], fill=255)
        return self.mk(f)

    def line(self, pts, w, w1=None, smooth=True):
        """Polyline / spline stroke; w1 tapers the width towards the end."""
        pp = spline(pts, False, 8) if smooth and len(pts) > 2 else list(pts)
        w1 = w if w1 is None else w1
        m = len(pp)

        def f(d, T, s):
            for i in range(m - 1):
                t0, t1 = i / (m - 1), (i + 1) / m
                ra, rb = (w + (w1 - w) * t0) / 2, (w + (w1 - w) * t1) / 2
                (x0, y0), (x1, y1) = pp[i], pp[i + 1]
                dx, dy = x1 - x0, y1 - y0
                L = math.hypot(dx, dy) or 1
                nx, ny = -dy / L, dx / L
                d.polygon([T(x0 + nx * ra, y0 + ny * ra), T(x1 + nx * rb, y1 + ny * rb),
                           T(x1 - nx * rb, y1 - ny * rb), T(x0 - nx * ra, y0 - ny * ra)], fill=255)
                px, py = T(x0, y0)
                d.ellipse([px - ra * s, py - ra * s, px + ra * s, py + ra * s], fill=255)
            xe, ye = T(*pp[-1]); re = w1 / 2 * s
            d.ellipse([xe - re, ye - re, xe + re, ye + re], fill=255)
        return self.mk(f)

    # ----------------------------------------------------------- painting
    def _box(self, m, pad):
        ys, xs = np.nonzero(m)
        if len(ys) == 0:
            return None
        return (max(0, ys.min() - pad), min(self.W, ys.max() + pad + 1), max(0, xs.min() - pad), min(self.W, xs.max() + pad + 1))

    def shape(self, m, base, round=.55, k=1.0, spec=0.0, spec_pow=28, edge=.55, edge_w=1.25, tex=.035, bounce=.16,
              shadow=1.0, hi=1.0, ramp=None, light_bias=0.0, clip=None, edge_col=None, grad=None):
        """Light mask `m` as a rounded volume and composite it. round = rim radius as a fraction of the max inner
        radius (1 = full dome, small = flat with soft edges). grad = optional (axis_angle, strength) linear shade."""
        if clip is not None:
            m = m & clip
        bb = self._box(m, 3)
        if bb is None:
            return m
        y0, y1, x0, x1 = bb
        mc = m[y0:y1, x0:x1]
        d = distance_transform_edt(np.pad(mc, 1))[1:-1, 1:-1].astype(np.float32)
        R = max(2.0, float(d.max()) * round)
        r = np.clip(d / R, 0, 1)
        h = np.sqrt(1 - (1 - r) ** 2) * R
        h = gaussian_filter(h, max(1.0, R * .12))
        gy, gx = np.gradient(h)
        nz = 1.0 / np.sqrt(gx * gx + gy * gy + 1)
        nx, ny = -gx * nz, -gy * nz
        dif = nx * LIGHT[0] + ny * LIGHT[1] + nz * LIGHT[2]
        s = (dif - LIGHT[2]) / (1 - LIGHT[2] + 1e-6)  # flat -> 0, facing the light -> 1, away -> negative
        s = s * k + light_bias
        if grad is not None:
            yy, xx = np.mgrid[y0:y1, x0:x1].astype(np.float32)
            ang, st = grad
            ax, ay = math.cos(ang), math.sin(ang)
            ext = max(x1 - x0, y1 - y0)
            s = s + st * (((xx - (x0 + x1) / 2) * ax + (yy - (y0 + y1) / 2) * ay) / ext)
        s = np.clip(s, -1.6, 1.0)
        b = rgb(base)
        sh_t = np.clip(-s, 0, 1.4)[..., None] * .62 * shadow
        li_t = np.clip(s, 0, 1)[..., None] * .55 * hi
        col = np.broadcast_to(b, (y1 - y0, x1 - x0, 3)).copy()
        n = self.noise[y0:y1, x0:x1][..., None]
        col = col * (1 + tex * n * 3)
        shd = cool_shadow(col, 1.0)
        lit = warm_light(col, 1.0)
        if ramp is not None:  # explicit (shadow, light) colours
            shd, lit = np.array(rgb(ramp[0])), np.array(rgb(ramp[1]))
        col = col * (1 - sh_t) + shd * sh_t
        col = col * (1 - li_t) + lit * li_t
        bo = np.clip(nx * BOUNCE[0] + ny * BOUNCE[1], 0, 1)[..., None] * bounce * (1 - np.clip(s, 0, 1)[..., None])
        col = col + bo * np.array([70, 36, 8], np.float32)
        if spec > 0:
            hx_, hy_, hz_ = LIGHT[0], LIGHT[1], LIGHT[2] + 1
            hn = math.sqrt(hx_ * hx_ + hy_ * hy_ + hz_ * hz_)
            sp = np.clip((nx * hx_ + ny * hy_ + nz * hz_) / hn, 0, 1) ** spec_pow
            col = col + sp[..., None] * spec * np.array([255, 245, 225], np.float32) * .85
        if edge > 0:
            er = binary_erosion(np.pad(mc, 1), iterations=max(1, int(builtins.round(edge_w * self.ss * .5))), border_value=0)[1:-1, 1:-1]
            ring = (mc & ~er).astype(np.float32)
            ring = gaussian_filter(ring, self.ss * .35)
            ec = rgb(edge_col) if edge_col is not None else cool_shadow(b * .55, .8) * .62
            # outline fades to a lighter, thinner line on the lit (top-left) side
            lit_side = np.clip(.5 + .5 * (nx * LIGHT[0] + ny * LIGHT[1]) * 1.6, 0, 1)
            w_ = (ring * edge * (1 - .45 * lit_side))[..., None]
            col = col * (1 - w_) + ec * w_
        cm = mc.astype(np.float32)[..., None]
        reg = self.rgb[y0:y1, x0:x1]
        self.rgb[y0:y1, x0:x1] = reg * (1 - cm) + np.clip(col, 0, 255) * cm
        ra = self.a[y0:y1, x0:x1]
        self.a[y0:y1, x0:x1] = np.maximum(ra, cm[..., 0])
        return m

    def glaze(self, m, col, alpha=.3, blur=1.0, clip=None, on=None, mode='mix'):
        """Soft colour wash over what is already painted (shadows, blush, highlights, wrinkles)."""
        if clip is not None:
            m = m & clip
        bb = self._box(m, int(blur * self.ss * self.sc * 3) + 2)
        if bb is None:
            return
        y0, y1, x0, x1 = bb
        mf = m[y0:y1, x0:x1].astype(np.float32)
        if blur > 0:
            mf = gaussian_filter(mf, blur * self.ss * self.sc)
        cov = self.a[y0:y1, x0:x1] if on is None else on[y0:y1, x0:x1].astype(np.float32)
        e = (mf * alpha * np.clip(cov * 1.0, 0, 1))[..., None]
        reg = self.rgb[y0:y1, x0:x1]
        c = rgb(col)
        if mode == 'mul':
            self.rgb[y0:y1, x0:x1] = reg * (1 - e) + reg * (c / 255.0) * e
        else:
            self.rgb[y0:y1, x0:x1] = reg * (1 - e) + c * e

    def ink(self, pts, w, col, alpha=1.0, blur=.35, clip=None, w1=None, smooth=True):
        m = self.line(pts, w, w1, smooth)
        self.glaze(m, col, alpha, blur, clip)
        return m

    def fold(self, pts, w, clip=None, depth=.32, base=None, hl=.18):
        """Cloth crease: a soft dark stroke with a lighter lip on the lit (upper-left) side."""
        m = self.line(pts, w)
        self.glaze(m, (20, 10, 30), depth, w * .45 + .2, clip)
        if hl:
            off = max(.8, w * .7)
            m2 = self.line([(x - off * .7, y - off) for x, y in pts], w * .6)
            self.glaze(m2, (255, 238, 205), hl, w * .35 + .2, clip)

    def ground(self, cx, cy, rx, ry, alpha=.42):
        m = self.ell(cx, cy, rx, ry)
        mf = gaussian_filter(m.astype(np.float32), self.ss * self.sc * 3.2) * alpha
        mf2 = gaussian_filter(self.ell(cx - rx * .06, cy - ry * .05, rx * .55, ry * .5).astype(np.float32), self.ss * self.sc * 2.2) * alpha * .8
        mm = np.maximum(mf, mf2)
        col = np.array([34, 24, 40], np.float32)
        a0 = self.a
        newa = a0 + mm * (1 - a0)
        w = (mm * (1 - a0) / np.maximum(newa, 1e-6))[..., None]
        self.rgb = self.rgb * (1 - w) + col * w
        self.a = newa

    # ----------------------------------------------------------- output
    def finish(self, grain=2.2):
        s = self.ss
        a = self.a
        pre = self.rgb * a[..., None]
        W = self.n
        pre = pre.reshape(W, s, W, s, 3).mean((1, 3))
        al = a.reshape(W, s, W, s).mean((1, 3))
        col = np.where(al[..., None] > 1e-4, pre / np.maximum(al[..., None], 1e-4), 0)
        gr = self.rng.normal(size=(W, W, 1)).astype(np.float32) * grain
        col = np.clip(col + gr * (al[..., None] > .5), 0, 255)
        out = np.dstack([col, al * 255]).astype(np.uint8)
        return Image.fromarray(out, 'RGBA')
