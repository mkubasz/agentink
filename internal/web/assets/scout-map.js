import { Application, Container, Graphics, Sprite, Text, TextStyle, Texture } from '/assets/vendor/pixi.min.js';

const PALETTES = {
  light: {
    bg: 0xf4ebd3,
    parchmentInner: 0xf8f3e6,
    borderOuter: 0x7a6640,
    borderInner: 0xc4ae7c,
    grid: 0xcbb789,
    hillFill: 0xe6d7b0,
    hillStroke: 0xbba474,
    river: 0x9ab8b5,
    riverFoam: 0xc8dcd9,
    treeDark: 0x3d5c2b,
    treeLight: 0x628044,
    treeTrunk: 0x6e4e2e,
    trailDone: 0x3d5c2b,
    trailActive: 0x56467f,
    trailPending: 0x8f7952,
    nodePendingFill: 0xecdfbd,
    nodePendingStroke: 0x7a6640,
    nodeActiveFill: 0xe4dbee,
    nodeActiveStroke: 0x56467f,
    nodeDoneFill: 0xb3c888,
    nodeDoneStroke: 0x3d5c2b,
    nodeBlockedFill: 0xf5ddd5,
    nodeBlockedStroke: 0x96311f,
    fogFill: 0xecdfbd,
    ink: 0x2c2a1d,
    mutedInk: 0x5d553c,
    gold: 0xdba63f,
    lantern: 0xf6c95d,
    scoutCloak: 0x3d5c2b,
    scoutHood: 0x2b421e,
    scoutTrim: 0xdba63f,
    bubbleBg: 0xfdf9ec,
    bubbleBorder: 0x7a6640,
  },
  dark: {
    bg: 0x181c12,
    parchmentInner: 0x1e2316,
    borderOuter: 0x6b6446,
    borderInner: 0x454a34,
    grid: 0x2c3222,
    hillFill: 0x262c1c,
    hillStroke: 0x414830,
    river: 0x2b4546,
    riverFoam: 0x3f6364,
    treeDark: 0x4a6b35,
    treeLight: 0x6a8d49,
    treeTrunk: 0x5a432a,
    trailDone: 0xa9d066,
    trailActive: 0xc3b5ea,
    trailPending: 0x7d765c,
    nodePendingFill: 0x2a2f20,
    nodePendingStroke: 0x8e866a,
    nodeActiveFill: 0x382f4e,
    nodeActiveStroke: 0xc3b5ea,
    nodeDoneFill: 0x344a24,
    nodeDoneStroke: 0xa9d066,
    nodeBlockedFill: 0x462624,
    nodeBlockedStroke: 0xf29a88,
    fogFill: 0x252a1b,
    ink: 0xefe6cc,
    mutedInk: 0xb9b093,
    gold: 0xeab954,
    lantern: 0xffd773,
    scoutCloak: 0x7aa448,
    scoutHood: 0x4d702a,
    scoutTrim: 0xeab954,
    bubbleBg: 0x282b1c,
    bubbleBorder: 0x8e866a,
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

export class ScoutPixiMap {
  constructor(hostEl, { onSelectWaypoint } = {}) {
    this.hostEl = hostEl;
    this.onSelectWaypoint = onSelectWaypoint || (() => {});
    this.app = null;
    this.initPromise = null;
    this.destroyed = false;
    this.expedition = null;
    this.selectedWaypointId = null;
    this.width = 760;
    this.height = 420;
    this.time = 0;

    this.layers = {};
    this.scoutPos = { x: 96, y: 260 };
    this.scoutTarget = { x: 96, y: 260 };
    this.scoutFacing = 1;
    this.pulseNodes = [];
    this.fogClusters = [];
    this.fireflies = [];
    this.compassNeedle = null;
    this.scoutSprite = null;
    this.lanternGlow = null;
    this.bubbleContainer = null;
    this.campTexture = null;
    this.resizeObserver = null;
  }

  async ensureInit() {
    if (this.destroyed) return false;
    if (this.app) return true;
    if (this.initPromise) return this.initPromise;

    this.initPromise = (async () => {
      const rect = this.hostEl.getBoundingClientRect();
      this.width = Math.max(320, Math.round(rect.width || 760));
      this.height = Math.max(300, Math.round(rect.height || 420));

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
      app.canvas.setAttribute('aria-label', 'Animated Scout research expedition map');

      this.layers.terrain = new Container();
      this.layers.trails = new Container();
      this.layers.fog = new Container();
      this.layers.landmarks = new Container();
      this.layers.actors = new Container();
      this.layers.fx = new Container();
      this.layers.hud = new Container();

      app.stage.addChild(
        this.layers.terrain,
        this.layers.trails,
        this.layers.fog,
        this.layers.landmarks,
        this.layers.actors,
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

      this.redrawAll();
      void this.loadCampTexture();
      return true;
    })();

    return this.initPromise;
  }

  async loadCampTexture() {
    try {
      const img = new Image();
      img.decoding = 'async';
      img.src = '/assets/sprites/watchtower.png';
      await img.decode();
      if (this.destroyed || !this.app) return;
      const offscreen = document.createElement('canvas');
      offscreen.width = img.naturalWidth || img.width;
      offscreen.height = img.naturalHeight || img.height;
      const ctx = offscreen.getContext('2d');
      if (ctx) {
        ctx.drawImage(img, 0, 0);
        this.campTexture = Texture.from(offscreen);
        this.redrawAll(false);
      }
    } catch {
      this.campTexture = null;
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
    this.redrawAll();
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
    this.redrawAll(false);
  }

  campPoint() {
    return {
      x: Math.round(this.width * 0.085),
      y: Math.round(this.height * 0.52),
    };
  }

  waypointPoint(wp) {
    const padX = 56;
    const padY = 48;
    const usableW = Math.max(120, this.width - padX * 2);
    const usableH = Math.max(120, this.height - padY * 2);
    const nx = clamp(Number(wp.x ?? 0.5), 0.14, 0.92);
    const ny = clamp(Number(wp.y ?? 0.5), 0.14, 0.86);
    return {
      x: Math.round(padX + nx * usableW),
      y: Math.round(padY + ny * usableH),
    };
  }

  computeScoutTarget() {
    const camp = this.campPoint();
    const exp = this.expedition;
    if (!exp || !Array.isArray(exp.waypoints) || exp.waypoints.length === 0) {
      return { x: camp.x + 28, y: camp.y + 18 };
    }

    const activeWp = exp.waypoints.find((w) => w.status === 'active');
    if (activeWp) {
      const p = this.waypointPoint(activeWp);
      return { x: p.x - 22, y: p.y + 12 };
    }

    const blockedWp = exp.waypoints.find((w) => w.status === 'blocked');
    if (blockedWp) {
      const p = this.waypointPoint(blockedWp);
      return { x: p.x - 22, y: p.y + 12 };
    }

    const doneWps = exp.waypoints.filter((w) => w.status === 'done');
    if (doneWps.length > 0) {
      const last = doneWps[doneWps.length - 1];
      const p = this.waypointPoint(last);
      return { x: p.x - 20, y: p.y + 12 };
    }

    return { x: camp.x + 32, y: camp.y + 16 };
  }

  redrawAll(snapScout = false) {
    if (!this.app) return;
    const pal = currentPalette();
    const exp = this.expedition;

    this.drawTerrain(pal, exp);
    this.drawTrailsAndLandmarks(pal, exp);
    this.drawCompass(pal);

    const target = this.computeScoutTarget();
    this.scoutTarget = target;
    if (snapScout || prefersReducedMotion()) {
      this.scoutPos.x = target.x;
      this.scoutPos.y = target.y;
    }

    this.updateBubble(pal, exp);
    this.positionScoutActor();
  }

  drawTerrain(pal, exp) {
    const layer = this.layers.terrain;
    layer.removeChildren();

    const w = this.width;
    const h = this.height;
    const g = new Graphics();

    // Parchment base & double cartographic frame
    g.roundRect(0, 0, w, h, 12).fill(pal.bg);
    g.roundRect(8, 8, w - 16, h - 16, 8)
      .fill(pal.parchmentInner)
      .stroke({ width: 1.5, color: pal.borderOuter, alpha: 0.75 });
    g.roundRect(14, 14, w - 28, h - 28, 6).stroke({ width: 1, color: pal.borderInner, alpha: 0.7 });

    // Subtle cartographic grid lines
    const step = 64;
    for (let x = 48; x < w - 24; x += step) {
      g.moveTo(x, 18).lineTo(x, h - 18).stroke({ width: 0.75, color: pal.grid, alpha: 0.35 });
    }
    for (let y = 48; y < h - 24; y += step) {
      g.moveTo(18, y).lineTo(w - 18, y).stroke({ width: 0.75, color: pal.grid, alpha: 0.35 });
    }

    const seed = hashSeed(exp?.id || exp?.topic || 'agentink-scout-default');
    const rand = seededRand(seed);

    // Gentle contour hills
    for (let i = 0; i < 6; i += 1) {
      const cx = 70 + rand() * (w - 140);
      const cy = 65 + rand() * (h - 130);
      const rx = 44 + rand() * 54;
      const ry = 18 + rand() * 22;
      g.ellipse(cx, cy, rx, ry).fill({ color: pal.hillFill, alpha: 0.55 });
      g.ellipse(cx, cy, rx * 0.78, ry * 0.72).stroke({ width: 1, color: pal.hillStroke, alpha: 0.45 });
    }

    // Winding forest river across the map
    const riverY1 = h * (0.2 + rand() * 0.12);
    const riverY2 = h * (0.68 + rand() * 0.12);
    g.moveTo(w * 0.24, 18)
      .bezierCurveTo(w * 0.34, riverY1, w * 0.56, riverY2, w * 0.64, h - 18)
      .stroke({ width: 14, color: pal.river, alpha: 0.42, cap: 'round' });
    g.moveTo(w * 0.24, 18)
      .bezierCurveTo(w * 0.34, riverY1, w * 0.56, riverY2, w * 0.64, h - 18)
      .stroke({ width: 4, color: pal.riverFoam, alpha: 0.45, cap: 'round' });

    // Hand-drawn forest clusters around edges & clearings
    const treeCount = 26;
    for (let i = 0; i < treeCount; i += 1) {
      const tx = 30 + rand() * (w - 60);
      const ty = 34 + rand() * (h - 68);
      // Keep center trail airy
      if (tx > w * 0.14 && tx < w * 0.88 && ty > h * 0.24 && ty < h * 0.78 && rand() < 0.72) {
        continue;
      }
      const s = 6 + rand() * 5;
      g.rect(tx - 1.5, ty + 2, 3, 5).fill(pal.treeTrunk);
      g.poly([tx, ty - s * 1.4, tx - s, ty + 3, tx + s, ty + 3]).fill({ color: pal.treeDark, alpha: 0.78 });
      g.poly([tx, ty - s * 2.0, tx - s * 0.72, ty - s * 0.4, tx + s * 0.72, ty - s * 0.4]).fill({
        color: pal.treeLight,
        alpha: 0.85,
      });
    }

    layer.addChild(g);

    // Subtle map title watermark in top-left corner
    const titleLabel = exp ? truncate(exp.topic, 38) : 'Mapa Zwiadowcy — wybierz lub utwórz wyprawę';
    const titleText = new Text({
      text: titleLabel,
      style: new TextStyle({
        fontFamily: 'Vollkorn, Georgia, serif',
        fontSize: 14,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    titleText.x = 24;
    titleText.y = 22;
    layer.addChild(titleText);

    const subLabel = exp
      ? `Uczony → Zwiadowca · ${exp.runtime_mode === 'api' ? 'API Runner (INK-7)' : `Rex CLI (${exp.profile || 'agy'})`}`
      : 'Kliknij „Nowa wyprawa”, aby Uczony wytyczył szlak badawczy';
    const subText = new Text({
      text: subLabel,
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 11,
        fill: pal.mutedInk,
      }),
    });
    subText.x = 24;
    subText.y = 40;
    layer.addChild(subText);
  }

  drawTrailsAndLandmarks(pal, exp) {
    this.layers.trails.removeChildren();
    this.layers.fog.removeChildren();
    this.layers.landmarks.removeChildren();
    this.pulseNodes = [];
    this.fogClusters = [];

    const camp = this.campPoint();
    this.drawScholarCamp(pal, camp);

    if (!exp || !Array.isArray(exp.waypoints) || exp.waypoints.length === 0) {
      return;
    }

    const trailG = new Graphics();
    const points = [camp, ...exp.waypoints.map((wp) => this.waypointPoint(wp))];

    for (let i = 0; i < exp.waypoints.length; i += 1) {
      const from = points[i];
      const to = points[i + 1];
      const wp = exp.waypoints[i];
      const color =
        wp.status === 'done'
          ? pal.trailDone
          : wp.status === 'active'
            ? pal.trailActive
            : pal.trailPending;
      const alpha = wp.status === 'pending' ? 0.55 : 0.92;
      this.drawDottedArc(trailG, from, to, color, alpha, i % 2 === 0 ? -18 : 18);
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

  drawDottedArc(g, from, to, color, alpha, bend) {
    const mx = (from.x + to.x) / 2;
    const my = (from.y + to.y) / 2 + bend;
    const dist = Math.hypot(to.x - from.x, to.y - from.y);
    const steps = Math.max(8, Math.floor(dist / 12));

    for (let i = 1; i < steps; i += 1) {
      const t = i / steps;
      const omt = 1 - t;
      const x = omt * omt * from.x + 2 * omt * t * mx + t * t * to.x;
      const y = omt * omt * from.y + 2 * omt * t * my + t * t * to.y;
      g.circle(x, y, i % 2 === 0 ? 2.4 : 1.7).fill({ color, alpha });
    }
  }

  drawScholarCamp(pal, camp) {
    const node = new Container();
    node.x = camp.x;
    node.y = camp.y;

    const ring = new Graphics();
    ring.circle(0, 8, 26).fill({ color: pal.nodePendingFill, alpha: 0.72 }).stroke({ width: 1.5, color: pal.borderOuter });
    node.addChild(ring);

    if (this.campTexture) {
      const sp = new Sprite(this.campTexture);
      sp.anchor.set(0.5, 0.7);
      sp.width = 48;
      sp.height = 48;
      sp.y = 8;
      node.addChild(sp);
    } else {
      const tent = new Graphics();
      tent.poly([0, -16, -16, 12, 16, 12]).fill(pal.scoutCloak).stroke({ width: 1.4, color: pal.ink });
      tent.poly([0, -4, -5, 12, 5, 12]).fill(pal.lantern);
      node.addChild(tent);
    }

    const label = new Text({
      text: 'Obóz Uczonego',
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 10,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    label.anchor.set(0.5, 0);
    label.y = 36;
    node.addChild(label);

    this.layers.landmarks.addChild(node);
  }

  drawFogCluster(pal, pt, idx) {
    const fog = new Container();
    fog.x = pt.x;
    fog.y = pt.y;
    const g = new Graphics();
    g.circle(-16, -6, 20).fill({ color: pal.fogFill, alpha: 0.5 });
    g.circle(14, -4, 18).fill({ color: pal.fogFill, alpha: 0.44 });
    g.circle(0, 10, 22).fill({ color: pal.fogFill, alpha: 0.42 });
    fog.addChild(g);
    this.layers.fog.addChild(fog);
    this.fogClusters.push({ node: fog, baseX: pt.x, phase: idx * 1.4 });
  }

  drawWaypointNode(pal, wp, pt, idx) {
    const container = new Container();
    container.x = pt.x;
    container.y = pt.y;
    container.eventMode = 'static';
    container.cursor = 'pointer';
    container.on('pointertap', () => this.onSelectWaypoint(wp.id));

    const isSelected = wp.id === this.selectedWaypointId;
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

    if (wp.status === 'active' || wp.status === 'blocked') {
      const pulse = new Graphics();
      pulse.circle(0, 0, 26).stroke({ width: 2.2, color: stroke, alpha: 0.55 });
      container.addChild(pulse);
      this.pulseNodes.push({ node: pulse, phase: idx * 0.9 });
    }

    const medal = new Graphics();
    if (isSelected) {
      medal.circle(0, 0, 22).stroke({ width: 2.5, color: pal.gold, alpha: 0.95 });
    }
    medal.circle(0, 0, 17).fill(fill).stroke({ width: 2, color: stroke });
    container.addChild(medal);

    // Status glyph inside medal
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
        fontSize: 13,
        fontWeight: '700',
        fill: stroke,
      }),
    });
    glyph.anchor.set(0.5);
    container.addChild(glyph);

    // Source count badge when done or active with sources
    if (wp.sources_count > 0) {
      const badge = new Graphics();
      badge.roundRect(10, -21, 24, 14, 7).fill(pal.gold).stroke({ width: 1, color: pal.ink });
      container.addChild(badge);
      const bTxt = new Text({
        text: String(wp.sources_count),
        style: new TextStyle({
          fontFamily: 'Nunito, system-ui, sans-serif',
          fontSize: 9,
          fontWeight: '800',
          fill: 0x2c2a1d,
        }),
      });
      bTxt.anchor.set(0.5);
      bTxt.x = 22;
      bTxt.y = -14;
      container.addChild(bTxt);
    }

    // Label pill below landmark
    const labelStr = truncate(wp.title, 20);
    const label = new Text({
      text: labelStr,
      style: new TextStyle({
        fontFamily: 'Nunito, system-ui, sans-serif',
        fontSize: 11,
        fontWeight: '700',
        fill: pal.ink,
      }),
    });
    label.anchor.set(0.5, 0);
    label.y = 22;

    const pillW = Math.max(54, label.width + 14);
    const pillBg = new Graphics();
    pillBg
      .roundRect(-pillW / 2, 19, pillW, 20, 6)
      .fill({ color: pal.bubbleBg, alpha: 0.9 })
      .stroke({ width: 1, color: isSelected ? pal.gold : pal.borderInner });
    container.addChild(pillBg);
    container.addChild(label);

    this.layers.landmarks.addChild(container);
  }

  buildScoutActor() {
    if (!this.layers.actors) return;
    this.layers.actors.removeChildren();
    const pal = currentPalette();

    const scout = new Container();

    // Soft ground shadow
    const shadow = new Graphics();
    shadow.ellipse(0, 14, 13, 5).fill({ color: 0x000000, alpha: 0.22 });
    scout.addChild(shadow);

    // Warm lantern aura
    const glow = new Graphics();
    glow.circle(12, -4, 18).fill({ color: pal.lantern, alpha: 0.28 });
    glow.circle(12, -4, 9).fill({ color: pal.lantern, alpha: 0.55 });
    scout.addChild(glow);
    this.lanternGlow = glow;

    // Cloaked forest Scout figure + staff + lantern
    const body = new Graphics();
    // Walking staff
    body.moveTo(10, -14).lineTo(13, 13).stroke({ width: 2.2, color: pal.treeTrunk, cap: 'round' });
    // Lantern hanging from staff
    body.circle(12, -4, 3.5).fill(pal.lantern).stroke({ width: 1, color: pal.ink });
    // Cloak & travel pack
    body.roundRect(-11, -6, 7, 11, 2).fill(pal.borderOuter).stroke({ width: 1, color: pal.ink });
    body.poly([0, -12, -10, 12, 9, 12]).fill(pal.scoutCloak).stroke({ width: 1.4, color: pal.ink });
    body.moveTo(-6, 4).lineTo(6, 4).stroke({ width: 1.8, color: pal.scoutTrim });
    // Hooded head
    body.circle(0, -14, 6.5).fill(pal.scoutHood).stroke({ width: 1.4, color: pal.ink });
    body.circle(2.2, -14.2, 1.3).fill(pal.lantern);
    scout.addChild(body);

    this.scoutSprite = scout;
    this.layers.actors.addChild(scout);

    this.bubbleContainer = new Container();
    this.layers.actors.addChild(this.bubbleContainer);
  }

  updateBubble(pal, exp) {
    if (!this.bubbleContainer) return;
    this.bubbleContainer.removeChildren();
    if (!exp) return;

    const active = exp.waypoints?.find((w) => w.status === 'active');
    const latestNote = exp.journal?.[exp.journal.length - 1]?.message;
    let msg = '';
    if (exp.status === 'running' && active) {
      msg = `Badam: ${truncate(active.title, 22)}`;
    } else if (exp.status === 'done') {
      msg = 'Raport gotowy!';
    } else if (exp.status === 'paused') {
      msg = 'Potrzebuję decyzji';
    } else if (exp.status === 'planned') {
      msg = 'Gotów do wymarszu';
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
    const bw = Math.max(72, txt.width + 18);
    const bh = 22;

    const bg = new Graphics();
    bg.roundRect(-bw / 2, -bh / 2, bw, bh, 8)
      .fill({ color: pal.bubbleBg, alpha: 0.96 })
      .stroke({ width: 1.2, color: pal.bubbleBorder });
    bg.poly([-5, bh / 2, 5, bh / 2, 0, bh / 2 + 5]).fill(pal.bubbleBg);
    this.bubbleContainer.addChild(bg, txt);
  }

  buildFireflies() {
    this.layers.fx.removeChildren();
    this.fireflies = [];
    const pal = currentPalette();
    for (let i = 0; i < 10; i += 1) {
      const dot = new Graphics();
      dot.circle(0, 0, 2.2).fill({ color: pal.lantern, alpha: 0.75 });
      this.layers.fx.addChild(dot);
      this.fireflies.push({
        node: dot,
        bx: 0.12 + ((i * 0.19) % 0.78),
        by: 0.18 + ((i * 0.27) % 0.66),
        phase: i * 1.13,
      });
    }
  }

  drawCompass(pal) {
    this.layers.hud.removeChildren();
    const cx = this.width - 42;
    const cy = 44;

    const compass = new Container();
    compass.x = cx;
    compass.y = cy;

    const base = new Graphics();
    base.circle(0, 0, 20).fill({ color: pal.bubbleBg, alpha: 0.85 }).stroke({ width: 1.3, color: pal.borderOuter });
    base.circle(0, 0, 15).stroke({ width: 0.8, color: pal.borderInner });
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
    needle.circle(0, 0, 2).fill(pal.gold);
    compass.addChild(needle);
    this.compassNeedle = needle;

    this.layers.hud.addChild(compass);
  }

  positionScoutActor() {
    if (!this.scoutSprite) return;
    const reduced = prefersReducedMotion();
    const isRunning = this.expedition?.status === 'running';
    const bob = reduced ? 0 : Math.sin(this.time * (isRunning ? 7 : 2.2)) * (isRunning ? 2.6 : 1.1);

    this.scoutSprite.x = this.scoutPos.x;
    this.scoutSprite.y = this.scoutPos.y + bob;
    this.scoutSprite.scale.x = this.scoutFacing;

    if (this.bubbleContainer) {
      const bx = clamp(this.scoutPos.x, 76, this.width - 76);
      const by = clamp(this.scoutPos.y - 38 + bob * 0.5, 28, this.height - 30);
      this.bubbleContainer.x = bx;
      this.bubbleContainer.y = by;
    }
  }

  tick(dt) {
    if (this.destroyed || !this.app) return;
    const step = Math.min(dt, 0.08);
    this.time += step;
    const reduced = prefersReducedMotion();

    // Smoothly walk Scout toward active waypoint
    const dx = this.scoutTarget.x - this.scoutPos.x;
    const dy = this.scoutTarget.y - this.scoutPos.y;
    const dist = Math.hypot(dx, dy);
    if (dist > 1) {
      if (Math.abs(dx) > 2) this.scoutFacing = dx >= 0 ? 1 : -1;
      if (reduced) {
        this.scoutPos.x = this.scoutTarget.x;
        this.scoutPos.y = this.scoutTarget.y;
      } else {
        const speed = Math.max(48, Math.min(180, dist * 2.8));
        const move = Math.min(dist, speed * step);
        this.scoutPos.x += (dx / dist) * move;
        this.scoutPos.y += (dy / dist) * move;
      }
    }

    this.positionScoutActor();

    if (reduced) return;

    if (this.lanternGlow) {
      this.lanternGlow.alpha = 0.72 + Math.sin(this.time * 5.2) * 0.22;
    }

    for (const p of this.pulseNodes) {
      const s = 0.92 + ((this.time * 0.65 + p.phase) % 1) * 0.42;
      p.node.scale.set(s);
      p.node.alpha = Math.max(0.05, 0.75 - ((this.time * 0.65 + p.phase) % 1) * 0.7);
    }

    for (const f of this.fogClusters) {
      f.node.x = f.baseX + Math.sin(this.time * 0.5 + f.phase) * 5;
    }

    for (const ff of this.fireflies) {
      ff.node.x = ff.bx * this.width + Math.sin(this.time * 0.8 + ff.phase) * 14;
      ff.node.y = ff.by * this.height + Math.cos(this.time * 1.1 + ff.phase) * 10;
      ff.node.alpha = 0.22 + (Math.sin(this.time * 2.4 + ff.phase) + 1) * 0.28;
    }

    if (this.compassNeedle) {
      const sway = this.expedition?.status === 'running' ? 0.35 : 0.1;
      this.compassNeedle.rotation = Math.sin(this.time * 1.6) * sway;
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
