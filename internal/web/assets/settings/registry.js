/* Settings registry (INK-41, ADR 0026): one list that drives the anchor rail,
   the section containers and the search. Pure module, no DOM, so node --test
   covers it. Text lives in PANEL_I18N under the keys named here. */

export const SETTINGS_GROUPS = [
  { id: 'interface', titleKey: 'setGroupInterface' },
  { id: 'steward', titleKey: 'setGroupSteward' },
  { id: 'hub', titleKey: 'setGroupHub' },
];

/* rowKeys name the i18n keys of the labels and help lines inside a section;
   search reads them, so a row can be found without a per-row registry entry. */
export const SETTINGS_SECTIONS = [
  {
    id: 'interface',
    group: 'interface',
    titleKey: 'setSecInterface',
    subKey: 'setSecInterfaceSub',
    rowKeys: [
      'interfaceLanguage', 'interfaceLanguageHint',
      'setRowWorld', 'setRowWorldHelp',
      'setRowAppearance', 'setRowAppearanceHelp',
      'optDensity', 'setRowDensityHelp',
      'optZoom', 'setRowZoomHelp',
    ],
  },
  {
    id: 'steward',
    group: 'steward',
    titleKey: 'setSecSteward',
    subKey: 'setSecStewardSub',
    rowKeys: [
      'enableLabel', 'assistantName', 'activeProvider', 'defaultPermMode',
      'maxIterLabel', 'tempLabel', 'extraPromptLabel',
    ],
  },
  {
    id: 'providers',
    group: 'steward',
    titleKey: 'setSecProviders',
    subKey: 'setSecProvidersSub',
    rowKeys: ['fieldBinary', 'fieldModel', 'fieldApiKey', 'fieldBaseUrl', 'fieldEndpoint', 'testConnection'],
  },
  {
    id: 'improve',
    group: 'steward',
    titleKey: 'setSecImprove',
    subKey: 'setSecImproveSub',
    rowKeys: ['setRowImprove'],
  },
  {
    id: 'hub',
    group: 'hub',
    titleKey: 'setSecHub',
    subKey: 'setSecHubSub',
    rowKeys: ['maxActiveMissionsTitle', 'maxActiveMissionsLabel', 'maxActiveMissionsHint', 'operatorProfilesHeading', 'profileWorkflowLabel'],
  },
  {
    id: 'about',
    group: 'hub',
    titleKey: 'setSecAbout',
    subKey: 'setSecAboutSub',
    rowKeys: ['setRowVersion', 'setRowDataDir', 'setRowPanelAddr'],
  },
];

export const DEFAULT_SETTINGS_SECTION = SETTINGS_SECTIONS[0].id;

function sectionText(section, t) {
  const parts = [t[section.titleKey], t[section.subKey]];
  for (const k of section.rowKeys) parts.push(t[k]);
  return parts.filter((p) => typeof p === 'string').join('\n').toLowerCase();
}

/* Sections whose title, sub-line or any row text contains the query. */
export function filterSections(sections, query, t) {
  const q = String(query ?? '').trim().toLowerCase();
  if (!q) return sections.slice();
  return sections.filter((s) => sectionText(s, t).includes(q));
}

/* '#settings' or '#settings/<id>' -> section id; any other hash -> null.
   An unknown id falls back to the first section instead of failing. */
export function parseSettingsHash(hash) {
  const clean = String(hash ?? '').replace(/^#/, '').trim().toLowerCase();
  const [view, id = ''] = clean.split('/');
  if (view !== 'settings') return null;
  return SETTINGS_SECTIONS.some((s) => s.id === id) ? id : DEFAULT_SETTINGS_SECTION;
}

export function settingsHash(id) {
  return !id || id === DEFAULT_SETTINGS_SECTION || !SETTINGS_SECTIONS.some((s) => s.id === id)
    ? '#settings'
    : `#settings/${id}`;
}

/* tops: [{id, top}] in document order, top relative to the pane's scroll origin.
   The current section is the last one whose top is at or above the offset. */
export function currentSectionId(tops, scrollTop) {
  let cur = tops[0]?.id ?? '';
  for (const s of tops) {
    if (s.top <= scrollTop) cur = s.id;
    else break;
  }
  return cur;
}

const LIMITS = {
  max_iterations: { min: 1, max: 30, integer: true, msgKey: 'setErrIterations' },
  temperature: { min: 0, max: 2, integer: false, msgKey: 'setErrTemperature' },
  max_active_missions: { min: 1, max: 500, integer: true, msgKey: 'setErrMissions' },
};

/* '' when the value is acceptable, otherwise an i18n key for the error. */
export function validateStewardField(field, raw) {
  if (field === 'name') return String(raw ?? '').trim() ? '' : 'setErrName';
  const rule = LIMITS[field];
  if (!rule) return '';
  const text = String(raw ?? '').trim();
  if (text === '') return rule.msgKey;
  const n = Number(text);
  if (!Number.isFinite(n) || n < rule.min || n > rule.max) return rule.msgKey;
  if (rule.integer && !Number.isInteger(n)) return rule.msgKey;
  return '';
}
