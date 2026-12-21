"""Painterly numpy helpers shared by empire.py and map.py: multi-octave noise, anisotropic "brush" noise,
FFT gaussian blur, bilinear domain warp, hillshade. Original code (Pillow + numpy only), part of AgentInk."""
import math
import numpy as np
from PIL import Image


def smoothstep(a, e0, e1):
    t = np.clip((a - e0) / (e1 - e0), 0.0, 1.0)
    return t * t * (3.0 - 2.0 * t)


def lerp(a, b, t):
    return a + (b - a) * t


def gblur(a, s):
    """Gaussian blur through the FFT (edge padded); s is the sigma in pixels."""
    if s <= 0:
        return a.astype(np.float32)
    pad = int(3 * s) + 2
    p = np.pad(a, pad, mode="edge")
    h, w = p.shape
    fy = np.fft.fftfreq(h)[:, None]
    fx = np.fft.rfftfreq(w)[None, :]
    g = np.exp(-2 * (math.pi * s) ** 2 * (fx ** 2 + fy ** 2))
    r = np.fft.irfft2(np.fft.rfft2(p) * g, s=(h, w))
    return r[pad:-pad, pad:-pad].astype(np.float32)


def _grid_noise(rng, w, h, sx, sy):
    g = rng.standard_normal((int(h // sy) + 4, int(w // sx) + 4)).astype(np.float32)
    im = Image.fromarray(g, "F").resize((int((int(w // sx) + 4) * sx), int((int(h // sy) + 4) * sy)), Image.BICUBIC)
    a = np.asarray(im)
    return a[int(sy):int(sy) + h, int(sx):int(sx) + w]


def fbm(w, h, seed, scales, weights=None, aniso=1.0):
    """Sum of smooth noise octaves (bicubic upsampled white noise); unit variance. aniso > 1 stretches along x."""
    rng = np.random.default_rng(seed)
    weights = weights or [1.0 / (1.0 + 0.55 * i) for i in range(len(scales))]
    out = np.zeros((h, w), np.float32)
    for s, wt in zip(scales, weights):
        out += wt * _grid_noise(rng, w, h, max(1.0, s * aniso), max(1.0, s / aniso if aniso < 1 else s))
    return out / math.sqrt(sum(x * x for x in weights) * 0.3 + 1e-6) / 1.35


def brush(w, h, seed, angle, sx, sy):
    """Streaky noise (strokes of length sx and thickness sy) rotated by angle degrees."""
    rng = np.random.default_rng(seed)
    big = int(math.hypot(w, h)) + 8
    n = _grid_noise(rng, big, big, sx, sy)
    im = Image.fromarray(np.ascontiguousarray(n), "F").rotate(angle, Image.BICUBIC)
    a = np.asarray(im)
    y0, x0 = (big - h) // 2, (big - w) // 2
    r = a[y0:y0 + h, x0:x0 + w]
    return r / (r.std() + 1e-6)


def warp(a, dx, dy):
    """Sample array a at (x+dx, y+dy) bilinearly."""
    h, w = a.shape
    yy, xx = np.mgrid[0:h, 0:w].astype(np.float32)
    x = np.clip(xx + dx, 0, w - 1.001)
    y = np.clip(yy + dy, 0, h - 1.001)
    x0, y0 = x.astype(np.int32), y.astype(np.int32)
    fx, fy = x - x0, y - y0
    return (a[y0, x0] * (1 - fx) * (1 - fy) + a[y0, x0 + 1] * fx * (1 - fy)
            + a[y0 + 1, x0] * (1 - fx) * fy + a[y0 + 1, x0 + 1] * fx * fy)


def hillshade(height, z=8.0, light=(-0.55, -0.55, 0.63)):
    gy, gx = np.gradient(height)
    nx, ny = -z * gx, -z * gy
    inv = 1.0 / np.sqrt(nx * nx + ny * ny + 1)
    return (nx * light[0] + ny * light[1] + light[2]) * inv / light[2]


def up(a, w, h, mode=Image.BICUBIC):
    return np.asarray(Image.fromarray(a.astype(np.float32), "F").resize((w, h), mode))


def mix(col, other, a):
    """col, other: (h, w, 3) or (3,) float; a: (h, w) alpha."""
    return col + (other - col) * a[..., None]
