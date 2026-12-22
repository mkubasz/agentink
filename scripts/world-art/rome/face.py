"""Three-quarter face painter (head turned to the viewer's right). Original code, part of AgentInk."""
import math
import numpy as np
from paint import rgb, cool_shadow, warm_light, spline


def skin_ramp(sk):
    c = rgb(sk)
    return (np.minimum(255, c * np.array([.66, .47, .44]) + np.array([14, 0, 4])),
            np.minimum(255, c * 1.12 + np.array([24, 14, 6])))


def mixc(a, b, t):
    return tuple(float(x) * (1 - t) + float(y) * t for x, y in zip(rgb(a), rgb(b)))


DEF = dict(yaw=.55, jaw=1.0, chin=1.0, width=1.0, brow=.5, brow_slant=0.0, brow_gap=.0, eye=(70, 48, 30), eye_size=1.0,
           lash=0.0, nose_len=1.0, nose_w=1.0, hook=0.0, mouth_w=1.0, mood=0.0, lip=.5, hollow=.0, age=.0, bags=.0,
           blush=.0, scar=None, bad_eye=None, ear=True, neck=None, neck_w=.62, smile=0.0, stubble=0.0, lids=.45,
           kohl=0.0, cheek=0.0, ink=(40, 22, 22))


def face(P, cx, cy, R, sk, **kw):
    o = dict(DEF); o.update(kw)
    y = o['yaw']
    ss = P.ss
    ramp = skin_ramp(sk)
    x0 = cx + (.30 * y / .55) * R          # centre line of the face

    def U(dx, dy):
        return (cx + dx * R, cy + dy * R)

    def Ux(dx, dy):                       # relative to the face axis
        return (x0 + dx * R, cy + dy * R)

    mw = o['width']
    # ---- neck (drawn first, head overlaps it)
    if o['neck'] is not None:
        nb = o['neck']
        nw = o['neck_w'] * R
        nk = P.poly([(cx - nw * .95 + R * .06, cy + R * .35), (cx + nw * .72 + R * .06, cy + R * .35), (cx + nw * .85 + R * .1, nb),
                     (cx - nw * 1.15 + R * .0, nb)], smooth=False)
        P.shape(nk, sk, round=.9, ramp=ramp, edge=.3, tex=.02, k=.9)
        P.glaze(P.ell(cx + .15 * R, cy + .98 * R, .62 * R, .36 * R), (40, 14, 20), .55, R * .05, clip=nk)
    # ---- ear (near side)
    if o['ear']:
        e = P.ell(cx - .86 * R * mw, cy + .12 * R, .13 * R, .27 * R, rot=.12)
        P.shape(e, sk, round=.7, ramp=ramp, edge=.55, tex=.02)
        P.glaze(P.ell(cx - .85 * R * mw, cy + .14 * R, .06 * R, .15 * R, rot=.12), (70, 25, 20), .42, R * .02, clip=e)
    # ---- skull
    jw, ch = o['jaw'], o['chin']
    pts = [U(-.02, -1.14), U(.62 * mw, -.94), U(.94 * mw, -.42), U(.95 * mw, .16),
           U(.76 * mw * (.55 + .45 * jw), .66), (x0 + .22 * R, cy + 1.14 * R * ch),
           U(-.30 * jw, 1.02 * (.9 + .1 * ch)), U(-.70 * mw * jw, .64), U(-.93 * mw, -.06), U(-.82 * mw, -.74)]
    head = P.poly(pts)
    P.shape(head, sk, round=.95, ramp=ramp, edge=.6, tex=.025, k=1.05, bounce=.2)
    # cheek hollow / planes
    if o['hollow']:
        P.glaze(P.ell(x0 - .44 * R, cy + .58 * R, .2 * R, .26 * R, rot=-.3), (90, 30, 30), .30 * o['hollow'], R * .1, clip=head)
        P.glaze(P.ell(x0 + .5 * R, cy + .52 * R, .12 * R, .22 * R, rot=.2), (90, 30, 30), .22 * o['hollow'], R * .08, clip=head)
    if o['cheek']:
        P.glaze(P.ell(x0 - .5 * R, cy + .42 * R, .26 * R, .2 * R), (255, 235, 200), .22 * o['cheek'], R * .1, clip=head)
    if o['blush']:
        P.glaze(P.ell(x0 - .5 * R, cy + .46 * R, .24 * R, .16 * R), (225, 90, 80), .32 * o['blush'], R * .12, clip=head)
        P.glaze(P.ell(x0 + .52 * R, cy + .44 * R, .14 * R, .13 * R), (225, 90, 80), .22 * o['blush'], R * .10, clip=head)
    ink = o['ink']
    ye = cy - .03 * R
    es = o['eye_size'] * .9
    # ---- eye sockets
    en = (x0 - .40 * R, ye); ef = (x0 + .33 * R, ye + .015 * R)
    wn, wf = .205 * R * es, .150 * R * es
    for (ex, ey), w in ((en, wn), (ef, wf)):
        P.glaze(P.ell(ex, ey + .02 * R, w * 1.5, w * .95), (95, 38, 38), .38 + .1 * o['bags'], R * .06, clip=head)
        P.glaze(P.ell(ex - w * .15, ey - w * .85, w * 1.1, w * .5), (255, 230, 190), .12, R * .05, clip=head)
    # ---- nose (under the eyes in draw order so brow/eyes overlay it)
    nl, nw_ = o['nose_len'], o['nose_w']
    tip = Ux(.20 + .03 * nl, .40 * nl + .04)
    bridge0 = Ux(-.02, -.08)
    nose = P.cap(bridge0, tip, .042 * R * nw_, .085 * R * nw_)
    if o['hook']:
        nose |= P.ell(x0 + .08 * R, cy + .13 * R, .10 * R * nw_, .13 * R)
        nose |= P.cap(Ux(.07, .18), (tip[0] - .02 * R, tip[1] + .05 * R * o['hook']), .08 * R, .105 * R * nw_)
    ala = P.ell(x0 - .0 * R, cy + .43 * R * nl + .03 * R, .075 * R * nw_, .06 * R * nw_)
    ala2 = P.ell(x0 + .27 * R, cy + .385 * R * nl, .05 * R * nw_, .05 * R * nw_)
    nose_all = nose | ala | ala2
    P.shape(nose_all, mixc(sk, (255, 225, 190), .12), round=.7, ramp=ramp, edge=0.0, tex=.02, k=1.0, clip=head)
    # nostril + shadow under the nose
    P.glaze(P.ell(x0 + .07 * R, cy + .52 * R * nl + .02 * R, .09 * R * nw_, .035 * R), (50, 14, 14), .8, R * .015, clip=head)
    P.glaze(P.ell(x0 + .20 * R, cy + .58 * R * nl + .03 * R, .24 * R, .09 * R), (70, 22, 24), .35, R * .06, clip=head)
    P.glaze(P.line([Ux(.02, -.02), Ux(.18 + .03 * nl, .38 * nl)], .035 * R), (255, 235, 200), .3, R * .02, clip=head)
    # side shadow of the bridge (right of it)
    P.glaze(P.line([Ux(.08, -.02), Ux(.29, .36 * nl)], .1 * R), (90, 30, 30), .34, R * .04, clip=head)
    # ---- eyes
    def eye(ec, w, near, bad=False):
        ex, ey = ec
        sgn = 1 if near else -1                 # near eye: inner corner to the right (towards nose)
        inner = (ex + sgn * w, ey + .01 * R)
        outer = (ex - sgn * w * 1.05, ey - .02 * R)
        lid = o['lids']
        up = [outer, (ex - sgn * w * .45, ey - w * (.78 + .1 * lid)), (ex + sgn * w * .2, ey - w * (.88 + .1 * lid)), inner]
        lo = [inner, (ex + sgn * w * .1, ey + w * .50), (ex - sgn * w * .5, ey + w * .42), outer]
        eyem = P.poly(spline(up, False, 8) + spline(lo, False, 8)[1:-1], smooth=False)
        scl = (238, 228, 214) if not bad else (205, 205, 200)
        P.shape(eyem, scl, round=.5, edge=0, tex=0, k=.7, ramp=((150, 120, 118), (250, 244, 232)), clip=head)
        ir = w * .62
        icx = ex + (.16 if near else .22) * w
        icy = ey - w * .05
        iris = P.ell(icx, icy, ir, ir) & eyem
        ic = rgb(o['eye']) if not bad else np.array([150, 160, 160], np.float32)
        P.shape(iris, ic, round=.9, edge=0, tex=0, k=1.0, ramp=(ic * .45, np.minimum(255, ic * 1.5 + 30)), clip=eyem)
        pu = P.ell(icx + ir * .05, icy, ir * .42, ir * .42) & eyem
        P.glaze(pu, (14, 10, 12), .95, R * .005, clip=eyem)
        P.glaze(P.ell(icx - ir * .33, icy - ir * .38, ir * .22, ir * .22) & eyem, (255, 255, 255), .9, R * .004)
        if bad:
            P.glaze(eyem, (200, 215, 225), .5, R * .02)
        # upper-lid shade over the eye and lids
        P.glaze(P.ell(ex, ey - w * .62, w * 1.05, w * .42) & eyem, (50, 20, 22), .5, R * .02)
        lw = max(.9, R * .045)
        lidcol = ink if o['kohl'] == 0 else (18, 14, 26)
        P.ink(spline(up, False, 8), lw * (1 + .8 * o['kohl'] + .5 * o['lash']), lidcol, .95, .3, w1=lw * .55)
        P.ink(spline(lo, False, 8), lw * .55, mixc(sk, (70, 30, 30), .55), .55, .3)
        # crease above the lid
        P.ink([(outer[0] + sgn * w * .1, outer[1] - w * .35), (ex, ey - w * 1.25), (inner[0] - sgn * w * .1, inner[1] - w * .65)],
              max(.8, R * .03), (110, 50, 44), .35, .4, clip=head)
        if o['lash'] or o['kohl']:
            wing = (outer[0] - sgn * w * (.38 + .3 * o['kohl']), outer[1] - w * (.12 + .2 * o['kohl']))
            P.ink([outer, wing], lw * 1.3, (14, 10, 22), .95, .3, w1=lw * .3)
            if o['kohl']:
                P.ink(spline(lo, False, 8)[2:-1], lw * .9 * o['kohl'], (20, 14, 30), .7, .3)
    eye(en, wn, True, o['bad_eye'] == 'near')
    eye(ef, wf, False, o['bad_eye'] == 'far')
    # ---- brows
    bw = R * (.045 + .06 * o['brow'])
    bcol = o.get('brow_col', (50, 34, 26))
    sl = o['brow_slant']
    bg = o['brow_gap']
    P.ink([(x0 - .09 * R, ye - .21 * R - sl * .045 * R), (x0 - .34 * R, ye - .285 * R), (x0 - .62 * R, ye - .235 * R + sl * .05 * R)],
          bw * 1.45, bcol, .9, .5, clip=head, w1=bw * .7)
    P.ink([(x0 + .09 * R, ye - .21 * R - sl * .04 * R), (x0 + .30 * R, ye - .27 * R), (x0 + .52 * R, ye - .22 * R + sl * .04 * R)],
          bw * 1.2, bcol, .85, .5, clip=head, w1=bw * .6)
    # ---- mouth
    mo = o['mood']
    mx, my = x0 + .13 * R, cy + .745 * R
    hw = .27 * R * o['mouth_w']
    corner_l = (mx - hw, my + mo * .05 * R - o['smile'] * .035 * R)
    corner_r = (mx + hw * .88, my + mo * .05 * R - o['smile'] * .03 * R)
    lipc = mixc(sk, (170, 60, 62), .38 + .3 * o['lip'])
    # lips as shaded shapes
    upper = P.poly([corner_l, (mx - hw * .45, my - .07 * R), (mx + hw * .02, my - .045 * R), (mx + hw * .5, my - .06 * R), corner_r,
                    (mx + hw * .2, my + .012 * R), (mx - hw * .3, my + .01 * R)])
    lower = P.poly([corner_l, (mx - hw * .3, my + .01 * R), (mx + hw * .3, my + .014 * R), corner_r,
                    (mx + hw * .45, my + (.07 + .06 * o['lip']) * R), (mx, my + (.095 + .06 * o['lip']) * R), (mx - hw * .5, my + (.075 + .05 * o['lip']) * R)])
    P.shape(lower, lipc, round=.9, edge=0, tex=0, k=1.0, ramp=(np.array(lipc) * .55, np.minimum(255, np.array(lipc) * 1.25 + 25)), clip=head)
    P.shape(upper, tuple(np.array(lipc) * .86), round=.9, edge=0, tex=0, k=1.0, ramp=(np.array(lipc) * .45, np.array(lipc) * 1.1), clip=head)
    P.ink(spline([corner_l, (mx - hw * .5, my + .012 * R), (mx + hw * .15, my + .02 * R), corner_r], False, 8),
          max(.9, R * .035), (60, 18, 22), .9, .3, clip=head, w1=max(.9, R * .035))
    P.glaze(P.ell(mx + .02 * R, my + .165 * R, .22 * R, .06 * R), (80, 26, 28), .28, R * .05, clip=head)
    P.glaze(P.ell(mx - .08 * R, my + .063 * R, .1 * R, .018 * R), (255, 240, 225), .35, R * .015, clip=head)
    # philtrum / chin shading
    P.glaze(P.ell(mx + .05 * R, my - .18 * R, .06 * R, .1 * R), (90, 30, 30), .22, R * .03, clip=head)
    # ---- ageing
    ag = o['age']
    if ag > 0:
        wc = (110, 50, 44)
        a_ = .35 * ag
        P.ink([(x0 - .22 * R, cy + .46 * R), (x0 - .36 * R, cy + .62 * R), (mx - hw * 1.15, my - .02 * R)], max(.8, R * .03), wc, a_, .4, clip=head, w1=.6)
        P.ink([(x0 + .36 * R, cy + .43 * R), (x0 + .5 * R, cy + .56 * R), (mx + hw * 1.0, my - .03 * R)], max(.8, R * .028), wc, a_ * .8, .4, clip=head, w1=.6)
        for i in range(3):
            yy = cy - (.62 - i * .09) * R
            P.ink([(x0 - .52 * R, yy + .01 * R), (x0 - .1 * R, yy - .02 * R), (x0 + .35 * R, yy + .0)], max(.7, R * .022), wc, a_ * .7, .4, clip=head)
        for s_ in (-1, 0, 1):
            P.ink([(en[0] - wn * 1.1, ye + s_ * .05 * R), (en[0] - wn * 1.75, ye + s_ * .09 * R + .01 * R)], max(.7, R * .02), wc, a_ * .8, .4, clip=head)
    if o['bags']:
        for ec, w in ((en, wn), (ef, wf)):
            P.ink([(ec[0] - w * .8, ec[1] + w * .75), (ec[0], ec[1] + w * .95), (ec[0] + w * .8, ec[1] + w * .7)], max(.7, R * .025), (110, 50, 50), .32 * o['bags'], .4, clip=head)
    if o['scar']:
        sp = [(x0 + a * R, cy + b * R) for a, b in o['scar']]
        P.ink(sp, max(1.1, R * .045), (214, 140, 130), .75, .35, clip=head)
        P.ink([(a - R * .018, b + R * .018) for a, b in sp], max(.8, R * .02), (110, 40, 40), .55, .3, clip=head)
    if o['stubble']:
        low = P.ell(x0 - .05 * R, cy + .78 * R, .82 * R, .5 * R) & head
        P.glaze(low & ~P.ell(mx, my, hw * 1.3, .1 * R), (60, 44, 40), .22 * o['stubble'], R * .08, clip=head)
    return dict(head=head, x0=x0, en=en, ef=ef, mouth=(mx, my), hw=hw, tip=tip, ye=ye, R=R, cx=cx, cy=cy, chin=(x0 + .22 * R, cy + 1.14 * R * ch))
