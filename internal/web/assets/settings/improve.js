/* Which models write and judge an improvement run (INK-2, D19), in Settings. The choice is
   kept in the hub, so it is sent by a button and shown as saved only when the hub said so. */

import { setChildren } from '../core/dom.js';
import { clean } from '../core/plain-text.js';
import { companiesOf } from '../app/orders-improve.js';

const STR = {
  en: {
    legend: 'Who writes the changes and who judges them',
    names: { claude_pair: 'Claude writes, another Claude judges', claude_gemini: 'Claude writes, Gemini judges', one_model: 'One model does both' },
    notes: {
      claude_pair: 'Two models of one company.',
      claude_gemini: 'Two companies: your decisions and the text go to both.',
      one_model: 'It judges its own changes, so its counts are worth less.',
    },
    line: (writer, judge, companies) => `writes: ${writer} · judges: ${judge} · the text goes to: ${companies}`,
    and: ' and ',
    off: (why) => `Cannot be used now: ${why || 'not set up'}`,
    save: 'Save', saved: 'Saved. A run that is going keeps its own models.',
    failed: (why) => `Not saved: ${why}`,
    unread: (why) => `The setting could not be read: ${why}`,
  },
  pl: {
    legend: 'Kto pisze zmiany, a kto je ocenia',
    names: { claude_pair: 'Claude pisze, inny Claude ocenia', claude_gemini: 'Claude pisze, Gemini ocenia', one_model: 'Jeden model robi jedno i drugie' },
    notes: {
      claude_pair: 'Dwa modele jednej firmy.',
      claude_gemini: 'Dwie firmy: Twoje decyzje i tekst trafiają do obu.',
      one_model: 'Ocenia własne zmiany, więc jego liczby są mniej warte.',
    },
    line: (writer, judge, companies) => `pisze: ${writer} · ocenia: ${judge} · tekst trafia do: ${companies}`,
    and: ' i ',
    off: (why) => `Teraz nie da się użyć: ${why || 'nieskonfigurowany'}`,
    save: 'Zapisz', saved: 'Zapisane. Trwający przebieg zostaje przy swoich modelach.',
    failed: (why) => `Nie zapisano: ${why}`,
    unread: (why) => `Nie udało się odczytać ustawienia: ${why}`,
  },
};

export function createImproveSettings({ el, apiFetch }) {
  const said = el('p', { class: 'mono-meta', role: 'status' });
  let data = null;
  let choice = '';
  let sending = false;

  const text = () => STR[document.documentElement.lang === 'pl' ? 'pl' : 'en'];

  async function show() {
    try {
      const got = await apiFetch('/v1/improve/settings');
      const untouched = !data || choice === data.strategy;
      data = got;
      if (untouched) choice = got.strategy;
      said.textContent = '';
    } catch (err) {
      said.textContent = text().unread(clean(err.message));
    }
    draw();
  }

  function draw() {
    const body = document.getElementById('settings-body-improve');
    const t = text();
    if (!data) {
      setChildren(body, said);
      return;
    }
    setChildren(body, el('form', { class: 'improve-settings', onSubmit: save },
      el('fieldset', { class: 'improve-fieldset is-stacked' }, el('legend', { class: 'field-label' }, t.legend), ...data.strategies.map((s) => row(t, s))),
      el('button', { type: 'submit', class: 'btn btn-primary btn-sm' }, t.save),
      said));
  }

  function row(t, s) {
    const id = `improve-strategy-${s.id}`;
    const off = [s.writer, s.judge].map((m) => data.models.find((x) => x.provider === m.provider && x.model === m.model) ?? m).find((m) => !m.available);
    const node = el('input', {
      type: 'radio', name: 'improve-strategy', id, value: s.id, 'aria-describedby': `${id}-note`,
      onChange: () => {
        choice = s.id;
        said.textContent = '';
      },
    });
    node.checked = choice === s.id;
    return el('div', { class: 'improve-strategy' },
      el('label', { for: id, class: 'improve-radio' }, node, ` ${t.names[s.id] ?? s.id}`),
      el('div', { id: `${id}-note`, class: 'mono-meta' },
        el('div', {}, t.notes[s.id] ?? ''),
        el('div', {}, t.line(s.writer.model, s.judge.model, companiesOf([s.writer, s.judge], t.and))),
        off ? el('div', { class: 'check-note' }, t.off(clean(off.hint))) : null));
  }

  async function save(e) {
    e.preventDefault();
    if (sending) return;
    sending = true;
    try {
      data = await apiFetch('/v1/improve/settings', { method: 'PUT', body: JSON.stringify({ strategy: choice }) });
      choice = data.strategy;
      said.textContent = text().saved;
    } catch (err) {
      said.textContent = text().failed(clean(err.message));
    }
    sending = false;
  }

  return { show, draw };
}
