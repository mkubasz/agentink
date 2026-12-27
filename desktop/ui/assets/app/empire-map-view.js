/* Big zoomable map of the world's theatre (INK-21): full-width viewport, wheel/drag/pinch zoom,
   tiered city markers and a card for the places that carry campaign theatres.
   Pure DOM through `el`; positions use the CSSOM, never style attributes (strict CSP). */

import { panelText } from '/assets/steward/i18n.js';
import { formatYear, getEmpireMap, getWorldLandmarks, localized } from '/assets/app/campaigns.js';
import { worlds } from '/assets/app/worlds.js';
import {
  centerOn, clampState, declutter, fitScale, initialState, panBy, pinch, visibleTier, zoomAt, zoomRatio,
} from '/assets/app/map-viewport.js';

const STATUS_RANK = { open: 0, underway: 1, conquered: 2 };

export function createEmpireMapView({
  el, getTheatres, onLaunch, onOpenExpedition, getProjects = () => [], onAddCity = () => {}, onOpenCity = () => {}, onCityMission = () => {},
}) {
  let ui = null; // built once per data set
  let builtFor = '';
  let state = null;
  let target = null;
  let raf = 0;
  let selectedId = '';

  const viewSize = () => {
    const r = ui.viewport.getBoundingClientRect();
    return { w: Math.max(1, r.width), h: Math.max(1, r.height) };
  };

  const cityAt = (placeId) => getProjects().find((p) => p.place === placeId) ?? null;

  function apply() {
    const { data, stage, markers } = ui;
    stage.style.transform = `translate(${state.x}px, ${state.y}px) scale(${state.scale})`;
    const ratio = zoomRatio(state, viewSize(), ui.img);
    const tier = visibleTier(ratio);
    const inv = `translate(-50%, -50%) scale(${(1 / state.scale).toFixed(4)})`;
    const candidates = markers.filter((m) => m.tier <= tier || m.id === selectedId || m.node.classList.contains('has-city'));
    const keep = declutter(candidates.map((m) => ({
      id: m.id,
      x: m.place.x,
      y: m.place.y,
      region: m.place.kind === 'region',
      labelLength: m.label.textContent.length,
      priority: (m.node.classList.contains('has-city') ? -1 : 0) + (m.place.kind === 'capital' ? 0 : m.tier * 10) + (m.place.kind === 'region' ? 4 : 0) + (m.place.kind === 'battle' ? 6 : 0),
    })), state, { pinned: selectedId ? [selectedId] : [] });
    for (const m of markers) {
      const show = keep.has(m.id);
      m.node.hidden = !show;
      if (show) m.node.style.transform = inv;
    }
  }

  function step() {
    raf = 0;
    const k = 0.28;
    const next = {
      scale: state.scale + (target.scale - state.scale) * k,
      x: state.x + (target.x - state.x) * k,
      y: state.y + (target.y - state.y) * k,
    };
    const done = Math.abs(next.scale - target.scale) < target.scale * 0.002
      && Math.abs(next.x - target.x) < 0.5 && Math.abs(next.y - target.y) < 0.5;
    state = done ? target : next;
    apply();
    if (!done) raf = requestAnimationFrame(step);
  }

  function goTo(next, animate = true) {
    target = next;
    if (!animate || typeof requestAnimationFrame !== 'function') {
      state = next;
      apply();
      return;
    }
    if (!raf) raf = requestAnimationFrame(step);
  }

  function selectPlace(place) {
    selectedId = place.id;
    if (!state) return renderCard(place);
    for (const m of ui.markers) m.node.classList.toggle('is-selected', m.id === place.id);
    const view = viewSize();
    const ratio = Math.max(zoomRatio(target, view, ui.img), 3);
    goTo(centerOn({ x: place.x, y: place.y }, fitScale(view, ui.img) * ratio, view, ui.img));
    renderCard(place);
  }

  function renderCard(place) {
    const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
    const t = panelText(lang);
    const items = getTheatres(place.id);
    const landmarks = getWorldLandmarks(worlds.getActive()).filter((l) => l.place === place.id);
    const close = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': t.empireClose, onClick: () => closeCard() }, '×');
    const city = cityAt(place.id);
    const cityBlock = city
      ? el('div', { class: 'empire-card-city', 'data-project': city.slug },
        el('strong', {}, city.name || city.slug),
        el('span', { class: 'mono-meta' }, city.path),
        el('div', { class: 'empire-card-actions' },
          el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => onOpenCity(city.slug) }, t.cityOpen),
          el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => onCityMission(city.slug) }, t.cityMission)))
      : el('div', { class: 'empire-card-city' },
        el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => onAddCity(place.id) }, t.cityAddHere));
    ui.card.hidden = false;
    ui.card.replaceChildren(
      el('header', { class: 'empire-card-head' },
        el('strong', {}, localized(place.name, lang)),
        el('span', { class: 'mono-meta' }, t[`empireKind_${place.kind}`] ?? place.kind),
        close),
      cityBlock,
      landmarks.length === 0 ? el('span', { hidden: true }) : el('div', { class: 'empire-card-landmarks' },
        ...landmarks.map((l) => el('figure', { class: 'empire-card-landmark', title: `${localized(l.name, lang)}${l.built ? ` (${l.built})` : ''}: ${localized(l.description, lang)}` },
          el('img', { src: l.sprite, alt: localized(l.name, lang), width: 96, height: 96, loading: 'lazy' }),
          el('figcaption', {}, localized(l.name, lang))))),
      ...(items.length === 0
        ? [el('p', { class: 'mono-meta' }, t.empireNoTheatre)]
        : items.map((it) => el('div', { class: 'empire-card-theatre', 'data-status': it.status },
          el('div', {},
            el('strong', {}, localized(it.theatre.name, lang)),
            el('span', { class: 'mono-meta' }, ` ${formatYear(it.theatre.year, lang)} · ${t[`camp_${it.status}`]}`)),
          it.status === 'open'
            ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => onLaunch(it.campaign, it.theatre) }, t.campLaunch)
            : el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => it.backing && onOpenExpedition(it.backing.id) }, t.campOpenExpedition)))),
    );
  }

  function closeCard() {
    selectedId = '';
    ui.card.hidden = true;
    for (const m of ui.markers) m.node.classList.remove('is-selected');
    apply();
  }

  function build(data) {
    const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
    const t = panelText(lang);
    const img = el('img', { class: 'empire-img', src: data.image, alt: t.empireAlt, draggable: 'false', width: data.width, height: data.height });
    const markerLayer = el('div', { class: 'empire-markers' });
    const stage = el('div', { class: 'empire-stage' }, img, markerLayer);
    stage.style.width = `${data.width}px`;
    stage.style.height = `${data.height}px`;
    const card = el('aside', { class: 'empire-card', hidden: true, 'aria-live': 'polite' });
    const zoomIn = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': t.empireZoomIn, onClick: () => zoomBy(1.6) }, '+');
    const zoomOut = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': t.empireZoomOut, onClick: () => zoomBy(1 / 1.6) }, '−');
    const fit = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => goTo(initialState(viewSize(), ui.img)) }, t.empireFit);
    const controls = el('div', { class: 'empire-controls' }, zoomIn, zoomOut, fit);
    const viewport = el('div', { class: 'empire-viewport', tabindex: '0', role: 'application', 'aria-label': t.empireAlt }, stage, controls, card);
    ui = { data, img: { w: data.width, h: data.height }, viewport, stage, card, markers: [], labelNodes: [] };

    for (const place of data.places) {
      const label = el('span', { class: 'empire-label' }, '');
      const node = el('button', {
        type: 'button', class: `empire-marker empire-${place.kind}`, 'data-id': place.id, 'data-tier': place.tier, hidden: true,
        onClick: (e) => { e.stopPropagation(); selectPlace(place); },
      }, el('span', { class: 'empire-dot', 'aria-hidden': 'true' }), label);
      node.style.left = `${place.x}px`;
      node.style.top = `${place.y}px`;
      markerLayer.append(node);
      ui.markers.push({ id: place.id, tier: place.tier, node, label, place });
    }
    wireInput(viewport);
    return viewport;
  }

  function zoomBy(factor) {
    if (!state) return;
    const v = viewSize();
    goTo(zoomAt(target, factor, v.w / 2, v.h / 2, v, ui.img));
  }

  function wireInput(viewport) {
    const pointers = new Map();
    let pinchDist = 0;
    viewport.addEventListener('wheel', (e) => {
      e.preventDefault();
      if (!state) return;
      const r = viewport.getBoundingClientRect();
      const unit = e.deltaMode === 1 ? 16 : 1;
      goTo(zoomAt(target, Math.exp(-e.deltaY * unit * 0.0015), e.clientX - r.left, e.clientY - r.top, viewSize(), ui.img));
    }, { passive: false });
    viewport.addEventListener('pointerdown', (e) => {
      if (e.target.closest('button') || !state) return;
      viewport.setPointerCapture(e.pointerId);
      pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
      pinchDist = 0;
      viewport.classList.add('is-dragging');
    });
    viewport.addEventListener('pointermove', (e) => {
      const prev = pointers.get(e.pointerId);
      if (!prev) return;
      const cur = { x: e.clientX, y: e.clientY };
      pointers.set(e.pointerId, cur);
      if (pointers.size === 2) {
        const [a, b] = [...pointers.values()];
        const p = pinch(a, b);
        if (pinchDist > 0) {
          const r = viewport.getBoundingClientRect();
          goTo(zoomAt(target, p.dist / pinchDist, p.cx - r.left, p.cy - r.top, viewSize(), ui.img), false);
        }
        pinchDist = p.dist;
      } else if (pointers.size === 1) {
        goTo(panBy(target, cur.x - prev.x, cur.y - prev.y, viewSize(), ui.img), false);
      }
    });
    const end = (e) => {
      pointers.delete(e.pointerId);
      pinchDist = 0;
      if (pointers.size === 0) viewport.classList.remove('is-dragging');
    };
    viewport.addEventListener('pointerup', end);
    viewport.addEventListener('pointercancel', end);
    viewport.addEventListener('dblclick', (e) => {
      if (e.target.closest('button') || !state) return;
      const r = viewport.getBoundingClientRect();
      goTo(zoomAt(target, 2, e.clientX - r.left, e.clientY - r.top, viewSize(), ui.img));
    });
    viewport.addEventListener('keydown', (e) => {
      if (!state) return;
      const v = viewSize();
      const move = { ArrowLeft: [80, 0], ArrowRight: [-80, 0], ArrowUp: [0, 80], ArrowDown: [0, -80] }[e.key];
      if (move) goTo(panBy(target, move[0], move[1], v, ui.img));
      else if (e.key === '+' || e.key === '=') zoomBy(1.6);
      else if (e.key === '-') zoomBy(1 / 1.6);
      else if (e.key === '0') goTo(initialState(v, ui.img));
      else if (e.key === 'Escape') closeCard();
      else return;
      e.preventDefault();
    });
    if (typeof ResizeObserver === 'function') {
      new ResizeObserver(() => {
        const v = viewSize();
        if (!state) {
          // First time the viewport has a size (the Expeditions view was hidden before).
          if (v.w > 1 && v.h > 1) {
            state = initialState(v, ui.img);
            target = state;
            apply();
          }
          return;
        }
        state = clampState(state, v, ui.img);
        target = clampState(target, v, ui.img);
        apply();
      }).observe(viewport);
    }
  }

  function refreshMarkers() {
    const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
    for (const m of ui.markers) {
      m.label.textContent = localized(m.place.name, lang);
      const items = getTheatres(m.id);
      const best = items.reduce((acc, it) => (STATUS_RANK[it.status] > STATUS_RANK[acc] ? it.status : acc), 'none');
      m.node.dataset.status = items.length === 0 ? 'none' : best;
      m.node.setAttribute('aria-label', localized(m.place.name, lang));
      m.node.classList.toggle('has-city', Boolean(cityAt(m.id)));
    }
  }

  function render() {
    const host = document.getElementById('world-empire-map');
    if (!host) return;
    const data = getEmpireMap(worlds.getActive());
    if (!data) {
      host.replaceChildren();
      ui = null;
      builtFor = '';
      return;
    }
    if (builtFor !== worlds.getActive() || !ui) {
      host.replaceChildren(build(data));
      builtFor = worlds.getActive();
      state = null;
    }
    refreshMarkers();
    if (selectedId) {
      const place = data.places.find((p) => p.id === selectedId);
      if (place && !ui.card.hidden) renderCard(place);
    }
    if (!state) {
      // The viewport has no size until it is in the document and visible.
      const v = viewSize();
      if (v.w > 1 && v.h > 1) {
        state = initialState(v, ui.img);
        target = state;
        apply();
      }
    }
  }

  return { render };
}
