import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import {
  KNOWN_WORLD_IDS, WORLD_ROLES, createWorldRegistry, propSpec, roleInfo,
  textureUrls, validateWorldManifest, worldMapSlots, worldName, worldPremise, worldTerms,
} from '../assets/app/worlds.js';
import { PANEL_I18N } from '../assets/steward/i18n.js';

const assets = join(dirname(fileURLToPath(import.meta.url)), '..', 'assets');
const load = (id) => JSON.parse(readFileSync(join(assets, 'worlds', id, 'world.json'), 'utf8'));
const reg = () => createWorldRegistry(KNOWN_WORLD_IDS.map(load));

test('every known world fits the template', () => {
  for (const id of KNOWN_WORLD_IDS) assert.deepEqual(validateWorldManifest(load(id)), [], id);
});

test('every texture a world references exists on disk', () => {
  for (const id of KNOWN_WORLD_IDS) {
    const w = load(id);
    const urls = [...textureUrls(w), w.map.island, ...WORLD_ROLES.map((r) => w.map.roles[r].sprite)];
    for (const u of urls) assert.ok(existsSync(join(assets, u.replace('/assets/', ''))), `${id}: ${u}`);
  }
});

test('world terms override existing panel keys only', () => {
  for (const id of KNOWN_WORLD_IDS) {
    const w = load(id);
    for (const lang of ['en', 'pl']) {
      for (const key of Object.keys(worldTerms(w, lang))) {
        assert.ok(key in PANEL_I18N[lang], `${id}/${lang}: unknown term key ${key}`);
      }
    }
  }
});

test('forest and edo keep the exact sprites and names they had before the pack move', () => {
  const r = reg();
  assert.equal(roleInfo(r.get('forest'), 'forge', 'en').sprite, '/assets/sprites/forge.png');
  assert.equal(roleInfo(r.get('forest'), 'library', 'pl').name, 'Zielnik');
  assert.equal(roleInfo(r.get('edo'), 'garrison', 'en').name, 'Tenshu Keep');
  assert.equal(roleInfo(r.get('edo'), 'forge', 'pl').sprite, '/assets/sprites/edo/forge.webp');
});

test('rome fills every role and speaks Roman', () => {
  const rome = reg().get('rome');
  for (const role of WORLD_ROLES) assert.match(roleInfo(rome, role, 'en').sprite, /^\/assets\/worlds\/rome\/sprites\//);
  assert.equal(roleInfo(rome, 'garrison', 'en').name, 'Castra');
  assert.equal(worldTerms(rome, 'en').navScout, 'Expeditions');
  assert.equal(worldTerms(rome, 'pl').navScout, 'Wyprawy');
  assert.match(worldName(rome, 'pl'), /Rzym/);
  assert.ok(worldPremise(rome, 'en').length > 20);
  assert.ok(rome.capabilities.includes('conquests'));
});

test('registry normalizes legacy theme names and unknown values', () => {
  const r = reg();
  assert.equal(r.normalizeId('Sengoku'), 'edo');
  assert.equal(r.normalizeId('japan'), 'edo');
  assert.equal(r.normalizeId('Rzym'), 'rome');
  assert.equal(r.normalizeId('herbarium'), 'forest');
  // Unknown values fall back to the default world (Rome); the empty legacy value still means the old forest theme.
  assert.equal(r.normalizeId('atlantis'), 'rome');
  assert.equal(r.normalizeId(undefined), 'forest');
});

test('exactly one world is active and it defaults to rome', () => {
  const r = reg();
  assert.equal(r.getActive(), 'rome');
  assert.equal(r.setActive('forest'), 'forest');
  assert.equal(r.activeWorld().id, 'forest');
  assert.equal(r.setActive('nope'), 'rome');
});

test('props resolve to a texture, scale and anchor', () => {
  const r = reg();
  assert.deepEqual(propSpec(r.get('forest'), 'pine'), { url: '/assets/tiles/forest/pine.webp', scale: 0.82, anchor: 0.88 });
  assert.equal(propSpec(r.get('rome'), 'cypress').url, '/assets/worlds/rome/tiles/cypress.webp');
  // A prop from another world is replaced by one of the same family, deterministically.
  assert.equal(propSpec(r.get('rome'), 'sakura', 0).url, '/assets/worlds/rome/tiles/cypress.webp');
  assert.equal(propSpec(r.get('rome'), 'sakura', 0.99).url, '/assets/worlds/rome/tiles/olive.webp');
  assert.equal(propSpec(r.get('forest'), 'sakura', 0).url, '/assets/tiles/forest/pine.webp');
  // A family the world has nothing for yields nothing, and unknown props are never guessed.
  assert.equal(propSpec(r.get('forest'), 'torii'), null);
  assert.equal(propSpec(r.get('rome'), 'dragon'), null);
});

test('the registry rejects a manifest with a missing role', () => {
  const w = load('edo');
  delete w.map.roles.forge;
  assert.throws(() => createWorldRegistry([w]), /role forge/);
});

test('rome theme.css holds tokens only and is scoped', () => {
  const css = readFileSync(join(assets, 'worlds', 'rome', 'theme.css'), 'utf8');
  assert.match(css, /:root\[data-world="rome"\]/);
  assert.doesNotMatch(css, /url\(|@import|expression\(/);
});

test('every world declares six map slots, and Rome has its own', () => {
  for (const id of KNOWN_WORLD_IDS) {
    const slots = worldMapSlots(load(id), 'en');
    assert.equal(slots.length, 6, id);
    for (const s of slots) assert.ok(s.x >= 0 && s.x <= 100 && s.y >= 0 && s.y <= 100 && s.name, id);
  }
  const rome = worldMapSlots(load('rome'), 'pl');
  assert.equal(rome[4].name, 'Forum centralne');
  assert.notDeepEqual(rome.map((s) => [s.x, s.y]), worldMapSlots(load('forest'), 'pl').map((s) => [s.x, s.y]));
  assert.equal(worldMapSlots({}, 'en'), null);
});

test('both SSE event lists carry WorldSelected, so a world change reaches every open panel', () => {
  for (const f of ['core/realtime.js', 'core/sse-worker.js']) {
    assert.match(readFileSync(join(assets, f), 'utf8'), /'WorldSelected'/, f);
  }
});
