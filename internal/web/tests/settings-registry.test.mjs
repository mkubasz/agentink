import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  currentSectionId,
  filterSections,
  parseSettingsHash,
  settingsHash,
  validateStewardField,
} from '../assets/settings/registry.js';
import { hashToView, viewToHash } from '../assets/app/workflow-metrics.js';
import { PANEL_I18N, STEWARD_I18N } from '../assets/steward/i18n.js';

const html = readFileSync(new URL('../assets/index.html', import.meta.url), 'utf8');

test('section ids are unique and every section belongs to a known group', () => {
  const ids = SETTINGS_SECTIONS.map((s) => s.id);
  assert.equal(new Set(ids).size, ids.length);
  const groups = new Set(SETTINGS_GROUPS.map((g) => g.id));
  for (const s of SETTINGS_SECTIONS) assert.ok(groups.has(s.group), `${s.id}: unknown group ${s.group}`);
});

test('every title, sub-line, group and row key exists in English and Polish', () => {
  for (const lang of ['en', 'pl']) {
    const dict = { ...STEWARD_I18N[lang], ...PANEL_I18N[lang] };
    for (const g of SETTINGS_GROUPS) assert.equal(typeof dict[g.titleKey], 'string', `${lang}:${g.titleKey}`);
    for (const s of SETTINGS_SECTIONS) {
      assert.equal(typeof dict[s.titleKey], 'string', `${lang}:${s.titleKey}`);
      assert.equal(typeof dict[s.subKey], 'string', `${lang}:${s.subKey}`);
      for (const k of s.rowKeys) assert.equal(typeof dict[k], 'string', `${lang}:${k}`);
    }
  }
});

test('index.html carries one section container per registry entry', () => {
  for (const s of SETTINGS_SECTIONS) {
    assert.ok(html.includes(`data-settings-section="${s.id}"`), `missing container for ${s.id}`);
  }
});

test('search matches a section title, a row label and a row help text, ignoring case', () => {
  const t = { ...STEWARD_I18N.en, ...PANEL_I18N.en };
  const ids = (q) => filterSections(SETTINGS_SECTIONS, q, t).map((s) => s.id);
  assert.deepEqual(ids(''), SETTINGS_SECTIONS.map((s) => s.id));
  assert.deepEqual(ids('   '), SETTINGS_SECTIONS.map((s) => s.id));
  assert.ok(ids('PROVIDERS').includes('providers'));
  assert.ok(ids('density').includes('interface'));
  assert.ok(ids('temperature').includes('steward'));
  assert.deepEqual(ids('zzz-no-such-setting'), []);
});

test('hash parsing resolves the view, the section and bad input', () => {
  assert.equal(parseSettingsHash('#settings'), 'interface');
  assert.equal(parseSettingsHash('#settings/providers'), 'providers');
  assert.equal(parseSettingsHash('#SETTINGS/Hub'), 'hub');
  assert.equal(parseSettingsHash('#settings/nope'), 'interface');
  assert.equal(parseSettingsHash('#world'), null);
  assert.equal(parseSettingsHash(''), null);
  assert.equal(settingsHash('providers'), '#settings/providers');
  assert.equal(settingsHash('interface'), '#settings');
  assert.equal(settingsHash('nope'), '#settings');
});

test('the current section follows the scroll offset', () => {
  const tops = [
    { id: 'a', top: 0 },
    { id: 'b', top: 400 },
    { id: 'c', top: 900 },
  ];
  assert.equal(currentSectionId(tops, 0), 'a');
  assert.equal(currentSectionId(tops, 399), 'a');
  assert.equal(currentSectionId(tops, 400), 'b');
  assert.equal(currentSectionId(tops, 5000), 'c');
  assert.equal(currentSectionId(tops, -20), 'a');
  assert.equal(currentSectionId([], 100), '');
});

test('steward field validation covers the edges', () => {
  assert.equal(validateStewardField('max_iterations', '1'), '');
  assert.equal(validateStewardField('max_iterations', '30'), '');
  assert.notEqual(validateStewardField('max_iterations', '0'), '');
  assert.notEqual(validateStewardField('max_iterations', '31'), '');
  assert.notEqual(validateStewardField('max_iterations', '2.5'), '');
  assert.equal(validateStewardField('temperature', '0'), '');
  assert.equal(validateStewardField('temperature', '2'), '');
  assert.notEqual(validateStewardField('temperature', '2.1'), '');
  assert.notEqual(validateStewardField('temperature', ''), '');
  assert.equal(validateStewardField('max_active_missions', '500'), '');
  assert.notEqual(validateStewardField('max_active_missions', '501'), '');
  assert.notEqual(validateStewardField('name', '   '), '');
  assert.equal(validateStewardField('name', 'Estate Steward'), '');
  assert.equal(validateStewardField('unknown', 'x'), '');
});

test('the settings hash is a view and no existing view hash changes', () => {
  assert.equal(hashToView('#campaigns'), 'campaigns');
  assert.equal(viewToHash('campaigns'), '#campaigns');
  assert.equal(hashToView('#settings'), 'settings');
  assert.equal(hashToView('#settings/providers'), 'settings');
  assert.equal(hashToView('#settingsx'), null);
  assert.equal(viewToHash('settings'), '#settings');
  for (const [hash, view] of [['#world', 'world'], ['#board', 'kanban'], ['#kanban', 'kanban'], ['#plans', 'plans'], ['#nope', null]]) {
    assert.equal(hashToView(hash), view);
  }
  assert.equal(viewToHash('kanban'), '#board');
});
