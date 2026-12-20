"""Character (210x210) and rail icons (64x64). Run: python misc.py <sprites_dir> <icons_dir>"""
import sys, pathlib, math
sys.path.insert(0, str(pathlib.Path(__file__).parent))
from lib import *

SKIN = hx('d9a07a'); STEEL = hx('b9c0c8'); CREST = hx('b3262a')

def character():
    c = Canvas(105, 105, 52, 92, 2, 41)
    c.ground_shadow(20, 6, 70, 52, 92)
    d = c.d
    def poly(p, col, edge=True): c.poly(p, col, shade(col, .5, 1) if edge else None)
    # cloak behind
    poly([(36, 40), (68, 40), (74, 76), (60, 82), (30, 78)], shade(RED, .75, 1))
    poly([(36, 40), (46, 40), (44, 80), (30, 78)], shade(RED, .95))
    # legs + sandals
    for x in (41, 53):
        poly([(x, 70), (x+9, 70), (x+8, 88), (x+1, 88)], SKIN)
        poly([(x-1, 86), (x+10, 86), (x+11, 91), (x-2, 91)], hx('6b4526'))
        d.line([(x, 78), (x+8, 80)], fill=hx('6b4526') + (255,)); d.line([(x, 82), (x+8, 84)], fill=hx('6b4526') + (255,))
    # tunic skirt with pteruges
    poly([(37, 60), (68, 60), (71, 74), (34, 74)], hx('c0392b'))
    for x in range(36, 70, 5):
        poly([(x, 68), (x+4, 68), (x+4, 77), (x, 77)], hx('8b5a2b'), True)
    # torso lorica segmentata
    poly([(36, 38), (69, 38), (66, 62), (39, 62)], STEEL)
    for y in range(41, 62, 4):
        d.line([(38, y), (67, y)], fill=shade(STEEL, .62, 1) + (255,)); d.line([(38, y+1), (67, y+1)], fill=shade(STEEL, 1.25) + (255,))
    poly([(34, 36), (71, 36), (68, 42), (37, 42)], shade(STEEL, 1.1))     # shoulder guards
    d.line([(52, 38), (52, 62)], fill=shade(STEEL, .5, 1) + (255,))
    poly([(36, 58), (69, 58), (69, 62), (36, 62)], hx('7a4f1e'))          # belt
    c.ell(52, 60, 2.4, 2, GOLD, shade(GOLD, .5))
    # left arm (viewer's left) behind shield, right arm with vitis
    poly([(69, 38), (76, 40), (78, 54), (72, 56)], SKIN)
    poly([(69, 38), (77, 38), (78, 42), (70, 44)], shade(STEEL, .9, 1))
    c.ell(76, 56, 3, 3, SKIN, shade(SKIN, .5, 1))
    poly([(75, 28), (77, 28), (78, 90), (76, 90)], hx('b28a4c'), False)       # vitis staff
    c.ell(76, 28, 2.2, 2.2, hx('c9a45c'), shade(hx('c9a45c'), .5))
    # gladius on hip
    poly([(60, 62), (63, 62), (66, 76), (63, 76)], hx('3b2a20'))
    poly([(60, 60), (64, 60), (63, 63), (61, 63)], GOLD, False)
    # head, helmet and transverse crest
    c.ell(52, 29, 6.5, 7, SKIN, shade(SKIN, .5, 1))
    c.px(49, 29, (40, 28, 24)); c.px(55, 29, (40, 28, 24)); d.line([(50, 34), (54, 34)], fill=shade(SKIN, .55, 1) + (255,))
    c.ell(52, 24, 8, 6.5, STEEL, shade(STEEL, .5, 1)); c.ell(50, 22, 5, 3.4, shade(STEEL, 1.25))
    poly([(44, 26), (47, 26), (47, 36), (44, 32)], shade(STEEL, .85, 1)); poly([(57, 26), (60, 26), (60, 32), (57, 36)], shade(STEEL, .7, 1))
    d.line([(44, 25), (60, 25)], fill=GOLD + (255,))
    # crest: fan of red bristles across the helmet
    for i in range(-9, 10):
        h = 9 - abs(i)*.35
        d.line([(52+i, 18), (52+i*1.15, 18-h)], fill=(CREST if i % 3 else hx('d44a3c')) + (255,))
    d.line([(43, 18), (61, 18)], fill=shade(CREST, .6, 1) + (255,))
    # scutum shield on viewer's left
    shield = [(18, 44), (36, 40), (38, 76), (22, 82), (16, 66)]
    poly(shield, RED)
    poly([(18, 44), (28, 42), (27, 80), (22, 82), (16, 66)], shade(RED, 1.12))
    d.line(shield + [shield[0]], fill=GOLD + (255,))
    c.ell(28, 60, 4.3, 4.3, GOLD, shade(GOLD, .5)); c.ell(28, 60, 2, 2, hx('f5d878'))
    d.line([(28, 46), (28, 56)], fill=GOLD + (255,)); d.line([(28, 64), (28, 76)], fill=GOLD + (255,))
    d.line([(21, 60), (24, 60)], fill=GOLD + (255,)); d.line([(32, 60), (35, 60)], fill=GOLD + (255,))
    poly([(22, 53), (35, 50), (35, 56), (22, 59)], shade(RED, .8, 1), False)
    return c.finish()

# --- icons: 32x32 at 2x ---------------------------------------------------
def ic():
    return Canvas(32, 32, 16, 16, 2, 51)

def icon_expeditions():
    c = ic(); d = c.d
    c.ell(16, 16, 13.5, 13.5, hx('c9a45c'), shade(BRONZE, .45, 1)); c.ell(16, 16, 11, 11, hx('efe2c0'), shade(BRONZE, .6))
    for a in range(0, 360, 30):
        r = math.radians(a)
        d.line([(16+math.sin(r)*9.5, 16-math.cos(r)*9.5), (16+math.sin(r)*10.8, 16-math.cos(r)*10.8)], fill=shade(BRONZE, .6) + (255,))
    # compass star
    c.poly([(16, 4), (19, 13), (28, 16), (19, 19), (16, 28), (13, 19), (4, 16), (13, 13)], shade(BRONZE, .95), shade(BRONZE, .4, 1))
    c.poly([(16, 4), (19, 13), (16, 16), (13, 13)], RED, shade(RED, .5))
    c.poly([(16, 28), (19, 19), (16, 16), (13, 19)], hx('5b5750'), shade(BRONZE, .4, 1))
    c.ell(16, 16, 1.8, 1.8, GOLD, shade(BRONZE, .4, 1))
    return c.finish(grain=0, outline=True)

def icon_conquests():
    c = ic(); d = c.d
    # crossed gladii
    for s in (-1, 1):
        x0, y0, x1, y1 = 16 - s*10, 3, 16 + s*10, 24
        d.line([(x0, y0), (x1, y1)], fill=hx('2b1f1c') + (255,), width=5)
        d.line([(x0, y0), (x1, y1)], fill=hx('cfd5dc') + (255,), width=3)
        d.line([(x0 - s*.6, y0), (x1 - s*.6, y1)], fill=hx('f4f6f8') + (255,), width=1)
        d.line([(16 + s*9, 21), (16 + s*13, 26)], fill=WOOD + (255,), width=3)
        d.line([(16 + s*6.5, 17), (16 + s*12, 21)], fill=GOLD + (255,), width=2)
    # scutum shield in front
    sh = [(8, 10), (24, 10), (25, 24), (16, 30), (7, 24)]
    c.poly(sh, RED, hx('2b1f1c'))
    c.poly([(8, 10), (16, 10), (16, 30), (7, 24)], shade(RED, 1.15), None)
    d.line(sh + [sh[0]], fill=GOLD + (255,))
    c.ell(16, 19, 3.6, 3.6, GOLD, shade(GOLD, .45, 1)); c.ell(16, 19, 1.5, 1.5, hx('f5d878'))
    return c.finish(grain=0, outline=True)

def icon_forum():
    c = ic(); d = c.d
    c.poly([(3, 27), (29, 27), (29, 29), (3, 29)], hx('b8aa8a'), hx('2b1f1c'))
    c.poly([(5, 24), (27, 24), (27, 27), (5, 27)], hx('cfc3a4'), hx('2b1f1c'))
    for x in (7, 12.5, 18, 23.5):
        c.poly([(x, 13), (x+3, 13), (x+3, 24), (x, 24)], MARBLE, hx('2b1f1c'))
        d.line([(x+1, 14), (x+1, 23)], fill=shade(MARBLE, 1.1) + (255,)); d.line([(x+2.5, 14), (x+2.5, 23)], fill=shade(MARBLE, .75, 1) + (255,))
    c.poly([(4, 13), (28, 13), (28, 10.5), (4, 10.5)], hx('d7ccb0'), hx('2b1f1c'))
    c.poly([(3, 10.5), (29, 10.5), (16, 3)], hx('b8683e'), hx('2b1f1c'))
    c.poly([(8, 9.5), (24, 9.5), (16, 5)], MARBLE, None)
    c.ell(16, 8, 1.4, 1.4, GOLD)
    return c.finish(grain=0, outline=True)

if __name__ == '__main__':
    sp, ip = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
    sp.mkdir(parents=True, exist_ok=True); ip.mkdir(parents=True, exist_ok=True)
    save_webp(character(), sp / 'character.webp', 85)
    for n, f in (('expeditions', icon_expeditions), ('conquests', icon_conquests), ('forum', icon_forum)):
        save_webp(f(), ip / f'{n}.webp', 90)
    print('ok')
