/* World packs (INK-19, ADR 0029): the registry the panel asks for roles, terms, tokens and map assets.
   Pure module: no DOM and no network. Loading manifests is `loadWorldPacks(fetchFn)`. */

export const WORLD_ROLES = ['forge', 'garrison', 'gate', 'guildboard', 'library', 'oak', 'posthouse', 'watchtower', 'windmill'];
export const GROUND_KEYS = ['grass', 'plaza', 'dirt', 'water', 'bridge'];
export const DEFAULT_WORLD_ID = 'forest';
export const KNOWN_WORLD_IDS = ['forest', 'edo', 'rome'];

const ALIASES = new Map([
  ['', 'forest'],
  ['herbarium', 'forest'],
  ['default', 'forest'],
  ['japan', 'edo'],
  ['feudal-japan', 'edo'],
  ['sengoku', 'edo'],
  ['kyoto', 'edo'],
  ['roman', 'rome'],
  ['ancient-rome', 'rome'],
  ['rzym', 'rome'],
]);

/** Returns a list of problems; an empty list means the manifest fits the template. */
export function validateWorldManifest(m) {
  const problems = [];
  if (!m || typeof m !== 'object') return ['manifest is not an object'];
  if (!/^[a-z0-9][a-z0-9-]{0,31}$/.test(String(m.id ?? ''))) problems.push('bad id');
  for (const role of WORLD_ROLES) {
    const r = m.map?.roles?.[role];
    if (!r?.sprite) problems.push(`role ${role}: no sprite`);
    if (!r?.name?.en || !r?.name?.pl) problems.push(`role ${role}: name needs en and pl`);
  }
  for (const key of GROUND_KEYS) {
    if (!m.map?.ground?.[key]) problems.push(`ground ${key} missing`);
  }
  for (const [name, spec] of Object.entries(m.map?.props ?? {})) {
    if (!m.map?.propTiles?.[spec.tile]) problems.push(`prop ${name}: tile ${spec.tile} has no texture`);
  }
  if (!m.name?.en || !m.name?.pl) problems.push('name needs en and pl');
  if (!m.story?.premise?.en || !m.story?.premise?.pl) problems.push('story premise needs en and pl');
  return problems;
}

export function createWorldRegistry(manifests = []) {
  const worlds = new Map();
  let active = DEFAULT_WORLD_ID;

  function register(manifest) {
    const problems = validateWorldManifest(manifest);
    if (problems.length > 0) throw new Error(`world ${manifest?.id ?? '?'}: ${problems.join('; ')}`);
    worlds.set(manifest.id, manifest);
  }

  /** Maps any stored or typed value to a registered world id (legacy theme names included). */
  function normalizeId(raw) {
    const s = String(raw ?? '').trim().toLowerCase();
    if (worlds.has(s)) return s;
    const alias = ALIASES.get(s);
    if (alias && (worlds.size === 0 || worlds.has(alias))) return alias;
    return DEFAULT_WORLD_ID;
  }

  const api = {
    register,
    normalizeId,
    has: (id) => worlds.has(id),
    get: (id) => worlds.get(normalizeId(id)) ?? null,
    list: () => [...worlds.values()],
    ids: () => [...worlds.keys()],
    size: () => worlds.size,
    setActive(id) {
      active = normalizeId(id);
      return active;
    },
    getActive: () => active,
    activeWorld: () => worlds.get(active) ?? worlds.get(DEFAULT_WORLD_ID) ?? null,
  };
  for (const m of manifests) register(m);
  return api;
}

const lang2 = (l) => (l === 'pl' ? 'pl' : 'en');

export function roleInfo(world, role, lang = 'en') {
  const r = world?.map?.roles?.[role];
  if (!r) return null;
  return { sprite: r.sprite, name: r.name[lang2(lang)] };
}

export function worldName(world, lang = 'en') {
  return world?.name?.[lang2(lang)] ?? '';
}

export function worldPremise(world, lang = 'en') {
  return world?.story?.premise?.[lang2(lang)] ?? '';
}

/** Vocabulary overrides for a language; keys are panel i18n keys. */
export function worldTerms(world, lang = 'en') {
  return world?.terms?.[lang2(lang)] ?? {};
}

/* A stored layout names props of the world it was generated in. After a world change the renderer
   substitutes a prop of the same family, so the layout keeps its shape and only changes its skin. */
export const PROP_FAMILY = {
  pine: 'tree', oak: 'tree', sakura: 'tree', bamboo: 'tree', cypress: 'tree', 'umbrella-pine': 'tree', olive: 'tree',
  bush: 'shrub', flowers: 'shrub',
  rock: 'rock',
  torii: 'feature', lantern: 'feature', statue: 'feature', 'column-ruin': 'feature',
};

/** Texture url, scale and anchor for a prop name, or null when the world has nothing of that kind.
    `pick` (0..1, e.g. a tile hash) chooses among same-family substitutes deterministically. */
export function propSpec(world, prop, pick = 0) {
  const props = world?.map?.props ?? {};
  let name = props[prop] ? prop : null;
  if (!name && PROP_FAMILY[prop]) {
    const same = Object.keys(props).filter((n) => PROP_FAMILY[n] === PROP_FAMILY[prop]);
    if (same.length > 0) name = same[Math.min(same.length - 1, Math.floor(pick * same.length))];
  }
  const spec = name ? props[name] : null;
  const url = spec ? world.map.propTiles?.[spec.tile] : null;
  return url ? { url, scale: spec.scale, anchor: spec.anchor } : null;
}

/** Every texture url the renderer must preload for a world. */
export function textureUrls(world) {
  if (!world?.map) return [];
  return [...Object.values(world.map.ground ?? {}), ...Object.values(world.map.propTiles ?? {})];
}

export async function loadWorldPacks(fetchFn, registry, ids = KNOWN_WORLD_IDS) {
  const results = await Promise.allSettled(
    ids.map(async (id) => {
      const res = await fetchFn(`/assets/worlds/${id}/world.json`);
      if (!res.ok) throw new Error(`world ${id}: HTTP ${res.status}`);
      registry.register(await res.json());
    }),
  );
  return results.filter((r) => r.status === 'rejected').map((r) => String(r.reason?.message ?? r.reason));
}

/** The shared registry the panel uses at run time. */
export const worlds = createWorldRegistry();

/** The six pin slots of the world map, with names in `lang`; null when the pack declares none. */
export function worldMapSlots(world, lang = 'en') {
  const slots = world?.map?.worldMapSlots;
  if (!Array.isArray(slots) || slots.length === 0) return null;
  return slots.map((s) => ({ x: s.x, y: s.y, name: s.name?.[lang2(lang)] ?? s.name?.en ?? '' }));
}
