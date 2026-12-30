import { Application, Container, Graphics, Sprite, Text, TextStyle, Texture } from '/assets/vendor/pixi.min.js';

const ASSET_URLS = {
  terrain: '/assets/img/scout-terrain.jpg',
  camp: '/assets/sprites/library.png',
  tent: '/assets/sprites/scout-tent.png',
  scout: '/assets/sprites/scout-character.png',
};

const PALETTES = {
  light: {
    bg: 0x5c843c,
    terrainTint: 0xffffff,
    twilightOverlay: 0x000000,
    twilightAlpha: 0,
    frameOuter: 0x6b4e2e,
    frameInner: 0xd8c394,
    dirtBase: 0x7c5a34,
    dirtPad: 0xa68356,
    dirtStone: 0xd9c293,
    trailDone: 0xdba63f,
    trailDoneDot: 0x3d5c2b,
    trailActive: 0x6f58a8,
    trailPending: 0x8f7750,
    nodePendingFill: 0xf4ead2,
    nodePendingStroke: 0x6f5332,
    nodeActiveFill: 0xebe3f5,
    nodeActiveStroke: 0x56467f,
    nodeDoneFill: 0xc2d896,
    nodeDoneStroke: 0x325021,
    nodeBlockedFill: 0xf8dcd2,
    nodeBlockedStroke: 0x9e311f,
    fogFill: 0xf4eedc,
    fogAlpha: 0.56,
    ink: 0x2c2a1d,
    mutedInk: 0x544b34,
    gold: 0xdba63f,
    goldBright: 0xfbe08a,
    lantern: 0xf7c95c,
    waterGlint: 0xe6f7ff,
    dust: 0xcbb083,
    scoutCloak: 0x3d5c2b,
    scoutHood: 0x2b421e,
    scoutTrim: 0xdba63f,
    bubbleBg: 0xfdf8ea,
    bubbleBorder: 0x6e5332,
    hudBg: 0xfbf4e1,
    hudBorder: 0x6e5332,
    woodPost: 0x7b5431,
    woodPostDark: 0x4b3119,
  },
  dark: {
    bg: 0x1b2615,
    terrainTint: 0x8fa39a,
    twilightOverlay: 0x0b1414,
    twilightAlpha: 0.34,
    frameOuter: 0x5a5036,
    frameInner: 0x3c432d,
    dirtBase: 0x453521,
    dirtPad: 0x5c482e,
    dirtStone: 0x8d7b5a,
    trailDone: 0xeab954,
    trailDoneDot: 0xa9d066,
    trailActive: 0xc3b5ea,
    trailPending: 0x6f6750,
    nodePendingFill: 0x2a2f20,
    nodePendingStroke: 0x9c9272,
    nodeActiveFill: 0x3a3054,
    nodeActiveStroke: 0xc7baf0,
    nodeDoneFill: 0x314a22,
    nodeDoneStroke: 0xa9d066,
    nodeBlockedFill: 0x4e2623,
    nodeBlockedStroke: 0xf29a88,
    fogFill: 0x2b362d,
    fogAlpha: 0.62,
    ink: 0xf2ead2,
    mutedInk: 0xc4ba9b,
    gold: 0xeab954,
    goldBright: 0xffe494,
    lantern: 0xffd773,
    waterGlint: 0x9bd2ea,
    dust: 0x8a795c,
    scoutCloak: 0x7aa448,
    scoutHood: 0x4d702a,
    scoutTrim: 0xeab954,
    bubbleBg: 0x24281b,
    bubbleBorder: 0x8e866a,
    hudBg: 0x202518,
    hudBorder: 0x797254,
    woodPost: 0x5e4126,
    woodPostDark: 0x312011,
  },
};

function currentPalette() {
  const theme = document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
  return PALETTES[theme];
}

function prefersReducedMotion() {
  return Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches);
}

function hashSeed(str) {
  let h = 2166136261;
  for (let i = 0; i < str.length; i += 1) {
    h ^= str.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function seededRand(seed) {
  let s = seed || 1337;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 4294967296;
  };
}

function clamp(v, min, max) {
  return Math.max(min, Math.min(max, v));
}

function truncate(text, max) {
  const s = String(text ?? '').trim();
  if (s.length <= max) return s;
  return `${s.slice(0, Math.max(1, max - 1))}…`;
}

async function loadImageTexture(url) {
  const img = new Image();
  img.decoding = 'async';
  img.src = url;
  await img.decode();
  const offscreen = document.createElement('canvas');
  offscreen.width = img.naturalWidth || img.width;
  offscreen.height = img.naturalHeight || img.height;
  const ctx = offscreen.getContext('2d');
  if (!ctx) return null;
  ctx.drawImage(img, 0, 0);
  return Texture.from(offscreen);
}

export class ScoutPixiMap {
  constructor(hostEl, { onSelectWaypoint } = {}) {
    this.hostEl = hostEl;
    this.onSelectWaypoint = onSelectWaypoint || (() => {});
    this.app = null;
    this.initPromise = null;
    this.destroyed = false;
    this.paused = false;
    this.expedition = null;
    this.selectedWaypointId = null;
    this.width = 760;
    this.height = 440;
    this.time = 0;

    this.layers = {};
    this.textures = {
      terrain: null,
      camp: null,
      tent: null,
      scout: null,
    };

    this.scoutPos = { x: 112, y: 240 };
    this.scoutTarget = { x: 112, y: 240 };
    this.scoutInspectX = null;
    this.scoutFacing = 1;
    this.scoutWalking = false;
    this.dustTimer = 0;

    this.pulseNodes = [];
    this.lanternGlows = [];
    this.fogClusters = [];
    this.fireflies = [];
    this.waterGlints = [];
    this.dustParticles = [];
    this.compassNeedle = null;
    this.scoutRoot = null;
    this.scoutBody = null;
    this.scoutShadow = null;
    this.scoutLanternGlow = null;
    this.bubbleContainer = null;
    this.terrainTransform = { x: 0, y: 0, w: 760, h: 440 };
    this.resizeObserver = null;
  }

  async ensureInit() {
    if (this.destroyed) return false;
    if (this.app) return true;
    if (this.initPromise) return this.initPromise;

    this.initPromise = (async () => {
      const rect = this.hostEl.getBoundingClientRect();
      this.width = Math.max(320, Math.round(rect.width || 760));
      this.height = Math.max(300, Math.round(rect.height || 440));

      const app = new Application();
      await app.init({
        width: this.width,
        height: this.height,
        preference: 'webgl',
        backgroundAlpha: 0,
        antialias: true,
        resolution: Math.min(window.devicePixelRatio || 1, 2),
        autoDensity: true,
      });

      if (this.destroyed) {
        app.destroy(true);
        return false;
      }

      this.app = app;
      this.hostEl.replaceChildren(app.canvas);
      app.canvas.setAttribute('role', 'img');
      app.canvas.setAttribute('aria-label', 'Animated RPG village-style Scout research expedition map');

      this.layers.terrain = new Container();
      this.layers.trails = new Container();
      this.layers.groundFx = new Container();
      this.layers.world = new Container();
      this.layers.world.sortableChildren = true;
      this.layers.fog = new Container();
      this.layers.fx = new Container();
      this.layers.hud = new Container();

      app.stage.addChild(
        this.layers.terrain,
        this.layers.trails,
        this.layers.groundFx,
        this.layers.world,
        this.layers.fog,
        this.layers.fx,
        this.layers.hud,
      );

      this.buildScoutActor();
      this.buildFireflies();

      app.ticker.add((ticker) => this.tick(ticker.deltaMS / 1000));

      if (typeof ResizeObserver !== 'undefined') {
        this.resizeObserver = new ResizeObserver(() => this.handleResize());
        this.resizeObserver.observe(this.hostEl);
      }

      this.redrawAll(true);
      if (this.paused) {
        app.ticker.stop();
      }
      void this.loadAssets();
      return true;
    })();

    return this.initPromise;
  }

  setPaused(paused) {
    this.paused = Boolean(paused);
    if (!this.app?.ticker) return;
    if (this.paused) this.app.ticker.stop();
    else this.app.ticker.start();
  }

  async loadAssets() {
    const entries = Object.entries(ASSET_URLS);
    const results = await Promise.allSettled(
      entries.map(async ([key, url]) => {
        const tex = await loadImageTexture(url);
        return [key, tex];
      }),
    );

    if (this.destroyed || !this.app) return;

    let anyLoaded = false;
    for (const res of results) {
      if (res.status === 'fulfilled' && res.value[1]) {
        this.textures[res.value[0]] = res.value[1];
        anyLoaded = true;
      }
    }

    if (anyLoaded) {
      this.buildScoutActor();
      this.redrawAll(false);
    }
  }

  handleResize() {
    if (!this.app || this.destroyed) return;
    const rect = this.hostEl.getBoundingClientRect();
    const w = Math.max(320, Math.round(rect.width));
    const h = Math.max(300, Math.round(rect.height));
    if (w === this.width && h === this.height) return;
    this.width = w;
    this.height = h;
    this.app.renderer.resize(w, h);
    this.redrawAll(true);
  }

  setExpedition(expedition, selectedWaypointId = null) {
    const prevId = this.expedition?.id;
    this.expedition = expedition || null;
    this.selectedWaypointId = selectedWaypointId;
    if (!this.app) return;
    this.redrawAll(prevId !== expedition?.id);
  }

  refreshTheme() {
    if (!this.app) return;
    this.buildScoutActor();
    this.buildFireflies();
    this.redrawAll(false);
  }

  campPoint() {
    return {
      x: Math.round(this.width * 0.1),
      y: Math.round(this.height * 0.48),
    };
  }

  waypointPoint(wp) {
    const padX = Math.max(54, Math.round(this.width * 0.08));
    const padY = Math.max(56, Math.round(this.height * 0.14));
    const usableW = Math.max(120, this.width - padX * 2);
    const usableH = Math.max(120, this.height - padY * 2);
    const nx = clamp(Number(wp.x ?? 0.5), 0.16, 0.89);
    const ny = clamp(Number(wp.y ?? 0.5), 0.18, 0.8);
    return {
      x: Math.round(padX + nx * usableW),
      y: Math.round(padY + ny * usableH),
    };
  }

  computeScoutTarget() {
    const camp = this.campPoint();
    const exp = this.expedition;
    if (!exp || !Array.isArray(exp.waypoints) || exp.waypoints.length === 0) {
      return { x: camp.x + 50, y: camp.y + 18, lookX: camp.x };
    }

    const focusWp =
      exp.waypoints.find((w) => w.status === 'active') ||
      exp.waypoints.find((w) => w.status === 'blocked') ||
      [...exp.waypoints].reverse().find((w) => w.status === 'done');

    if (focusWp) {
      const p = this.waypointPoint(focusWp);
      const others = [
        camp,
        ...exp.waypoints.filter((w) => w.id !== focusWp.id).map((w) => this.waypointPoint(w)),
      ];
      // Pick the cleanest standing spot beside the field camp, farthest from neighboring waypoints/labels
      const offsets = [
        [-48, 18],
        [48, 18],
        [-50, 4],
        [50, 4],
      ];
      let best = null;
      let bestScore = -Infinity;
      for (const [ox, oy] of offsets) {
        const cx = clamp(p.x + ox, 44, this.width - 44);
        const cy = clamp(p.y + oy, 88, this.height - 44);
        let minNeighbor = Infinity;
        for (const o of others) {
          // Account for speech bubble hovering above Scout head (-72px)
          const dFeet = Math.hypot(cx - o.x, cy - o.y);
          const dBubble = Math.hypot(cx - o.x, cy - 68 - (o.y + 20));
          minNeighbor = Math.min(minNeighbor, dFeet, dBubble);
        }
        const edgeMargin = Math.min(cx, this.width - cx, cy - 64, this.height - cy);
        const score = minNeighbor + Math.min(edgeMargin, 60) * 0.5;
        if (score > bestScore) {
          bestScore = score;
          best = { x: cx, y: cy, lookX: p.x };
        }
      }
      if (best) return best;
    }

    return { x: camp.x + 52, y: camp.y + 16, lookX: camp.x + 120 };
  }

  redrawAll(snapScout = false) {
    if (!this.app) return;
    const pal = currentPalette();
    const exp = this.expedition;

    this.drawTerrain(pal);
    this.drawTrailsAndLandmarks(pal, exp);
    this.drawHud(pal, exp);

    const target = this.computeScoutTarget();
    this.scoutTarget = { x: target.x, y: target.y };
    this.scoutInspectX = target.lookX;
    if (snapScout || prefersReducedMotion()) {
      this.scoutPos.x = target.x;
      this.scoutPos.y = target.y;
      if (this.scoutInspectX != null) {
        this.scoutFacing = this.scoutInspectX >= this.scoutPos.x ? 1 : -1;
      }
    }

    this.updateBubble(pal, exp);
    this.positionScoutActor();
  }

  drawTerrain(pal) {
    const layer = this.layers.terrain;
    layer.removeChildren();
    this.layers.groundFx.removeChildren();
    this.waterGlints = [];

    const w = this.width;
    const h = this.height;

    const baseBg = new Graphics();
    baseBg.rect(0, 0, w, h).fill(pal.bg);
    layer.addChild(baseBg);

    if (this.textures.terrain) {
      const sp = new Sprite(this.textures.terrain);
      const scale = Math.max(w / sp.texture.width, h / sp.texture.height);
      const sw = sp.texture.width * scale;
      const sh = sp.texture.height * scale;
      sp.width = sw;
      sp.height = sh;
      sp.x = Math.round((w - sw) / 2);
      sp.y = Math.round((h - sh) / 2);
      sp.tint = pal.terrainTint;
      layer.addChild(sp);
      this.terrainTransform = { x: sp.x, y: sp.y, w: sw, h: sh };
    } else {
      // Fallback cozy forest meadow while image decodes
      const fallback = new Graphics();
      fallback.ellipse(w * 0.5, h * 0.52, w * 0.44, h * 0.36).fill({ color: 0x76a24c, alpha: 0.7 });
      layer.addChild(fallback);
      this.terrainTransform = { x: 0, y: 0, w, h };
    }

    if (pal.twilightAlpha > 0) {
      const veil = new Graphics();
      veil.rect(0, 0, w, h).fill({ color: pal.twilightOverlay, alpha: pal.twilightAlpha });
      layer.addChild(veil);
    }

    // Subtle wooden/parchment frame inside stage border
    const frame = new Graphics();
    frame.roundRect(1, 1, w - 2, h - 2, 7).stroke({ width: 2, color: pal.frameOuter, alpha: 0.65 });
    frame.roundRect(5, 5, w - 10, h - 10, 5).stroke({ width: 1, color: pal.frameInner, alpha: 0.35 });
    layer.addChild(frame);

    // Subtle animated sparkles on the lower-right pixel-art creek
    const creekPoints = [
      [0.49, 0.91],
      [0.53, 0.86],
      [0.58, 0.82],
      [0.68, 0.74],
      [0.73, 0.71],
      [0.77, 0.7],
    ];
    creekPoints.forEach(([rx, ry], idx) => {
      const gx = this.terrainTransform.x + rx * this.terrainTransform.w;
      const gy = this.terrainTransform.y + ry * this.terrainTransform.h;
      if (gx < 16 || gx > w - 16 || gy < 16 || gy > h - 16) return;
      const glint = new Graphics();
      glint.roundRect(-4, -1, 8, 2, 1).fill({ color: pal.waterGlint, alpha: 0.72 });
      glint.x = gx;
      glint.y = gy;
      this.layers.groundFx.addChild(glint);
      this.waterGlints.push({ node: glint, baseX: gx, phase: idx * 1.15 });
    });
  }

  drawTrailsAndLandmarks(pal, exp) {
    this.layers.trails.removeChildren();
    this.layers.fog.removeChildren();

    // Keep Scout actor inside world layer while clearing previous landmarks
    const keepScout = this.scoutRoot;
    this.layers.world.removeChildren();
    if (keepScout) {
      this.layers.world.addChild(keepScout);
    }

    this.pulseNodes = [];
    this.lanternGlows = [];
    this.fogClusters = [];

    const camp = this.campPoint();
    this.drawScholarCamp(pal, camp);

    if (!exp || !Array.isArray(exp.waypoints) || exp.waypoints.length === 0) {
      return;
    }

    const trailG = new Graphics();
    const seed = hashSeed(exp.id || exp.topic || 'agentink-scout');
    const rand = seededRand(seed);
    const points = [camp, ...exp.waypoints.map((wp) => this.waypointPoint(wp))];

    for (let i = 0; i < exp.waypoints.length; i += 1) {
      const from = points[i];
      const to = points[i + 1];
      const wp = exp.waypoints[i];
      const bend = i % 2 === 0 ? -18 : 18;
      this.drawFootpathArc(trailG, pal, from, to, wp.status, bend, rand);
    }
    this.layers.trails.addChild(trailG);

    exp.waypoints.forEach((wp, idx) => {
      const pt = points[idx + 1];
      if (wp.status === 'pending') {
        this.drawFogCluster(pal, pt, idx);
      }
      this.drawWaypointNode(pal, wp, pt, idx);
    });
  }

  drawFootpathArc(g, pal, from, to, status, bend, rand) {
    const mx = (from.x + to.x) / 2;
    const my = (from.y + to.y) / 2 + bend;
    const dist = Math.hypot(to.x - from.x, to.y - from.y);
    const steps = Math.max(9, Math.floor(dist / 13));

    // Soft packed-earth footpath bed under stepping stones
    const bedAlpha = status === 'pending' ? 0.24 : 0.42;
    g.moveTo(from.x, from.y + 4)
      .quadraticCurveTo(mx, my + 4, to.x, to.y + 4)
      .stroke({ width: 13, color: pal.dirtBase, alpha: bedAlpha, cap: 'round' });

    g.moveTo(from.x, from.y + 3)
      .quadraticCurveTo(mx, my + 3, to.x, to.y + 3)
      .stroke({ width: 7, color: pal.dirtPad, alpha: bedAlpha * 0.9, cap: 'round' });

    // Stepping stones & progress trail markers
    for (let i = 1; i < steps; i += 1) {
      const t = i / steps;
      const omt = 1 - t;
      const x = omt * omt * from.x + 2 * omt * t * mx + t * t * to.x;
      const y = omt * omt * from.y + 2 * omt * t * my + t * t * to.y + 3;
      const jitterX = (rand() - 0.5) * 3.2;
      const jitterY = (rand() - 0.5) * 2.2;

      if (status === 'done') {
        g.ellipse(x + jitterX, y + jitterY, 4.4, 2.7)
          .fill({ color: pal.dirtStone, alpha: 0.92 })
          .stroke({ width: 1, color: pal.dirtBase, alpha: 0.7 });
        if (i % 2 === 0) {
          g.circle(x, y, 2.2).fill({ color: pal.trailDone, alpha: 0.95 });
        }
      } else if (status === 'active') {
        g.ellipse(x + jitterX, y + jitterY, 4.2, 2.5)
          .fill({ color: pal.dirtStone, alpha: 0.82 })
          .stroke({ width: 1, color: pal.dirtBase, alpha: 0.65 });
        if (i % 2 === 0) {
          g.circle(x, y, 2.6).fill({ color: pal.trailActive, alpha: 0.95 });
          g.circle(x, y, 1.1).fill({ color: pal.goldBright, alpha: 0.95 });
        }
      } else {
        g.ellipse(x + jitterX, y + jitterY, 3.1, 1.9).fill({
          color: pal.trailPending,
          alpha: 0.56,
        });
      }
    }
  }

  drawScholarCamp(pal, camp) {
    const node = new Container();
    node.x = camp.x;
    node.y = camp.y;
    node.zIndex = Math.round(camp.y);

    // Cozy earth clearing & building shadow
    const pad = new Graphics();
    pad.ellipse(0, 6, 36, 15).fill({ color: pal.dirtPad, alpha: 0.55 });
    pad.ellipse(0, 8, 30, 11).fill({ color: 0x000000, alpha: 0.28 });
    node.addChild(pad);

    // Warm window/lantern glow
    const glow = new Graphics();
    glow.circle(6, -12, 22).fill({ color: pal.lantern, alpha: 0.16 });
    node.addChild(glow);
    this.lanternGlows.push({ node: glow, baseAlpha: 0.85, phase: 0.4 });

    if (this.textures.camp) {
      const sp = new Sprite(this.textures.camp);
      sp.anchor.set(0.5, 0.84);
      const targetW = 78;
      const ratio = sp.texture.height / Math.max(1, sp.texture.width);
      sp.width = targetW;
      sp.height = Math.round(targetW * ratio);
      sp.y = 8;
      node.addChild(sp);
    } else {
      const fallback = new Graphics();
      fallback.poly([0, -24, -20, 8, 20, 8]).fill(pal.scoutCloak).stroke({ width: 1.5, color: pal.ink });
      node.addChild(fallback);
    }

    const plate = this.makeNameplate(pal, 'Scholar Camp', false);
    plate.y = 14;
    node.addChild(plate);

    this.layers.world.addChild(node);
  }

  drawFogCluster(pal, pt, idx) {
    const fog = new Container();
    fog.x = pt.x;
    fog.y = pt.y - 6;
    const g = new Graphics();
    g.ellipse(-18, -4, 24, 15).fill({ color: pal.fogFill, alpha: pal.fogAlpha * 0.72 });
    g.ellipse(16, -2, 22, 14).fill({ color: pal.fogFill, alpha: pal.fogAlpha * 0.65 });
    g.ellipse(0, 8, 28, 14).fill({ color: pal.fogFill, alpha: pal.fogAlpha * 0.62 });
    fog.addChild(g);
    this.layers.fog.addChild(fog);
    this.fogClusters.push({ node: fog, baseX: pt.x, phase: idx * 1.4 });
  }

  makeNameplate(pal, text, highlighted) {
    const wrap = new Container();
    const label = new Text({
      text,
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 10.5,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    label.anchor.set(0.5, 0.5);

    const pillW = Math.max(58, Math.round(label.width + 14));
    const pillH = 20;

    const bg = new Graphics();
    bg.roundRect(-pillW / 2, 1, pillW, pillH, 7).fill({ color: 0x000000, alpha: 0.24 });
    bg.roundRect(-pillW / 2, 0, pillW, pillH, 7)
      .fill({ color: pal.bubbleBg, alpha: 0.94 })
      .stroke({ width: highlighted ? 1.8 : 1.2, color: highlighted ? pal.gold : pal.bubbleBorder });

    label.y = pillH / 2;
    wrap.addChild(bg, label);
    return wrap;
  }

  drawWaypointNode(pal, wp, pt, idx) {
    const container = new Container();
    container.x = pt.x;
    container.y = pt.y;
    container.zIndex = Math.round(pt.y);
    container.eventMode = 'static';
    container.cursor = 'pointer';
    container.on('pointertap', () => this.onSelectWaypoint(wp.id));

    const isSelected = wp.id === this.selectedWaypointId;
    const isDiscovered = wp.status !== 'pending';

    let fill = pal.nodePendingFill;
    let stroke = pal.nodePendingStroke;
    if (wp.status === 'active') {
      fill = pal.nodeActiveFill;
      stroke = pal.nodeActiveStroke;
    } else if (wp.status === 'done') {
      fill = pal.nodeDoneFill;
      stroke = pal.nodeDoneStroke;
    } else if (wp.status === 'blocked') {
      fill = pal.nodeBlockedFill;
      stroke = pal.nodeBlockedStroke;
    }

    // Ground clearing & shadow
    const ground = new Graphics();
    ground.ellipse(0, 5, isDiscovered ? 30 : 21, isDiscovered ? 12 : 9).fill({
      color: pal.dirtPad,
      alpha: isDiscovered ? 0.52 : 0.36,
    });
    if (isSelected) {
      ground
        .ellipse(0, 5, isDiscovered ? 34 : 24, isDiscovered ? 14 : 11)
        .stroke({ width: 2.5, color: pal.gold, alpha: 0.96 });
      ground
        .ellipse(0, 5, isDiscovered ? 37 : 27, isDiscovered ? 16 : 13)
        .stroke({ width: 1.2, color: pal.goldBright, alpha: 0.6 });
    }
    ground.ellipse(0, 6, isDiscovered ? 24 : 14, isDiscovered ? 9 : 6).fill({ color: 0x000000, alpha: 0.25 });
    container.addChild(ground);

    if (wp.status === 'active' || wp.status === 'blocked') {
      const pulse = new Graphics();
      pulse.ellipse(0, 5, 34, 15).stroke({ width: 2.2, color: stroke, alpha: 0.72 });
      container.addChild(pulse);
      this.pulseNodes.push({ node: pulse, phase: idx * 0.9 });
    }

    const visual = new Container();
    container.addChild(visual);

    if (isDiscovered && this.textures.tent) {
      const tentGlow = new Graphics();
      tentGlow.circle(10, -4, wp.status === 'active' ? 22 : 15).fill({
        color: wp.status === 'blocked' ? pal.nodeBlockedStroke : pal.lantern,
        alpha: wp.status === 'active' ? 0.34 : 0.2,
      });
      visual.addChild(tentGlow);
      this.lanternGlows.push({ node: tentGlow, baseAlpha: 0.85, phase: idx * 1.3 });

      const sp = new Sprite(this.textures.tent);
      sp.anchor.set(0.5, 0.8);
      const targetW = wp.status === 'active' ? 68 : 60;
      const ratio = sp.texture.height / Math.max(1, sp.texture.width);
      sp.width = targetW;
      sp.height = Math.round(targetW * ratio);
      sp.y = 7;
      if (wp.status === 'blocked') {
        sp.tint = 0xffd8cc;
      }
      visual.addChild(sp);
    } else {
      // Cozy wooden RPG signpost / trail marker for unexplored pending waypoints
      const post = new Graphics();
      post.roundRect(-2.5, -24, 5, 30, 1.5).fill(pal.woodPost).stroke({ width: 1.2, color: pal.woodPostDark });
      post
        .poly([-14, -22, 12, -22, 17, -15, 12, -8, -14, -8])
        .fill(fill)
        .stroke({ width: 1.5, color: stroke });
      post.circle(0, 5, 4).fill({ color: pal.dirtStone, alpha: 0.75 });
      visual.addChild(post);
    }

    // Status crest badge
    const crestX = isDiscovered ? -22 : 0;
    const crestY = isDiscovered ? -24 : -15;
    if (isDiscovered) {
      const crest = new Graphics();
      crest.circle(crestX, crestY, 10).fill(fill).stroke({ width: 1.8, color: stroke });
      visual.addChild(crest);
    }

    const glyphText =
      wp.status === 'done'
        ? '✓'
        : wp.status === 'blocked'
          ? '!'
          : wp.status === 'active'
            ? '✦'
            : String(idx + 1);
    const glyph = new Text({
      text: glyphText,
      style: new TextStyle({
        fontFamily: 'Vollkorn, Georgia, serif',
        fontSize: isDiscovered ? 11.5 : 11,
        fontWeight: '700',
        fill: stroke,
      }),
    });
    glyph.anchor.set(0.5);
    glyph.x = crestX;
    glyph.y = crestY;
    visual.addChild(glyph);

    // Source count medallion
    if (wp.sources_count > 0) {
      const bx = isDiscovered ? 14 : 11;
      const by = isDiscovered ? -32 : -27;
      const badge = new Graphics();
      badge.roundRect(bx, by, 24, 15, 7.5).fill(pal.gold).stroke({ width: 1.2, color: 0x2c2a1d });
      visual.addChild(badge);
      const bTxt = new Text({
        text: String(wp.sources_count),
        style: new TextStyle({
          fontFamily: 'Nunito, system-ui, sans-serif',
          fontSize: 9.5,
          fontWeight: '800',
          fill: 0x2c2a1d,
        }),
      });
      bTxt.anchor.set(0.5);
      bTxt.x = bx + 12;
      bTxt.y = by + 7.5;
      visual.addChild(bTxt);
    }

    // Subtle hover zoom matching Village buildings
    container.on('pointerover', () => {
      if (!prefersReducedMotion()) {
        visual.scale.set(1.06);
      }
    });
    container.on('pointerout', () => {
      visual.scale.set(1);
    });

    // Crisp Settlers-style nameplate below
    const plate = this.makeNameplate(pal, truncate(wp.title, 20), isSelected);
    plate.y = 14;
    container.addChild(plate);

    this.layers.world.addChild(container);
  }

  buildScoutActor() {
    if (!this.layers.world) return;
    if (this.scoutRoot && this.scoutRoot.parent) {
      this.scoutRoot.parent.removeChild(this.scoutRoot);
    }
    if (this.bubbleContainer && this.bubbleContainer.parent) {
      this.bubbleContainer.parent.removeChild(this.bubbleContainer);
    }

    const pal = currentPalette();

    const root = new Container();
    const shadow = new Graphics();
    shadow.ellipse(0, 1, 16, 6).fill({ color: 0x000000, alpha: 0.34 });
    root.addChild(shadow);
    this.scoutShadow = shadow;

    const body = new Container();
    root.addChild(body);
    this.scoutBody = body;

    // Warm glowing lantern aura anchored right at the staff lantern tip
    const glow = new Graphics();
    glow.circle(17, -34, 22).fill({ color: pal.lantern, alpha: 0.24 });
    glow.circle(17, -34, 11).fill({ color: pal.lantern, alpha: 0.45 });
    body.addChild(glow);
    this.scoutLanternGlow = glow;

    if (this.textures.scout) {
      const sp = new Sprite(this.textures.scout);
      sp.anchor.set(0.47, 0.94);
      const targetH = 66;
      const ratio = sp.texture.width / Math.max(1, sp.texture.height);
      sp.height = targetH;
      sp.width = Math.round(targetH * ratio);
      sp.y = 2;
      body.addChild(sp);
    } else {
      // Clean fallback while sprite decodes
      const fallback = new Graphics();
      fallback.moveTo(11, -30).lineTo(14, 0).stroke({ width: 2.4, color: pal.woodPost, cap: 'round' });
      fallback.circle(15, -24, 4).fill(pal.lantern).stroke({ width: 1, color: pal.ink });
      fallback.poly([0, -28, -12, 0, 11, 0]).fill(pal.scoutCloak).stroke({ width: 1.5, color: pal.ink });
      fallback.circle(0, -32, 8).fill(pal.scoutHood).stroke({ width: 1.5, color: pal.ink });
      body.addChild(fallback);
    }

    this.scoutRoot = root;
    this.layers.world.addChild(root);

    this.bubbleContainer = new Container();
    this.layers.hud.addChild(this.bubbleContainer);
  }

  updateBubble(pal, exp) {
    if (!this.bubbleContainer) return;
    this.bubbleContainer.removeChildren();
    if (!exp) return;

    const active = exp.waypoints?.find((w) => w.status === 'active');
    const latestNote = exp.journal?.[exp.journal.length - 1]?.message;
    let msg = '';
    if (exp.status === 'running' && active) {
      msg = `Exploring: ${truncate(active.title, 22)}`;
    } else if (exp.status === 'done') {
      msg = 'Report ready!';
    } else if (exp.status === 'paused') {
      msg = 'Need decision';
    } else if (exp.status === 'planned') {
      msg = 'Ready to depart';
    } else if (latestNote) {
      msg = truncate(latestNote, 26);
    }
    if (!msg) return;

    const txt = new Text({
      text: msg,
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 10.5,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    txt.anchor.set(0.5);
    const bw = Math.max(76, Math.round(txt.width + 18));
    const bh = 23;

    const bg = new Graphics();
    bg.roundRect(-bw / 2, -bh / 2 + 2, bw, bh, 8).fill({ color: 0x000000, alpha: 0.24 });
    bg.roundRect(-bw / 2, -bh / 2, bw, bh, 8)
      .fill({ color: pal.bubbleBg, alpha: 0.97 })
      .stroke({ width: 1.3, color: pal.bubbleBorder });
    bg.poly([-5, bh / 2, 5, bh / 2, 0, bh / 2 + 6])
      .fill(pal.bubbleBg)
      .stroke({ width: 1.2, color: pal.bubbleBorder });
    bg.rect(-5, bh / 2 - 2, 10, 3).fill(pal.bubbleBg);
    this.bubbleContainer.addChild(bg, txt);
  }

  buildFireflies() {
    if (!this.layers.fx) return;
    this.layers.fx.removeChildren();
    this.fireflies = [];
    this.dustParticles = [];
    const pal = currentPalette();
    const isDark = document.documentElement.dataset.theme === 'dark';
    const count = isDark ? 14 : 9;
    for (let i = 0; i < count; i += 1) {
      const dot = new Graphics();
      dot.circle(0, 0, isDark ? 4.2 : 3.2).fill({ color: pal.lantern, alpha: 0.22 });
      dot.circle(0, 0, isDark ? 2.0 : 1.7).fill({ color: pal.goldBright, alpha: 0.85 });
      this.layers.fx.addChild(dot);
      this.fireflies.push({
        node: dot,
        bx: 0.1 + ((i * 0.17) % 0.82),
        by: 0.16 + ((i * 0.23) % 0.68),
        phase: i * 1.19,
      });
    }
  }

  drawHud(pal, exp) {
    // Preserve speech bubble while redrawing static HUD cartouche and compass
    const bubble = this.bubbleContainer;
    this.layers.hud.removeChildren();

    // Compact Settlers-style frosted parchment title plaque (top-left)
    const titleLabel = exp ? truncate(exp.topic, 34) : 'Scout Map — select or create an expedition';
    const subLabel = exp
      ? `Scholar → Scout · ${exp.runtime_mode === 'api' ? 'API Runner (INK-7)' : `Rex CLI (${exp.profile || 'agy'})`}`
      : 'Click “New Expedition” to have the Scholar chart a research trail';

    const titleText = new Text({
      text: titleLabel,
      style: new TextStyle({
        fontFamily: 'Vollkorn, Georgia, serif',
        fontSize: 13.5,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    const subText = new Text({
      text: subLabel,
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 10.5,
        fontWeight: '600',
        fill: pal.mutedInk,
      }),
    });

    const plaqueW = Math.min(this.width - 96, Math.max(titleText.width, subText.width) + 24);
    const plaqueH = 44;

    const plaque = new Container();
    plaque.x = 14;
    plaque.y = 12;

    const pBg = new Graphics();
    pBg.roundRect(0, 2, plaqueW, plaqueH, 9).fill({ color: 0x000000, alpha: 0.24 });
    pBg.roundRect(0, 0, plaqueW, plaqueH, 9)
      .fill({ color: pal.hudBg, alpha: 0.92 })
      .stroke({ width: 1.4, color: pal.hudBorder });
    pBg.roundRect(3, 3, plaqueW - 6, plaqueH - 6, 6).stroke({
      width: 0.8,
      color: pal.gold,
      alpha: 0.42,
    });
    plaque.addChild(pBg);

    titleText.x = 12;
    titleText.y = 6;
    subText.x = 12;
    subText.y = 24;
    plaque.addChild(titleText, subText);
    this.layers.hud.addChild(plaque);

    // Compass rose medallion (top-right)
    const cx = this.width - 36;
    const cy = 36;
    const compass = new Container();
    compass.x = cx;
    compass.y = cy;

    const base = new Graphics();
    base.circle(0, 2, 20).fill({ color: 0x000000, alpha: 0.24 });
    base.circle(0, 0, 20).fill({ color: pal.hudBg, alpha: 0.92 }).stroke({ width: 1.5, color: pal.hudBorder });
    base.circle(0, 0, 15).stroke({ width: 0.9, color: pal.gold, alpha: 0.65 });
    compass.addChild(base);

    const nTxt = new Text({
      text: 'N',
      style: new TextStyle({
        fontFamily: 'Vollkorn, Georgia, serif',
        fontSize: 9,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    nTxt.anchor.set(0.5);
    nTxt.y = -11;
    compass.addChild(nTxt);

    const needle = new Graphics();
    needle.poly([0, -10, 3, 0, -3, 0]).fill(pal.nodeBlockedStroke);
    needle.poly([0, 10, 3, 0, -3, 0]).fill(pal.ink);
    needle.circle(0, 0, 2.1).fill(pal.gold);
    compass.addChild(needle);
    this.compassNeedle = needle;

    this.layers.hud.addChild(compass);

    if (bubble) {
      this.layers.hud.addChild(bubble);
    }
  }

  spawnFootstepDust() {
    if (!this.layers.fx || prefersReducedMotion()) return;
    const pal = currentPalette();
    const puff = new Graphics();
    puff.circle(0, 0, 3.2).fill({ color: pal.dust, alpha: 0.72 });
    puff.x = this.scoutPos.x - this.scoutFacing * 6;
    puff.y = this.scoutPos.y;
    this.layers.fx.addChild(puff);
    this.dustParticles.push({
      node: puff,
      vx: -this.scoutFacing * (10 + Math.random() * 10),
      vy: -6 - Math.random() * 8,
      life: 0,
      maxLife: 0.45,
    });
  }

  positionScoutActor() {
    if (!this.scoutRoot || !this.scoutBody) return;
    const reduced = prefersReducedMotion();
    const isRunning = this.expedition?.status === 'running';

    let hop = 0;
    let tilt = 0;
    let breathY = 1;
    let breathX = 1;

    if (!reduced) {
      if (this.scoutWalking) {
        const stride = Math.sin(this.time * 12);
        hop = Math.abs(stride) * 4.2;
        tilt = stride * 0.055;
      } else {
        const breath = Math.sin(this.time * (isRunning ? 4.4 : 2.3));
        hop = isRunning ? Math.max(0, breath) * 1.4 : 0;
        breathY = 1 + breath * 0.016;
        breathX = 1 - breath * 0.01;
      }
    }

    this.scoutRoot.x = this.scoutPos.x;
    this.scoutRoot.y = this.scoutPos.y;
    this.scoutRoot.zIndex = Math.round(this.scoutPos.y) + 2;

    this.scoutBody.y = -hop;
    this.scoutBody.rotation = tilt;
    this.scoutBody.scale.set(this.scoutFacing * breathX, breathY);

    if (this.scoutShadow) {
      const shadowScale = 1 - hop * 0.035;
      this.scoutShadow.scale.set(shadowScale, shadowScale);
    }

    if (this.bubbleContainer) {
      const bx = clamp(this.scoutPos.x, 82, this.width - 82);
      const by = clamp(this.scoutPos.y - 76 - hop * 0.5, 68, this.height - 32);
      this.bubbleContainer.x = bx;
      this.bubbleContainer.y = by;
    }
  }

  tick(dt) {
    if (this.destroyed || !this.app) return;
    const step = Math.min(dt, 0.08);
    this.time += step;
    const reduced = prefersReducedMotion();

    // Smoothly walk Scout along meadow toward target waypoint
    const dx = this.scoutTarget.x - this.scoutPos.x;
    const dy = this.scoutTarget.y - this.scoutPos.y;
    const dist = Math.hypot(dx, dy);
    if (dist > 1.5) {
      this.scoutWalking = !reduced;
      if (Math.abs(dx) > 2) this.scoutFacing = dx >= 0 ? 1 : -1;
      if (reduced) {
        this.scoutPos.x = this.scoutTarget.x;
        this.scoutPos.y = this.scoutTarget.y;
      } else {
        const speed = Math.max(54, Math.min(185, dist * 2.9));
        const move = Math.min(dist, speed * step);
        this.scoutPos.x += (dx / dist) * move;
        this.scoutPos.y += (dy / dist) * move;
        this.dustTimer += step;
        if (this.dustTimer >= 0.14) {
          this.dustTimer = 0;
          this.spawnFootstepDust();
        }
      }
    } else {
      this.scoutWalking = false;
      if (this.scoutInspectX != null && Math.abs(this.scoutInspectX - this.scoutPos.x) > 4) {
        this.scoutFacing = this.scoutInspectX >= this.scoutPos.x ? 1 : -1;
      }
    }

    this.positionScoutActor();

    if (reduced) return;

    // Warm lantern flicker on Scout & camps
    if (this.scoutLanternGlow) {
      this.scoutLanternGlow.alpha = 0.74 + Math.sin(this.time * 5.6) * 0.22;
    }
    for (const lg of this.lanternGlows) {
      lg.node.alpha = lg.baseAlpha * (0.76 + Math.sin(this.time * 4.2 + lg.phase) * 0.22);
    }

    // Active/blocked waypoint ground pulse
    for (const p of this.pulseNodes) {
      const cycle = (this.time * 0.65 + p.phase) % 1;
      const s = 0.92 + cycle * 0.36;
      p.node.scale.set(s);
      p.node.alpha = Math.max(0.05, 0.78 - cycle * 0.72);
    }

    // Drifting forest mist over unexplored waypoints
    for (const f of this.fogClusters) {
      f.node.x = f.baseX + Math.sin(this.time * 0.45 + f.phase) * 5;
    }

    // Gentle sunlit fireflies
    for (const ff of this.fireflies) {
      ff.node.x = ff.bx * this.width + Math.sin(this.time * 0.75 + ff.phase) * 14;
      ff.node.y = ff.by * this.height + Math.cos(this.time * 1.05 + ff.phase) * 9;
      ff.node.alpha = 0.2 + (Math.sin(this.time * 2.2 + ff.phase) + 1) * 0.34;
    }

    // Creek water glints
    for (const wg of this.waterGlints) {
      wg.node.x = wg.baseX + Math.sin(this.time * 1.8 + wg.phase) * 2.5;
      wg.node.alpha = 0.18 + (Math.sin(this.time * 2.7 + wg.phase) + 1) * 0.32;
    }

    // Footstep dust puffs
    for (let i = this.dustParticles.length - 1; i >= 0; i -= 1) {
      const dp = this.dustParticles[i];
      dp.life += step;
      if (dp.life >= dp.maxLife) {
        if (dp.node.parent) dp.node.parent.removeChild(dp.node);
        dp.node.destroy();
        this.dustParticles.splice(i, 1);
      } else {
        const k = dp.life / dp.maxLife;
        dp.node.x += dp.vx * step;
        dp.node.y += dp.vy * step;
        dp.node.scale.set(1 + k * 0.7);
        dp.node.alpha = (1 - k) * 0.62;
      }
    }

    if (this.compassNeedle) {
      const sway = this.expedition?.status === 'running' ? 0.32 : 0.09;
      this.compassNeedle.rotation = Math.sin(this.time * 1.5) * sway;
    }
  }

  destroy() {
    this.destroyed = true;
    if (this.resizeObserver) {
      this.resizeObserver.disconnect();
      this.resizeObserver = null;
    }
    if (this.app) {
      this.app.destroy(true);
      this.app = null;
    }
  }
}
