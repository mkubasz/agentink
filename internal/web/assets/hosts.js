/* INK-19: what the panel says about registered machines and the missions on
   them (ADR 0022). The hub sends reach, host_note, branch states and finding
   kinds as English codes; this module turns them into the owner's words and
   nowhere else does. Pure helpers return text and plain data, so node --test
   reads them without a DOM; the two render helpers build nodes with the
   panel's el(). A mission's status never changes because its machine went
   quiet: the panel only adds a note beside it. */

const REACH = {
  never_joined: 'jeszcze nie dołączyła',
  connected: 'połączona',
  reconnecting: 'łączy się ponownie',
  unknown: 'nieznana',
  incompatible: 'niezgodna',
  revoked: 'cofnięta',
};

/* Reaches worth a word beside a live mission. A reconnect under 60 s is not. */
const NOTED_REACH = new Set(['unknown', 'incompatible', 'revoked']);
const ENDED = new Set(['finished', 'failed', 'stopped']);
/* The first hook entry comes seconds after running; only a longer silence points at trust. */
const SILENT_AFTER_MS = 30_000;

const pluralPl = (n, one, few, many) => {
  if (n === 1) return one;
  const tens = n % 100;
  const ones = n % 10;
  return ones >= 2 && ones <= 4 && (tens < 10 || tens >= 20) ? few : many;
};

const commitsText = (n) => `${n} ${pluralPl(n, 'commit', 'commity', 'commitów')}`;

/** A time as "20.12, 08:00", in the panel's zone unless opts.timeZone says otherwise. */
export function formatWhen(iso, opts = {}) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return new Intl.DateTimeFormat('pl-PL', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: opts.timeZone,
  }).format(d);
}

export function hostReachText(reach) {
  return REACH[reach] ?? reach ?? '';
}

function sshUser(ssh) {
  const at = String(ssh || '').indexOf('@');
  return at > 0 ? ssh.slice(0, at) : '<użytkownik>';
}

function warningText(code, host) {
  switch (code) {
    case 'sshd_keepalive':
      return 'sshd nie sprawdza połączenia co 5 s: ustaw ClientAliveInterval 5 i ClientAliveCountMax 3 (blok z agentink-cli host install)';
    case 'no_linger':
      return `sesje giną po wylogowaniu, więc misja nie wystartuje: uruchom na maszynie loginctl enable-linger ${sshUser(host.ssh)}`;
    case 'can_push':
      return 'z maszyny da się zapisać na GitHubie: usuń to poświadczenie, gałęzie wypycha Mac';
    case 'no_oom_guard':
      return 'brak osłony pamięci (OOM): demon może zginąć przed agentem; ustaw OOMScoreAdjust=0 dla user@.service (blok z agentink-cli host install)';
    case 'install_mismatch':
      return 'nazwa należy do innej instalacji albo ta instalacja ma inną nazwę: cofnij maszynę (agentink-cli host revoke) i dodaj ją jeszcze raz';
    default:
      return code;
  }
}

function attentionText(item, opts) {
  const spec = item.spec_id ? `${item.spec_id}: ` : '';
  switch (item.kind) {
    case 'refused_item':
      return `${spec}hub odrzucił pozycję „${item.name}”: ${item.reason || 'bez powodu'}`;
    case 'rejected_text':
      return `${spec}hub nie przyjął tekstu ${item.name}; maszyna odłożyła go w ${item.path}`;
    case 'field_kept':
      return `${spec}hub zachował swoje pole „${item.name}”: ${item.reason || 'bez powodu'}`;
    case 'activity_gap': {
      const n = Number(item.count) || 0;
      const span = item.from || item.to ? ` z ${formatWhen(item.from, opts)}–${formatWhen(item.to, opts)}` : '';
      // The hub's reason repeats these numbers in English, so it is left out.
      return `${spec}luka w aktywności: ${n} ${pluralPl(n, 'wpis', 'wpisy', 'wpisów')}${span}`;
    }
    default:
      return `${spec}${item.name || item.kind}${item.reason ? `: ${item.reason}` : ''}`;
  }
}

/** One machine of GET /v1/hosts, as the hosts list shows it. */
export function hostListView(host, opts = {}) {
  const reach = host?.reach ?? '';
  const detail = [];
  if (reach === 'incompatible') {
    detail.push(
      `demon ma protokół ${host.protocol ?? '?'}${host.version ? ` (wersja ${host.version})` : ''}: zaktualizuj ink na maszynie do wersji huba, do tego czasu nie dostaje misji`,
    );
  }
  if ((reach === 'unknown' || reach === 'reconnecting' || reach === 'incompatible') && host.last_seen) {
    detail.push(`ostatni kontakt ${formatWhen(host.last_seen, opts)}`);
  }
  if (reach === 'never_joined') detail.push('czeka na agentink-cli host join z kodem z agentink-cli host add');
  if (reach === 'revoked') detail.push('cofnięta: nie dostaje poleceń ani nie wysyła pozycji');
  if (host.limit) detail.push(`misje ${host.live ?? 0} z ${host.limit}`);
  if (host.projects?.length) detail.push(`projekty: ${host.projects.join(', ')}`);
  if (host.waiting_items) detail.push(`${host.waiting_items} ${pluralPl(host.waiting_items, 'pozycja czeka', 'pozycje czekają', 'pozycji czeka')} na hub`);
  if (host.ssh) detail.push(`ssh ${host.ssh}`);
  const name = host?.name ?? '';
  return {
    name,
    reach,
    reachText: hostReachText(reach),
    incompatible: reach === 'incompatible',
    detail,
    warnings: (host.warnings ?? []).map((code) => ({ code, text: warningText(code, host) })),
    attention: (host.attention ?? []).map((item) => ({
      id: item.id,
      kind: item.kind,
      at: formatWhen(item.at, opts),
      text: attentionText(item, opts),
      dismiss: { method: 'DELETE', path: `/v1/hosts/${encodeURIComponent(name)}/attention/${encodeURIComponent(item.id)}` },
    })),
  };
}

/** The mission dialog's choices: this Mac, then every machine not revoked. */
export function hostOptions(hosts) {
  const out = [{ value: '', label: 'Ten Mac' }];
  for (const h of hosts ?? []) {
    if (!h?.name || h.reach === 'revoked') continue;
    out.push({ value: h.name, label: `${h.name} · ${hostReachText(h.reach)}` });
  }
  return out;
}

/** What the dialog says about a launch on a machine before it is sent. */
export function hostPreviewNotes(preview, hostName) {
  if (!preview || !hostName) return [];
  const out = [];
  if (preview.reach && preview.reach !== 'connected') {
    out.push({ level: 'error', text: `${hostName} nie jest połączona (${hostReachText(preview.reach)}): misja nie wystartuje` });
  }
  if (preview.limit_full) out.push({ level: 'error', text: `${hostName} ma pełny limit misji` });
  if (preview.spec_busy) out.push({ level: 'error', text: 'ten spec ma już trwającą misję na maszynie' });
  const missing = Number(preview.missing_commits) || 0;
  if (missing > 0) {
    out.push({
      level: 'warn',
      text: `w punkcie startu${preview.start_ref ? ` (${preview.start_ref})` : ''} brakuje ${missing} ${missing === 1 ? 'commita' : 'commitów'} z Maca: wypchnij je, jeśli agent ma je widzieć`,
    });
  } else if (preview.start_ref) {
    out.push({ level: 'info', text: `punkt startu: ${preview.start_ref}` });
  }
  return out;
}

const HUB_ERRORS = [
  ['the machine is not connected', (h) => `${h} nie jest połączona: misja nie wystartuje`],
  ['the machine has not answered yet', (h) => `${h} jeszcze nie odpowiedziała: spróbuj za chwilę`],
  ['runs as many missions as it may', (h) => `${h} ma pełny limit misji`],
  ['the spec has a live mission on a machine', () => 'ten spec ma już trwającą misję na maszynie'],
  ['another version of ink than the hub', (h) => `${h} ma inną wersję ink niż hub (niezgodna)`],
  ['the mission is on another machine', () => 'misja jest na innej maszynie'],
  ['unknown machine', (h) => `hub nie zna maszyny ${h}`],
  ['has no origin on GitHub', () => 'projekt nie ma originu na GitHubie, więc maszyna go nie sklonuje'],
  ['has its own folder', () => 'maszyna ma własny folder projektu: zostaw pole folderu puste'],
  ['project not found', () => 'misja na maszynie potrzebuje projektu: wybierz go w polu projektu'],
];

/** A hub refusal of a launch on a machine, in the owner's words. */
export function hostErrorText(message, hostName) {
  const msg = String(message ?? '');
  const host = hostName || 'maszyna';
  for (const [needle, say] of HUB_ERRORS) if (msg.includes(needle)) return say(host);
  const refused = msg.indexOf('the machine refused');
  if (refused >= 0) {
    const why = msg.slice(refused + 'the machine refused'.length).replace(/^[:\s]+/, '');
    return `${host} odmówiła${why ? `: ${why}` : ''}`;
  }
  return msg;
}

function hostNoteText(note, host) {
  /* A cut daemon, a Rex timeout and an unknown program all end as uncertain:
     the panel names the machine to look at, never a cause. */
  if (note === 'cloning') return { kind: 'note', level: 'info', text: `${host} pobiera repozytorium` };
  if (note === 'preparing the folder') return { kind: 'note', level: 'info', text: `${host} przygotowuje katalog` };
  if (note === 'uncertain') {
    return {
      kind: 'note',
      level: 'warn',
      text: `Niepewne: nie wiadomo, czy agent ruszył; sprawdź na ${host} (agentink-cli host status). Drugi agent nie startuje sam; Stop zamyka jej panel na ${host}, a gdy nie może, mówi dlaczego.`,
    };
  }
  let m = /^stop is waiting for (.+)$/.exec(note);
  if (m) return { kind: 'note', level: 'warn', text: `Zatrzymanie czeka na ${m[1]}: misja zatrzyma się, gdy maszyna wróci` };
  m = /^waiting for (.+)$/.exec(note);
  if (m) return { kind: 'note', level: 'info', text: `Czeka na ${m[1]}: polecenie startu jest zapisane i pójdzie, gdy maszyna je odbierze` };
  return { kind: 'note', level: 'info', text: note };
}

/* A spec's or mission's worktree sits under .agentink/worktrees/ in the clone;
   trust is given to the clone, so it carries to the next worktree. */
function cloneDir(remoteDir) {
  return String(remoteDir ?? '').replace(/\/\.agentink\/worktrees\/[^/]+\/?$/, '');
}

/** What the panel adds to a mission on a machine; null for one of this Mac. */
export function missionHostView(mission, host, opts = {}) {
  const name = mission?.host;
  if (!name) return null;
  const active = !ENDED.has(mission.status);
  const reach = host?.reach ?? '';
  const notes = [];
  const where = mission.remote_dir ? `, w ${mission.remote_dir}` : '';
  notes.push({ kind: 'place', level: 'info', text: `Na maszynie ${name}${where}${mission.origin === 'terminal' ? ' (sesja z terminala)' : ''}` });
  if (active && NOTED_REACH.has(reach)) {
    const seen = host?.last_seen ? `, ostatni kontakt ${formatWhen(host.last_seen, opts)}` : '';
    notes.push({ kind: 'reach', level: 'warn', text: `${name}: ${hostReachText(reach)}${seen}. Misja trwa dalej; jej stan wróci z maszyną.` });
  }
  const note = mission.host_note ? hostNoteText(mission.host_note, name) : null;
  if (note) notes.push(note);
  if (mission.host_skipped?.length) notes.push({ kind: 'skipped', level: 'info', text: `pominięto: ${mission.host_skipped.join(', ')}` });
  // ADR 0022: AgentInk never writes Claude's folder trust; a launch may clone a
  // project nobody added, so an agent that never spoke points at that step.
  // No started time in the view: updated_at is when the mission went running,
  // since nothing else moves it before the first hook entry.
  const since = Date.parse(mission.updated_at || mission.created_at || '');
  const now = opts.now ?? Date.now();
  const silentLong = Number.isFinite(since) && now - since >= SILENT_AFTER_MS;
  if (mission.status === 'running' && mission.origin !== 'terminal' && !mission.activity_state && silentLong) {
    const dir = cloneDir(mission.remote_dir) || 'klonie projektu';
    notes.push({
      kind: 'silent',
      level: 'warn',
      text: `Agent jeszcze się nie odezwał. Jeśli to pierwsza misja tego projektu na ${name}, uruchom raz \`claude\` w ${dir} na ${name} i zaufaj folderowi; AgentInk nie zapisuje tej zgody za ciebie.`,
    });
  }
  return {
    host: name,
    badge: active && NOTED_REACH.has(reach) ? `${name} · ${hostReachText(reach)}` : name,
    stopWaiting: /^stop is waiting for /.test(mission.host_note ?? ''),
    uncertain: mission.host_note === 'uncertain',
    notes,
  };
}

const UNCHECKED_WARNING = 'Na pewno? Commity nie zostały sprawdzone';

/** What a finding says; `pushable` when the panel offers to push the branch anyway. */
function findingText(f, pushable) {
  switch (f.kind) {
    case 'secret':
      return `możliwy sekret w ${f.file}${f.line ? `:${f.line}` : ''}${f.rule ? ` (${f.rule})` : ''}; wartości panel nie pokazuje`;
    case 'terminal_commit':
      return `commit ${f.commit}${f.subject ? ` „${f.subject}”` : ''} powstał w terminalu, poza misją`;
    case 'ci_file':
      return `zmiana w ${f.file}: po wypchnięciu uruchomi się na GitHubie (CI)`;
    case 'remote_changed':
      return `gałąź na GitHubie ma commit ${f.commit}${f.subject ? ` „${f.subject}”` : ''}, którego push by nie zachował`;
    case 'not_launched_here':
      return 'tej misji nie uruchomił ten hub: zna ją tylko z listy maszyny';
    case 'spec_file':
      return `zmiana pliku specy ${f.file}: tego nie da się wypchnąć mimo to`;
    case 'unchecked':
      return pushable
        ? 'commity nie zostały sprawdzone (powód wyżej): „Wypchnij mimo to” wyśle je na GitHub bez sprawdzenia'
        : 'commity nie zostały sprawdzone (powód wyżej)';
    default:
      return [f.kind, f.file, f.commit].filter(Boolean).join(' ');
  }
}

/** A mission's branch (ADR 0022): what happened to it and what the owner may do. */
export function branchView(branch, missionId) {
  if (!branch) return null;
  const name = branch.name ?? '';
  const n = Number(branch.commits) || 0;
  const id = encodeURIComponent(missionId ?? '');
  const release = (body, kind, label) => ({ kind, label, method: 'POST', path: `/v1/missions/${id}/push/release`, body });
  const drop = branch.commit
    ? { kind: 'drop', label: 'Porzuć', confirm: 'Na pewno porzucić?', method: 'POST', path: `/v1/missions/${id}/push/drop`, body: { commit: branch.commit } }
    : null;
  // The hub says which findings no release lets out (final); the panel offers no button for them.
  const held = branch.held ?? [];
  const pushable = held.length > 0 && held.every((f) => !f.final);
  const findings = held.map((f) => ({ id: f.finding, kind: f.kind, text: findingText(f, pushable), releasable: !f.final }));
  const unchecked = findings.some((f) => f.kind === 'unchecked');
  let summary = name;
  const actions = [];
  switch (branch.state) {
    case 'none':
      summary = `${name}: brak commitów`;
      break;
    case 'waiting':
      // The hub says when it holds the commit (copied); how many commits GitHub lacks it knows after its check.
      summary = branch.copied
        ? `${name}: czeka na wypchnięcie; commity są już na Macu`
        : `${name}: czeka na Maca; commity są tylko na maszynie`;
      if (drop) actions.push(drop);
      break;
    case 'held':
      summary = `${name}: wstrzymana przed GitHubem, ${commitsText(n)}`;
      // What the hub did not check it checks again on an empty release.
      if (unchecked) actions.push(release({ findings: [] }, 'retry', 'Spróbuj ponownie'));
      // Only exactly the findings shown are released; unchecked commits after a warning.
      if (pushable) {
        const push = release({ findings: findings.map((f) => f.id) }, 'release', 'Wypchnij mimo to');
        actions.push(unchecked ? { ...push, confirm: UNCHECKED_WARNING } : push);
      }
      if (drop) actions.push(drop);
      break;
    case 'failed':
      summary = `${name}: push nieudany, ${commitsText(n)}`;
      actions.push(release({ findings: [] }, 'retry', 'Spróbuj ponownie'));
      if (drop) actions.push(drop);
      break;
    case 'pushed':
      summary = `${name}: wypchnięta na GitHub, ${commitsText(n)}`;
      break;
    case 'dropped':
      summary = `${name}: porzucona; commity zostają na Macu do sprzątania`;
      break;
    default:
      summary = `${name}: ${branch.state ?? ''}`;
  }
  return { name, state: branch.state ?? '', summary, error: branch.error ?? '', at: branch.at ?? '', findings, actions };
}

/** The Changes summary of a machine's mission: whose copy and how old. */
export function changesHostNotes(data, opts = {}) {
  if (!data?.host) return [];
  const out = [`stan z ${data.host}${data.as_of ? ` z ${formatWhen(data.as_of, opts)}` : ''}`];
  const n = Number(data.spec_files) || 0;
  if (n) out.push(`${n} ${pluralPl(n, 'plik', 'pliki', 'plików')} specy poza listą: tekst specy trzyma hub`);
  return out;
}

const noteClass = (level) => `host-note host-note-${level || 'info'}`;

/** The host block of a mission card: its notes and its branch with buttons. */
export function renderMissionHost(el, mission, host, opts = {}) {
  const view = missionHostView(mission, host, opts);
  if (!view) return null;
  const kids = view.notes.map((n) =>
    el('p', { class: noteClass(n.level), role: n.level === 'warn' ? 'status' : null, dataset: { kind: n.kind } }, n.text),
  );
  const branch = branchView(mission.branch, mission.mission_id ?? mission.id);
  if (branch) {
    const buttons = branch.actions.map((a) => {
      const btn = el('button', { type: 'button', class: `btn btn-quiet btn-xs${a.kind === 'drop' ? ' btn-danger-quiet' : ''}`, dataset: { action: a.kind } }, a.label);
      btn.addEventListener('click', () => {
        // A drop, or a push of unchecked commits, cannot be taken back: the first click only asks.
        if (a.confirm && btn.dataset.armed !== '1') {
          btn.dataset.armed = '1';
          btn.textContent = a.confirm;
          return;
        }
        opts.onBranchAction?.(a, btn);
      });
      return btn;
    });
    kids.push(
      el(
        'div',
        { class: `host-branch host-branch-${branch.state}` },
        el('p', { class: 'host-branch-summary mono-meta' }, branch.summary),
        branch.error ? el('p', { class: 'host-branch-error mono-meta' }, branch.error) : null,
        branch.findings.length ? el('ul', { class: 'host-findings' }, ...branch.findings.map((f) => el('li', { dataset: { kind: f.kind } }, f.text))) : null,
        buttons.length ? el('div', { class: 'host-branch-actions' }, ...buttons) : null,
      ),
    );
  }
  return el('section', { class: 'mission-host', 'aria-label': `Maszyna ${view.host}` }, ...kids);
}

/** The machines beside the Missions list; null when none is registered. */
export function renderHostsPanel(el, hosts, opts = {}) {
  const list = (hosts ?? []).filter((h) => h?.name);
  if (!list.length) return null;
  const items = list.map((h) => {
    const v = hostListView(h, opts);
    const attention = v.attention.map((a) => {
      const btn = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', dataset: { attention: a.id }, 'aria-label': `Odrzuć: ${a.text}` }, 'Odrzuć');
      btn.addEventListener('click', () => opts.onDismiss?.(a, btn));
      return el('li', { class: 'host-attention' }, el('span', {}, a.at ? `${a.at} · ${a.text}` : a.text), btn);
    });
    return el(
      'li',
      { class: `host-item host-reach-${v.reach}`, dataset: { host: v.name } },
      el('div', { class: 'host-item-head' }, el('strong', {}, v.name), el('span', { class: `pill host-pill host-pill-${v.reach}` }, v.reachText)),
      v.detail.length ? el('p', { class: 'host-detail mono-meta' }, v.detail.join(' · ')) : null,
      v.warnings.length ? el('ul', { class: 'host-warnings' }, ...v.warnings.map((w) => el('li', { dataset: { code: w.code } }, w.text))) : null,
      attention.length ? el('ul', { class: 'host-attention-list' }, ...attention) : null,
    );
  });
  return el('section', { class: 'hosts-panel', 'aria-label': 'Maszyny' }, el('h3', { class: 'hosts-title' }, 'Maszyny'), el('ul', { class: 'hosts-list' }, ...items));
}
