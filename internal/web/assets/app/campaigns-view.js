/* Campaigns panel of the Expeditions view (INK-20). Shown only when the active world has campaigns. */

import { panelText } from '/assets/steward/i18n.js';
import {
  campaignProgress, campaignRef, formatYear, getWorldCampaigns, getWorldCharacters, getWorldExplorers, localized, theatreExpedition, theatreStatus,
} from '/assets/app/campaigns.js';
import { worlds } from '/assets/app/worlds.js';

export function createCampaignsView({ el, getExpeditions, openNewDialog, focusExpedition }) {
  function render() {
    const host = document.getElementById('scout-campaigns-panel');
    if (!host) return;
    const campaigns = getWorldCampaigns(worlds.getActive());
    document.getElementById('view-scout')?.classList.toggle('has-campaigns', campaigns.length > 0);
    host.hidden = campaigns.length === 0;
    if (campaigns.length === 0) {
      host.replaceChildren();
      return;
    }

    const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
    const t = panelText(lang);
    const expeditions = getExpeditions();

    host.replaceChildren(
      el('h2', { class: 'campaigns-title' }, t.campHeading),
      el('div', { class: 'campaigns-grid' }, ...campaigns.map((c) => renderCampaign(c, lang, t, expeditions))),
      renderGallery(lang, t),
    );
  }

  function charactersOf(c) {
    const all = getWorldCharacters(worlds.getActive());
    return (c.characters ?? []).map((id) => all.find((x) => x.id === id)).filter(Boolean);
  }

  function renderGallery(lang, t) {
    const all = getWorldCharacters(worlds.getActive());
    if (all.length === 0) return el('span', { hidden: true });
    return el('section', { class: 'characters-gallery', 'aria-label': t.charHeading },
      el('h2', { class: 'campaigns-title' }, t.charHeading),
      el('div', { class: 'characters-grid' }, ...all.map((ch) => el('article', { class: 'character-card', 'data-faction': ch.faction, 'data-kind': ch.kind },
        el('img', { class: 'character-portrait', src: ch.portrait, alt: localized(ch.name, lang), loading: 'lazy', width: 128, height: 128 }),
        el('div', { class: 'character-body' },
          el('strong', { class: 'character-name' }, localized(ch.name, lang)),
          el('span', { class: 'mono-meta' }, [localized(ch.role, lang), ch.years].filter(Boolean).join(' · ')),
          el('p', { class: 'character-bio' }, localized(ch.bio, lang)),
          el('span', { class: 'pill character-faction' }, t[`charFaction_${ch.faction}`] ?? ch.faction))))));
  }

  function renderCampaign(c, lang, t, expeditions) {
    const p = campaignProgress(c, expeditions);
    return el('article', { class: 'campaign-card', 'data-campaign': c.id },
      el('header', { class: 'campaign-head' },
        el('h3', { class: 'campaign-name' }, localized(c.name, lang)),
        el('span', { class: 'mono-meta campaign-era' }, localized(c.era, lang)),
      ),
      el('p', { class: 'campaign-summary' }, localized(c.summary, lang)),
      el('div', { class: 'campaign-cast' }, ...charactersOf(c).map((ch) => el('img', { class: 'campaign-cast-face', src: ch.portrait, alt: localized(ch.name, lang), title: localized(ch.name, lang), loading: 'lazy', width: 40, height: 40 }))),
      el('progress', {
        class: 'campaign-progress', max: p.total, value: p.conquered,
        'aria-label': t.campProgress.replace('{done}', p.conquered).replace('{total}', p.total),
      }),
      el('span', { class: 'mono-meta campaign-count' }, t.campProgress.replace('{done}', p.conquered).replace('{total}', p.total)),
      el('ol', { class: 'theatre-list' }, ...c.theatres.map((th) => renderTheatre(c, th, lang, t, expeditions))),
    );
  }

  function renderTheatre(c, th, lang, t, expeditions) {
    const ref = campaignRef(c, th);
    const status = theatreStatus(expeditions, ref);
    const backing = theatreExpedition(expeditions, ref);
    const action = status === 'open'
      ? el('button', {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => openNewDialog({
          topic: localized(th.topic, lang),
          objective: localized(th.objective, lang),
          campaignRef: ref,
        }),
      }, t.campLaunch)
      : el('button', {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => backing && focusExpedition(backing.id),
      }, t.campOpenExpedition);
    const banner = getWorldExplorers(worlds.getActive()).find((x) => x.role === 'marker' && x.state === status && x.icon && x.id.startsWith('banner'));
    return el('li', { class: 'theatre', 'data-status': status },
      el('span', { class: 'theatre-year mono-meta' },
        banner ? el('img', { class: 'theatre-banner', src: banner.icon, alt: '', width: 40, height: 40, loading: 'lazy' }) : el('span', { hidden: true }),
        formatYear(th.year, lang)),
      el('div', { class: 'theatre-body' },
        el('strong', { class: 'theatre-name' }, localized(th.name, lang)),
        el('span', { class: 'theatre-summary' }, localized(th.summary, lang)),
      ),
      el('span', { class: `pill campaign-status campaign-status-${status}` }, t[`camp_${status}`]),
      action,
    );
  }

  /** Theatres anchored at a map place, with their derived status, for the map card. */
  function theatresAt(placeId) {
    const expeditions = getExpeditions();
    const out = [];
    for (const c of getWorldCampaigns(worlds.getActive())) {
      for (const th of c.theatres) {
        if (th.place !== placeId) continue;
        const ref = campaignRef(c, th);
        out.push({ campaign: c, theatre: th, status: theatreStatus(expeditions, ref), backing: theatreExpedition(expeditions, ref) });
      }
    }
    return out;
  }

  function launch(campaign, theatre) {
    const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
    openNewDialog({
      topic: localized(theatre.topic, lang),
      objective: localized(theatre.objective, lang),
      campaignRef: campaignRef(campaign, theatre),
    });
  }

  return { render, theatresAt, launch, openExpedition: (id) => focusExpedition(id) };
}
