"""img/island-empty.jpg (1344x756): floating Mediterranean island. Run: python island.py <out.jpg>"""
import sys, pathlib, math, random
sys.path.insert(0, str(pathlib.Path(__file__).parent))
import numpy as np
from lib import *
import tiles as T

W_, H_, OX, OY, HALF = 672, 378, 336, 160, 125
CREAM = hx('f4ead6')
SEED = 7

def inv(sx, sy):
    a, b = sx - OX, sy - OY
    return (a + 2*b) / 2, (2*b - a) / 2

def road_off(t, k): return 5*math.sin(t*.045 + k) + 3*math.sin(t*.11 + k*2)
def river_y(x): return 72 + 6*math.sin(x*.035) + 4*math.sin(x*.09 + 1)

def surface(x, y, sx, sy):
    vn, hf = T.vnoise, T.hashf
    # base Mediterranean grass: golden-green
    n = vn(x*.55, y*.55, 3)
    col = mix(hx('8fa648'), hx('b2b552'), .5 + n*1.1)
    if vn(x*.25, y*.25, 11) > .45: col = mix(col, hx('c9b866'), .55)      # dry patches
    if vn(x*.3, y*.3, 5) < -.5: col = mix(col, hx('5f8a3a'), .6)           # lush
    h = hf(sx, sy, 3)
    if h > .93: col = shade(col, .82, 1)
    elif h > .88: col = shade(col, 1.12)
    if hf(sx//2, sy//2, 9) > .985: col = hx('4f7a34')
    if hf(sx, sy, 8) > .996: col = hx('f4efe0')
    # river
    ry = river_y(x); wd = 9 + 1.5*math.sin(x*.07)
    inriver = abs(y - ry) < wd
    onbridge = abs(x) < 9
    # roads along axes from plaza
    px_ = abs(x - road_off(y, 1)); py_ = abs(y - road_off(x, 2))
    roadw = 6.5
    road = (px_ < roadw and abs(y) > 24) or (py_ < roadw and abs(x) > 24)
    if inriver and not onbridge:
        rip = vn(x*1.4, y*2.6, 7)
        c = mix(hx('2f7fa8'), hx('5bb3d3'), .5 + rip*.9)
        if abs(abs(y-ry) - wd) < 1.3: c = mix(c, hx('c8ecf4'), .6)
        if hf(sx, sy, 6) > .965: c = hx('d4f1fa')
        return c
    if abs(abs(y-ry) - wd) < 2.0 and not onbridge: return shade(EARTH, 1.0)
    if onbridge and inriver:
        return (shade(hx('cdbf9f'), .8, 1) if int(y) % 3 == 0 else mix(hx('d6c9a8'), hx('bfb18f'), .5 + vn(x*2, y*2, 2))) if abs(x) < 7 else hx('e2d6b8')
    if road:
        w = px_ if (px_ < roadw and abs(y) > 24) else py_
        c = mix(hx('7a6a58'), hx('9a8668'), .5 + vn(x*1.3, y*1.3, 4))
        if hf(sx, sy, 2) > .93: c = shade(c, .8, 1)
        if w > roadw - 1.2: c = mix(c, hx('c9b27a'), .5)
        return c
    # plaza
    if max(abs(x), abs(y)) < 27.5:
        if max(abs(x), abs(y)) > 25.4: return shade(TRAV, .8, 1)
        u, v = int((x+30)/5), int((y+30)/5); fu = ((x+30)/5) % 1; fv = ((y+30)/5) % 1
        base = MARBLE if (u+v) % 2 == 0 else mix(MARBLE, TRAV, .5)
        if min(abs(abs(x)-17), abs(abs(y)-17)) < .9 and max(abs(x), abs(y)) < 19: base = hx('b3503a')
        c = shade(base, 1 + .05*vn(x*2, y*2, 5))
        if fu < .09 or fv < .09: c = shade(c, .72, 1)
        return c
    return col

def build():
    c = Canvas(W_, H_, OX, OY, 2, SEED)
    px = c.img.load(); rng = random.Random(SEED)
    D0, D1 = 14, 52
    for sx in range(W_):
        a = sx - OX
        if abs(a) > 2*HALF: continue
        edge = OY + HALF - abs(a)/2
        depth = D0 + D1*(1 - abs(a)/(2*HALF))**.8 + 9*T.vnoise(sx*.9, 3, 4) + (4 if (sx*7) % 13 == 0 else 0)
        for sy in range(int(edge), int(edge + depth) + 1):
            t = (sy-edge)/max(1, depth); left = a < 0
            base = shade(hx('b98f58'), 1.0 if left else .72, 1)
            n = T.vnoise(sx*.45, sy*.6, 9)
            if n > .25: base = shade(mix(hx('b3a78e'), hx('b98f58'), .3), 1.05 if left else .75, 1)
            elif n < -.38: base = shade(base, .82, 1)
            if t > .55: base = shade(base, 1.1 - .5*t, 1)
            px[sx, sy] = base + (255,)
    for sy in range(H_):
        for sx in range(W_):
            x, y = inv(sx + .5, sy + .5)
            if abs(x) <= HALF and abs(y) <= HALF:
                px[sx, sy] = surface(x, y, sx, sy) + (255,)
    # grass lip
    for sx in range(W_):
        a = sx - OX
        if abs(a) > 2*HALF: continue
        top = int(OY + HALF - abs(a)/2)
        for k in range(int(2 + 2*T.hashf(sx, 1, 5))):
            yy = top + k
            if 0 <= yy < H_ and px[sx, yy][3]:
                px[sx, yy] = shade(hx('6f9a3c'), .82 if a >= 0 else 1.0, 1) + (255,)
    # waterfall on the right face
    for sx in range(OX, OX + 2*HALF):
        y = HALF - (sx - OX)
        ry = river_y(HALF); wd = 9
        if abs(y - ry) < wd - 1:
            top = int(OY + HALF - (sx-OX)/2)
            for sy in range(top, top + 80):
                if 0 <= sy < H_ and px[sx, sy][3] and px[sx, sy][:3] != (0, 0, 0):
                    depth = D0 + D1*(1 - (sx-OX)/(2*HALF))**.8
                    if sy < top + depth - 4:
                        col = mix(hx('7ec8e4'), hx('e8f8fc'), .35 + .5*T.hashf(sx, sy//3, 3)) if T.hashf(sx, sy, 5) > .35 else hx('4a9fc6')
                        px[sx, sy] = col + (255,)
    # stone bridge parapets over the river at x in [-8, 8]
    c.box(-9, river_y(0)-13, 0, -7.4, river_y(0)+13, 3, hx('d4c8ac'))
    c.box(7.4, river_y(0)-13, 0, 9, river_y(0)+13, 3, hx('c3b79c'))
    c.d = ImageDraw.Draw(c.img)
    # trees: rendered from prop generators, shrunk to island scale
    props = {'cypress': T.cypress, 'pine': T.umbrella_pine, 'olive': T.olive, 'rock': T.rock}
    cache = {}
    def sprite(k, s=.5):
        if k not in cache:
            im = props[k]()
            cache[k] = im.resize((int(im.width*s/2*2/2*1), int(im.height*s/2*2/2*1)), Image.BOX) if False else im.resize((int(im.width*s*.5), int(im.height*s*.5)), Image.BOX)
        return cache[k]
    spots = []
    def free(x, y):
        if max(abs(x), abs(y)) < 36: return False
        if abs(y - river_y(x)) < 18: return False
        if abs(x - road_off(y, 1)) < 12 or abs(y - road_off(x, 2)) < 12: return False
        return True
    # dense belts along back edges, scattered elsewhere
    for _ in range(300):
        x = rng.uniform(-118, 118); y = rng.uniform(-118, 118)
        edge = max(-x, -y)                       # distance toward the back edges
        near_back = (-x > 82 or -y > 82)
        near_any = max(abs(x), abs(y)) > 98
        if free(x, y) and (near_back and rng.random() < .55 or near_any and rng.random() < .22 or rng.random() < .03):
            if all(math.hypot(x-sx_, y-sy_) > 16 for sx_, sy_, _ in spots):
                spots.append((x, y, rng.choice(['cypress', 'pine', 'olive', 'olive', 'cypress', 'rock' if rng.random() < .25 else 'pine'])))
    spots.sort(key=lambda s: s[0] + s[1])
    for x, y, k in spots:
        im = sprite(k); sx, sy = c.P(x, y)
        c.img.alpha_composite(im, (int(sx - im.width/2), int(sy - im.height + 5)))
    img = c.img.resize((W_*2, H_*2), Image.NEAREST)
    # grain on the island only, then composite on cream
    bg = Image.new('RGBA', img.size, CREAM + (255,))
    # soft contact shadow under island
    sh = Image.new('RGBA', img.size, (0, 0, 0, 0)); d = ImageDraw.Draw(sh)
    d.ellipse([OX*2-380, 2*(OY+HALF+50)-10, OX*2+380, 2*(OY+HALF+50)+70], fill=(60, 40, 20, 40))
    from PIL import ImageFilter
    sh = sh.filter(ImageFilter.GaussianBlur(14))
    bg = Image.alpha_composite(bg, sh); bg = Image.alpha_composite(bg, img)
    return bg.convert('RGB')

if __name__ == '__main__':
    build().save(sys.argv[1], quality=82, optimize=True)
    print('ok')
