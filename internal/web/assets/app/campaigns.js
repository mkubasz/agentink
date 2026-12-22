/* Campaigns of a world (INK-44, ADR 0030): pure helpers. The content comes from the world pack,
   progress is derived from the expeditions; nothing here touches the DOM. */

const byWorld = new Map();
const empireByWorld = new Map();
const charactersByWorld = new Map();
const explorersByWorld = new Map();
const landmarksByWorld = new Map();

const UNDERWAY = new Set(['planned', 'running', 'paused']);

export function campaignRef(campaign, theatre) {
  return `${campaign.id}/${theatre.id}`;
}

/** 'open' | 'underway' | 'conquered'. A completed expedition wins over one still underway. */
export function theatreStatus(expeditions, ref) {
  let status = 'open';
  for (const exp of expeditions ?? []) {
    if (exp?.campaign_ref !== ref) continue;
    if (exp.status === 'done') return 'conquered';
    if (UNDERWAY.has(exp.status)) status = 'underway';
  }
  return status;
}

export function campaignProgress(campaign, expeditions) {
  const out = { conquered: 0, underway: 0, total: campaign.theatres.length };
  for (const t of campaign.theatres) {
    const s = theatreStatus(expeditions, campaignRef(campaign, t));
    if (s === 'conquered') out.conquered += 1;
    else if (s === 'underway') out.underway += 1;
  }
  return out;
}

/** The expedition that backs a theatre: the finished one, else the latest underway. */
export function theatreExpedition(expeditions, ref) {
  const mine = (expeditions ?? []).filter((e) => e?.campaign_ref === ref);
  return mine.find((e) => e.status === 'done') ?? mine.filter((e) => UNDERWAY.has(e.status)).pop() ?? null;
}

/** Signed year to text: negative is BC (p.n.e.). */
export function formatYear(year, lang = 'en') {
  const n = Math.abs(Number(year));
  if (Number(year) < 0) return lang === 'pl' ? `${n} p.n.e.` : `${n} BC`;
  return lang === 'pl' ? `${n} n.e.` : `${n} AD`;
}

export function localized(value, lang = 'en') {
  return value?.[lang === 'pl' ? 'pl' : 'en'] ?? value?.en ?? '';
}

export function setWorldCampaigns(worldId, campaigns) {
  if (Array.isArray(campaigns) && campaigns.length > 0) byWorld.set(worldId, campaigns);
  else byWorld.delete(worldId);
}

export function getWorldCampaigns(worldId) {
  return byWorld.get(worldId) ?? [];
}

export function getWorldLandmarks(worldId) {
  return landmarksByWorld.get(worldId) ?? [];
}

export function getWorldExplorers(worldId) {
  return explorersByWorld.get(worldId) ?? [];
}

export function getWorldCharacters(worldId) {
  return charactersByWorld.get(worldId) ?? [];
}

export function getEmpireMap(worldId) {
  return empireByWorld.get(worldId) ?? null;
}

/** Fetch the campaigns of every pack that declares them. Failures leave that world without any. */
export async function loadCampaigns(fetchFn, worlds) {
  const errors = [];
  for (const id of worlds.ids()) {
    const world = worlds.get(id);
    if (world?.campaigns) {
      try {
        const res = await fetchFn(world.campaigns);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        setWorldCampaigns(id, (await res.json()).campaigns);
      } catch (err) {
        setWorldCampaigns(id, []);
        errors.push(`${id}: ${err.message}`);
      }
    }
    if (world?.landmarks) {
      try {
        const res = await fetchFn(world.landmarks);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        landmarksByWorld.set(id, (await res.json()).landmarks);
      } catch (err) {
        landmarksByWorld.delete(id);
        errors.push(`${id} landmarks: ${err.message}`);
      }
    }
    if (world?.explorers) {
      try {
        const res = await fetchFn(world.explorers);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        explorersByWorld.set(id, (await res.json()).explorers);
      } catch (err) {
        explorersByWorld.delete(id);
        errors.push(`${id} explorers: ${err.message}`);
      }
    }
    if (world?.characters) {
      try {
        const res = await fetchFn(world.characters);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        charactersByWorld.set(id, (await res.json()).characters);
      } catch (err) {
        charactersByWorld.delete(id);
        errors.push(`${id} characters: ${err.message}`);
      }
    }
    if (world?.empireMap) {
      try {
        const res = await fetchFn(world.empireMap);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        empireByWorld.set(id, await res.json());
      } catch (err) {
        empireByWorld.delete(id);
        errors.push(`${id} map: ${err.message}`);
      }
    }
  }
  return errors;
}
