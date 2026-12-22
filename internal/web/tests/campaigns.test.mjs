import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import {
  campaignProgress, campaignRef, formatYear, localized, theatreExpedition, theatreStatus,
} from '../assets/app/campaigns.js';
import { PANEL_I18N } from '../assets/steward/i18n.js';

const here = dirname(fileURLToPath(import.meta.url));
const rome = JSON.parse(readFileSync(join(here, '../assets/worlds/rome/campaigns.json'), 'utf8')).campaigns;

test('Rome has the four campaigns the owner asked for', () => {
  assert.deepEqual(rome.map((c) => c.id), ['growth-of-rome', 'punic-wars', 'gaul', 'near-east']);
  const ids = rome.flatMap((c) => c.theatres.map((t) => campaignRef(c, t)));
  assert.equal(new Set(ids).size, ids.length, 'theatre refs are unique');
  assert.ok(ids.includes('punic-wars/zama') && ids.includes('gaul/alesia'));
});

test('theatre status is derived from the expeditions', () => {
  const ref = 'punic-wars/cannae';
  const exp = (status, r = ref) => ({ id: status, campaign_ref: r, status });
  assert.equal(theatreStatus([], ref), 'open');
  assert.equal(theatreStatus([exp('running')], ref), 'underway');
  assert.equal(theatreStatus([exp('planned')], ref), 'underway');
  assert.equal(theatreStatus([exp('failed'), exp('stopped')], ref), 'open');
  assert.equal(theatreStatus([exp('running'), exp('done')], ref), 'conquered');
  assert.equal(theatreStatus([exp('done', 'gaul/alesia')], ref), 'open');
  assert.equal(theatreExpedition([exp('running'), exp('done')], ref).status, 'done');
});

test('campaign progress counts conquered and underway theatres', () => {
  const c = rome[1];
  const exps = [
    { campaign_ref: 'punic-wars/zama', status: 'done' },
    { campaign_ref: 'punic-wars/cannae', status: 'running' },
  ];
  assert.deepEqual(campaignProgress(c, exps), { conquered: 1, underway: 1, total: c.theatres.length });
});

test('years read as BC or AD in both languages', () => {
  assert.equal(formatYear(-216, 'en'), '216 BC');
  assert.equal(formatYear(-216, 'pl'), '216 p.n.e.');
  assert.equal(formatYear(14, 'en'), '14 AD');
  assert.equal(localized({ en: 'a', pl: 'b' }, 'pl'), 'b');
});

test('every campaign string the view needs exists in both languages', () => {
  for (const lang of ['en', 'pl']) {
    for (const k of ['campHeading', 'campProgress', 'campLaunch', 'campOpenExpedition', 'camp_open', 'camp_underway', 'camp_conquered']) {
      assert.ok(PANEL_I18N[lang][k], `${lang}.${k}`);
    }
  }
});

test('every theatre place exists on the empire map, and the mapped theatres are placed', () => {
  const map = JSON.parse(readFileSync(join(here, '../assets/worlds/rome/empire-cities.json'), 'utf8'));
  const ids = new Set(map.places.map((p) => p.id));
  const theatres = rome.flatMap((c) => c.theatres);
  const missing = theatres.filter((t) => t.place && !ids.has(t.place)).map((t) => `${t.id} -> ${t.place}`);
  assert.deepEqual(missing, []);
  assert.ok(theatres.filter((t) => t.place).length >= 18);
  for (const p of map.places) assert.ok(p.x >= 0 && p.x < map.width && p.y >= 0 && p.y < map.height, p.id);
});

test('campaign casts name characters that exist, and every faction has a label', () => {
  const chars = JSON.parse(readFileSync(join(here, '../assets/worlds/rome/characters.json'), 'utf8')).characters;
  const ids = new Set(chars.map((c) => c.id));
  for (const c of rome) for (const id of c.characters ?? []) assert.ok(ids.has(id), `${c.id}: ${id}`);
  for (const lang of ['en', 'pl']) for (const f of new Set(chars.map((c) => c.faction))) assert.ok(PANEL_I18N[lang][`charFaction_${f}`], `${lang} ${f}`);
});
