/**
 * Translates known Go hub HTTP refusal messages to Polish when the panel
 * language is 'pl', preserving English and unknown technical details cleanly.
 * @module core/hub-errors
 */

/* Where a run of a model ended, and why. What a program printed stays as it is. */
function improveFailure([, step, test, when, why]) {
  const place = test
    ? `Złoty test ${test}, ${when === 'before' ? 'przed zmianami' : 'po zmianach'}`
    : { 'judge, before': 'Ocena przed zmianami', 'judge, after': 'Ocena po zmianach', writer: 'Pisanie zmian' }[step];
  const words = why
    .replace(/^on the decisions kept from it: /, 'na odłożonych decyzjach: ')
    .replace(/ did not answer in (\S+)$/, ' nie odpowiada od $1')
    .replace(/ answered with more than (\d+) KB$/, ': odpowiedź ma ponad $1 KB')
    .replace(/ gave no answer that can be read, twice: /, ': dwa razy odpowiedź, której nie da się odczytać: ');
  return `${place}: ${words}`;
}

const PL_REFUSAL_RULES = [
  /* httpapi.LocalLaunchGuard */
  {
    match: /httpapi:\s*mission dispatch is refused when --http-allow-any is enabled/i,
    pl: 'Operacja lokalna jest zablokowana, gdy włączono --http-allow-any.',
  },
  {
    match: /httpapi:\s*(?:non-loopback peer address rejected|mission dispatch requires a loopback peer IP)/i,
    pl: 'Operacja lokalna wymaga połączenia z localhost (loopback).',
  },
  /* httpapi.LoopbackGuard */
  {
    match: /httpapi:\s*non-loopback Host header rejected/i,
    pl: 'Odrzucono żądanie z nielokalnym nagłówkiem Host.',
  },
  {
    match: /httpapi:\s*cross-(?:site|origin) request rejected/i,
    pl: 'Odrzucono żądanie międzydomenowe (cross-origin).',
  },
  {
    match: /httpapi:\s*malformed Origin header/i,
    pl: 'Nieprawidłowy nagłówek Origin.',
  },
  {
    match: /httpapi:\s*Content-Type (?:must be )?application\/json(?: required)?/i,
    pl: 'Wymagany jest nagłówek Content-Type: application/json.',
  },
  /* httpapi.Decode & general HTTP */
  {
    match: /httpapi:\s*bad JSON body/i,
    pl: 'Nieprawidłowa treść JSON żądania.',
  },
  {
    match: /httpapi:\s*read body/i,
    pl: 'Nie udało się odczytać treści żądania.',
  },
  {
    match: /httpapi:\s*internal server error/i,
    pl: 'Wewnętrzny błąd serwera huba.',
  },
  /* projects/domain & projects/modulemap */
  {
    match: /projects:\s*module path must be (?:a file or a folder )?inside the project/i,
    pl: 'Ścieżka modułu musi być plikiem lub folderem względnym wewnątrz projektu.',
  },
  {
    match: /projects:\s*module path is in the map twice/i,
    pl: 'Ta ścieżka modułu występuje na liście dwukrotnie.',
  },
  {
    match: /projects:\s*importance and priority are high or low/i,
    pl: 'Waga i priorytet modułu muszą mieć wartość high albo low.',
  },
  {
    match: /projects:\s*module text is too long/i,
    pl: 'Tekst w opisie modułu jest za długi.',
  },
  {
    match: /projects:\s*too many entries in the module map/i,
    pl: 'Za dużo wpisów na mapie modułów.',
  },
  {
    match: /projects:\s*(?:bad production branch|production ref must be a branch or a tag)/i,
    pl: 'Gałąź produkcyjna musi być poprawną nazwą gałęzi lub tagu (np. origin/main).',
  },
  {
    match: /projects:\s*a dependency names another registered project/i,
    pl: 'Zależność musi wskazywać inny zarejestrowany projekt.',
  },
  {
    match: /projects:\s*no such project/i,
    pl: 'Nie znaleziono takiego projektu.',
  },
  {
    match: /projects:\s*slug must be lowercase letters, digits and hyphens/i,
    pl: 'Slug projektu może zawierać tylko małe litery, cyfry i myślniki.',
  },
  {
    match: /projects:\s*path must be absolute/i,
    pl: 'Ścieżka projektu musi być bezwzględna.',
  },
  {
    match: /projects:\s*specs_dir must be a relative path inside the project/i,
    pl: 'Katalog specyfikacji musi być ścieżką względną wewnątrz projektu.',
  },
  {
    match: /modulemap:\s*the module map changed in the meantime/i,
    pl: 'Mapa modułów zmieniła się w innym oknie — przeładuj ją i zapisz ponownie.',
  },
  /* orders/improve */
  {
    match: /^(?:orders: )?the change is written, but not all of it is recorded: (.+)$/is,
    pl: (m) => `Zmiana jest zapisana, ale nie wszystko udało się odnotować: ${m[1]}`,
  },
  {
    match: /orders:.*the text has changed since this run/i,
    pl: 'Tekst zmienił się od tego przebiegu, więc nic nie zapisano. Uruchom nowy przebieg.',
  },
  {
    match: /orders:.*an improvement run is going, of (.+)$/i,
    pl: (m) => `Trwa już przebieg ulepszania: ${m[1]}.`,
  },
  {
    match: /orders:.*the decisions of (\S+) so far are kept to check the judge/i,
    pl: (m) => `Dotychczasowe decyzje w projekcie ${m[1]} są odłożone do sprawdzenia sędziego.`,
  },
  {
    match: /orders:.* (\S+) has no decision of yours to judge by yet/i,
    pl: (m) => `W projekcie ${m[1]} nie ma jeszcze Twojej decyzji, według której można oceniać.`,
  },
  {
    match: /orders:.* (\S+) is closed, a run improves open specs/i,
    pl: (m) => `${m[1]} jest zamknięty, a przebieg ulepsza tylko otwarte specy.`,
  },
  {
    match: /orders:.*change (\d+): .+ already$/i,
    pl: (m) => `Zmiana ${m[1]} jest już rozstrzygnięta.`,
  },
  {
    match: /orders:.*the run is .+(?: already|nothing in it waits for you)$/i,
    pl: 'Ten przebieg już się skończył.',
  },
  {
    match: /orders:.*there is no text to improve/i,
    pl: 'Nie ma tekstu do ulepszenia.',
  },
  {
    match: /orders:.*a (spec|prompt) in a run is at most (\d+) KB, this one has (\d+)/i,
    pl: (m) => `${m[1] === 'spec' ? 'Spec' : 'Prompt'} w przebiegu może mieć najwyżej ${m[2]} KB, ten ma ${m[3]}.`,
  },
  {
    match: /orders:.*a spec's extra file in a run is at most (\d+) KB, this one has (\d+)/i,
    pl: (m) => `Dodatkowy plik speca w przebiegu może mieć najwyżej ${m[1]} KB, ten ma ${m[2]}.`,
  },
  {
    match: /orders:.*a run needs the project whose decisions/i,
    pl: 'Wybierz projekt, na którego decyzjach przebieg ma być sprawdzany.',
  },
  {
    match: /orders:.* (\S+ \S+) cannot write or judge here/i,
    pl: (m) => `Model ${m[1]} nie może tu pisać ani oceniać.`,
  },
  {
    match: /orders:.*no model, no score: (\S+ \S+) is not available: (.+)$/i,
    pl: (m) => `Model ${m[1]} jest niedostępny: ${m[2]}`,
  },
  {
    match: /orders:.*the judge has no instructions, the prompt of (\S+) is empty/i,
    pl: (m) => `Sędzia nie ma instrukcji: prompt ${m[1]} jest pusty.`,
  },
  {
    match: /orders:.*specflow: spec not found/i,
    pl: 'Nie ma już tego speca.',
  },
  {
    match: /orders:.*specflow: the folder is not a checkout of the project/i,
    pl: 'Ten folder nie jest kopią roboczą projektu.',
  },
  {
    match: /orders:.*the text it replaces is not there exactly once/i,
    pl: 'Tekst, który ta zmiana zastępuje, nie występuje dokładnie raz.',
  },
  {
    match: /orders:.*it touches a protected part of the spec/i,
    pl: 'Zmiana dotyka chronionej części speca.',
  },
  {
    match: /^orders: it changes nothing$/i,
    pl: 'Ta zmiana niczego nie zmienia.',
  },
  {
    match: /^orders: it gives no reason$/i,
    pl: 'Ta zmiana nie ma uzasadnienia.',
  },
  {
    match: /^orders: it names no case, so nothing can test it$/i,
    pl: 'Ta zmiana nie wskazuje żadnej decyzji, więc nie da się jej sprawdzić.',
  },
  {
    match: /^orders: it names (".*"), which is no case of this run$/is,
    pl: (m) => `Ta zmiana wskazuje ${m[1]}, a takiej decyzji nie ma w tym przebiegu.`,
  },
  {
    match: /^orders: it does not go together with a change before it$/i,
    pl: 'Ta zmiana nie zgadza się z wcześniejszą zmianą.',
  },
  {
    match: /^orders: a run keeps at most (\d+)$/i,
    pl: (m) => `Przebieg zachowuje najwyżej ${m[1]} zmian.`,
  },
  {
    match: /^orders: the text would be over (\d+) KB$/i,
    pl: (m) => `Tekst miałby ponad ${m[1]} KB.`,
  },
  {
    match: /orders:.*specflow: the spec is closed/i,
    pl: 'Ten spec jest już zamknięty, więc nic nie zapisano.',
  },
  {
    match: /^orders: (?:the (judge, before|judge, after|writer)|the golden test ("[^"]*"), (before|after)): (.+)$/is,
    pl: improveFailure,
  },
  {
    match: /orders: order not found/i,
    pl: 'Tego już nie ma. Odśwież stronę.',
  },
  /* projects/village */
  {
    match: /village:\s*invalid layout(?::\s*(.+))?$/i,
    pl: (m) => (m[1] ? `Nieprawidłowy układ wioski (${m[1]}).` : 'Nieprawidłowy układ wioski.'),
  },
  {
    match: /village:\s*project not found/i,
    pl: 'Nie znaleziono projektu dla wioski.',
  },
  {
    match: /village:\s*project has no repository path/i,
    pl: 'Projekt nie ma przypisanej ścieżki repozytorium.',
  },
];

/**
 * Formats a hub error or refusal message for display in the active UI language.
 * @param {unknown} err
 * @param {string} [lang]
 * @returns {string}
 */
export function formatHubError(err, lang) {
  const raw = err instanceof Error ? err.message : String(err ?? '').trim();
  if (!raw) return '';
  const activeLang =
    lang ||
    (typeof document !== 'undefined' && document.documentElement?.lang === 'pl' ? 'pl' : 'en');
  if (activeLang !== 'pl') return raw;

  for (const rule of PL_REFUSAL_RULES) {
    const m = rule.match.exec(raw);
    if (m) {
      return typeof rule.pl === 'function' ? rule.pl(m) : rule.pl;
    }
  }
  return raw;
}
