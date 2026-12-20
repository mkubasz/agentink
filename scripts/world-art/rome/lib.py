"""Tiny isometric pixel-art toolkit (Pillow, no anti-aliasing). Original code, MIT-style, part of AgentInk."""
import math, random, hashlib
from PIL import Image, ImageDraw

def hx(s):
    s = s.lstrip('#'); return tuple(int(s[i:i+2], 16) for i in (0, 2, 4))

def shade(c, f, cool=0.0):
    """Multiply colour; darker shades drift cool (blue/violet shadows)."""
    r, g, b = c[:3]
    if f < 1:
        k = (1 - f) * cool
        return (max(0, min(255, int(r*f*(1-k*.3)))), max(0, min(255, int(g*f*(1-k*.1)))), max(0, min(255, int(b*f*(1+k*.5)))))
    return tuple(max(0, min(255, int(v*f + (f-1)*40))) for v in (r, g, b))

def mix(a, b, t):
    return tuple(int(a[i]*(1-t)+b[i]*t) for i in range(3))

# --- shared art palette -------------------------------------------------
MARBLE = hx('e6dfcf'); TRAV = hx('cdbf9f'); STONE = hx('9a958a'); DSTONE = hx('6f6b66')
BASALT = hx('5a5d66'); TERRA = hx('b4502e'); TERRA2 = hx('c8683c'); PLASTER = hx('e0c79a')
WOOD = hx('8a5a30'); DWOOD = hx('5e3d22'); BRONZE = hx('b0803c'); GOLD = hx('e8be4a')
RED = hx('a8262a'); GRASS = hx('7ca043'); GRASS2 = hx('93b24f'); DGRASS = hx('4f7a34')
EARTH = hx('9a6b3f'); DEARTH = hx('6b4528'); SAND = hx('d8c08a'); WATER = hx('3f93b8')
CYP = hx('2f5a35'); OLIVE = hx('8ea06a'); PINE = hx('3f7a3d'); OUTLINE = hx('2b1f1c')
LINE = (0, 0, 0)

class Canvas:
    def __init__(self, w, h, ox, oy, scale=2, seed=1):
        self.w, self.h, self.ox, self.oy, self.scale = w, h, ox, oy, scale
        self.img = Image.new('RGBA', (w, h), (0, 0, 0, 0))
        self.d = ImageDraw.Draw(self.img)
        self.rng = random.Random(seed)

    # projection: x -> right/down, y -> left/down, z up
    def P(self, x, y, z=0):
        return (self.ox + (x - y), self.oy + (x + y) * 0.5 - z)

    def poly(self, pts, col, edge=None):
        pts = [(round(a), round(b)) for a, b in pts]
        self.d.polygon(pts, fill=col + (255,))
        if edge is not None:
            self.d.line(pts + [pts[0]], fill=edge + (255,), width=1)

    def quad3(self, pts3, col, edge=0.62):
        p = [self.P(*q) for q in pts3]
        self.poly(p, col, shade(col, edge, .6) if edge else None)

    def line3(self, a, b, col, w=1):
        self.d.line([tuple(round(v) for v in self.P(*a)), tuple(round(v) for v in self.P(*b))], fill=col + (255,), width=w)

    def px(self, x, y, col):
        if 0 <= x < self.w and 0 <= y < self.h:
            self.img.putpixel((int(x), int(y)), col + (255,))

    def ell(self, cx, cy, rx, ry, col, edge=None):
        self.d.ellipse([round(cx-rx), round(cy-ry), round(cx+rx), round(cy+ry)], fill=col + (255,),
                       outline=(edge + (255,)) if edge else None)

    # --- solids ---------------------------------------------------------
    def box(self, x0, y0, z0, x1, y1, z1, col, tex=None, edge=0.6, top=None):
        """Left face = +y plane (lit), right face = +x plane (shadow), top lit most."""
        self.quad3([(x0, y1, z0), (x1, y1, z0), (x1, y1, z1), (x0, y1, z1)], shade(col, .98), edge)
        self.quad3([(x1, y0, z0), (x1, y1, z0), (x1, y1, z1), (x1, y0, z1)], shade(col, .70, 1), edge)
        self.quad3([(x0, y0, z1), (x1, y0, z1), (x1, y1, z1), (x0, y1, z1)], top or shade(col, 1.14), edge)
        if tex:
            tex(self, x0, y0, z0, x1, y1, z1)

    def courses(self, ch=4, cw=6, col=None, left=True, right=True, top=False):
        """Return a texture fn drawing masonry joints on the visible faces."""
        def f(c, x0, y0, z0, x1, y1, z1):
            lc = col or None
            if left:
                base = shade(c.sample(*c.P((x0+x1)/2, y1, (z0+z1)/2)), .8, .5) if lc is None else lc
                z = z0 + ch
                k = 0
                while z < z1:
                    c.line3((x0, y1, z), (x1, y1, z), base); 
                    xs = x0 + (cw/2 if k % 2 else cw)
                    while xs < x1:
                        c.line3((xs, y1, z-ch), (xs, y1, z), base); xs += cw
                    z += ch; k += 1
            if right:
                base = shade(c.sample(*c.P(x1, (y0+y1)/2, (z0+z1)/2)), .8, .5) if lc is None else shade(lc, .8)
                z = z0 + ch
                k = 0
                while z < z1:
                    c.line3((x1, y0, z), (x1, y1, z), base)
                    ys = y0 + (cw/2 if k % 2 else cw)
                    while ys < y1:
                        c.line3((x1, ys, z-ch), (x1, ys, z), base); ys += cw
                    z += ch; k += 1
        return f

    def sample(self, x, y):
        x, y = int(x), int(y)
        if 0 <= x < self.w and 0 <= y < self.h:
            p = self.img.getpixel((x, y)); return p[:3]
        return (128, 128, 128)

    def gable(self, x0, y0, x1, y1, zb, h, col, axis='x', over=2, tiles=3, gcol=None):
        """Gable roof. axis='x': ridge along x, front slope faces +y. axis='y': ridge along y, front slope faces +x
        and the gable triangle faces +y (temple front)."""
        zt = zb + h
        if axis == 'x':
            ym = (y0 + y1) / 2
            ya, yb = y0 - over, y1 + over
            xa, xb = x0 - over, x1 + over
            # gable end on +x (right, shadow)
            self.quad3([(x1, y0, zb), (x1, y1, zb), (x1, ym, zt), (x1, ym, zt)], gcol or shade(col, .6, 1))
            self.quad3([(xa, ym, zt), (xb, ym, zt), (xb, ya, zb), (xa, ya, zb)], shade(col, .8, 1))
            self.quad3([(xa, yb, zb), (xb, yb, zb), (xb, ym, zt), (xa, ym, zt)], shade(col, 1.04))
            for i in range(1, tiles+1):
                t = i / (tiles+1)
                yy = yb + (ym - yb) * t; zz = zb + h * t
                self.line3((xa, yy, zz), (xb, yy, zz), shade(col, .8, .5))
            self.line3((xa, ym, zt), (xb, ym, zt), shade(col, 1.25))
        else:
            xm = (x0 + x1) / 2
            xa, xb = x0 - over, x1 + over
            ya, yb = y0 - over, y1 + over
            self.quad3([(xa, yb, zb), (xa, ya, zb), (xm, ya, zt), (xm, yb, zt)], shade(col, .85, 1))
            # triangle on +y face (lit)
            self.quad3([(x0, y1, zb), (x1, y1, zb), (xm, y1, zt), (xm, y1, zt)], gcol or shade(col, 1.1))
            self.quad3([(xb, ya, zb), (xb, yb, zb), (xm, yb, zt), (xm, ya, zt)], shade(col, .66, 1))
            for i in range(1, tiles+1):
                t = i / (tiles+1)
                xx = xb + (xm - xb) * t; zz = zb + h * t
                self.line3((xx, ya, zz), (xx, yb, zz), shade(col, .55, .5))
            self.line3((xm, ya, zt), (xm, yb, zt), shade(col, 1.25))

    def pyramid(self, cx, cy, r, zb, h, col, tiles=3, over=2):
        r += over
        ap = (cx, cy, zb + h)
        self.quad3([(cx-r, cy+r, zb), (cx+r, cy+r, zb), ap, ap], shade(col, 1.02), .6)
        self.quad3([(cx+r, cy-r, zb), (cx+r, cy+r, zb), ap, ap], shade(col, .68, 1), .6)
        for i in range(1, tiles+1):
            t = i / (tiles+1); rr = r * (1-t); z = zb + h*t
            self.line3((cx-rr, cy+rr, z), (cx+rr, cy+rr, z), shade(col, .75, .5))
            self.line3((cx+rr, cy-rr, z), (cx+rr, cy+rr, z), shade(col, .55, .5))

    def column(self, x, y, z0, z1, r=2.2, col=MARBLE, flutes=True, cap=True):
        sx, sy = self.P(x, y, 0)
        top = sy - z1; bot = sy - z0
        n = int(round(r*2)) + 1
        for i in range(n):
            t = i / max(1, n-1)
            f = 1.12 - 0.55 * t
            c = shade(col, f, 1)
            xx = round(sx - r + i)
            self.d.line([(xx, round(top)), (xx, round(bot))], fill=c + (255,))
        self.ell(sx, bot, r, r*0.5, shade(col, .8, 1))
        self.ell(sx, top, r, r*0.5, shade(col, 1.15))
        if flutes:
            for i in range(1, n-1, 2):
                xx = round(sx - r + i)
                self.d.line([(xx, round(top)+1), (xx, round(bot))], fill=shade(col, .72, 1) + (255,))
        if cap:
            self.box(x-r-.8, y-r-.8, z1, x+r+.8, y+r+.8, z1+2, col, edge=.6)
            self.box(x-r-.8, y-r-.8, z0, x+r+.8, y+r+.8, z0+1.5, col, edge=.6)

    def hole(self, plane, c0, c1, zb, zs, depth_col=(40, 28, 26), glow=None, frame=None):
        """Arched opening on a face. plane = ('y', y1) or ('x', x1); c0..c1 span the free axis."""
        r = (c1 - c0) / 2; mid = (c0 + c1) / 2
        pts = [(c0, zb), (c1, zb)]
        for i in range(0, 13):
            a = math.pi * i / 12
            pts.append((mid + r*math.cos(a), zs + r*math.sin(a)))
        def p3(a, z):
            return (a, plane[1], z) if plane[0] == 'y' else (plane[1], a, z)
        scr = [self.P(*p3(a, z)) for a, z in pts]
        self.poly(scr, depth_col)
        # inner gradient: lighter toward bottom (floor glow)
        if glow:
            inner = [self.P(*p3(a, z)) for a, z in [(c0+1, zb), (c1-1, zb), (c1-1, zb+(zs-zb)*.5), (c0+1, zb+(zs-zb)*.5)]]
            self.poly(inner, glow)
        if frame:
            self.d.line([tuple(round(v) for v in s) for s in scr] + [tuple(round(v) for v in scr[0])], fill=frame + (255,))

    def ground_shadow(self, rx, ry, alpha=60, cx=None, cy=None):
        sh = Image.new('RGBA', self.img.size, (0, 0, 0, 0))
        d = ImageDraw.Draw(sh)
        cx = self.ox if cx is None else cx; cy = self.oy if cy is None else cy
        d.ellipse([cx-rx, cy-ry, cx+rx, cy+ry], fill=(30, 20, 30, alpha))
        self.img = Image.alpha_composite(sh, self.img); self.d = ImageDraw.Draw(self.img)

    # --- organic ----------------------------------------------------------
    def blob(self, cx, cy, r, dark, mid, light, rough=0.0):
        rng = self.rng
        self.ell(cx, cy, r, r*.92, dark)
        self.ell(cx-r*.12, cy-r*.18, r*.82, r*.74, mid)
        self.ell(cx-r*.28, cy-r*.38, r*.46, r*.38, light)
        if rough:
            for _ in range(int(r*rough)):
                a = rng.random()*6.28; rr = r*(.85+rng.random()*.3)
                self.px(cx+math.cos(a)*rr, cy+math.sin(a)*rr*.9, mid)

    def smoke(self, x, y, n=4, col=(220, 220, 225)):
        for i in range(n):
            self.blob(x + i*1.6 + self.rng.random(), y - i*4.2, 2.4 + i*.7, shade(col, .75, 1), col, shade(col, 1.1))

    def flame(self, x, y, s=1.0):
        self.ell(x, y, 2.6*s, 3.4*s, hx('e8641c'))
        self.ell(x, y+.6*s, 1.6*s, 2.3*s, hx('f6b02c'))
        self.ell(x, y+1.2*s, .8*s, 1.3*s, hx('fff1a8'))

    # --- finishing --------------------------------------------------------
    def speckle(self, amt=7, seed=3):
        """Painterly grain: brightness noise on opaque pixels."""
        px = self.img.load(); rng = random.Random(seed)
        for y in range(self.h):
            for x in range(self.w):
                r, g, b, a = px[x, y]
                if a:
                    n = rng.randint(-amt, amt)
                    px[x, y] = (max(0, min(255, r+n)), max(0, min(255, g+n)), max(0, min(255, b+n)), a)

    def outline(self, col=OUTLINE):
        a = self.img.split()[3]
        ap = a.load(); w, h = self.img.size
        out = self.img.copy(); op = out.load(); ip = self.img.load()
        for y in range(h):
            for x in range(w):
                if ap[x, y] == 0:
                    for dx, dy in ((1, 0), (-1, 0), (0, 1), (0, -1)):
                        nx, ny = x+dx, y+dy
                        if 0 <= nx < w and 0 <= ny < h and ap[nx, ny] > 200:
                            nb = ip[nx, ny]
                            op[x, y] = shade(mix(nb[:3], col, .72), 1) + (235,)
                            break
        self.img = out; self.d = ImageDraw.Draw(self.img)

    def finish(self, grain=6, outline=True):
        if grain: self.speckle(grain)
        if outline: self.outline()
        return self.img.resize((self.w*self.scale, self.h*self.scale), Image.NEAREST)

def save_webp(img, path, q=80):
    img.save(path, 'WEBP', quality=q, method=6, alpha_quality=90)

def contact(paths_or_imgs, out, bg=(136, 140, 148), cols=6, pad=6):
    ims = []
    for p in paths_or_imgs:
        ims.append(p if isinstance(p, Image.Image) else Image.open(p).convert('RGBA'))
    cw = max(i.width for i in ims) + pad; ch = max(i.height for i in ims) + pad
    rows = (len(ims)+cols-1)//cols
    sheet = Image.new('RGB', (cw*cols, ch*rows), bg)
    for k, im in enumerate(ims):
        sheet.paste(im, ((k % cols)*cw + pad//2, (k//cols)*ch + pad//2), im)
    sheet.save(out)
