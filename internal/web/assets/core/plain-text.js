/**
 * Text that an agent, a repository or a machine wrote, fit to be shown. The rule is
 * the hub's (internal/platform/plaintext) and both are tested by one table.
 * @module core/plain-text
 */

// Wide on purpose, and spelled as in the hub: a browser's own list of emoji differs.
const EMOJI = '\\p{So}\\u{1F000}-\\u{1FAFF}‼⁉ℹ↔⤴⤵〰〽◻-◾';
const STYLE = '[\\ufe0e\\ufe0f]';
// A joiner between two emoji and one style after a symbol belong to what is seen.
const PART_OF_EMOJI = `(?<=[${EMOJI}]${STYLE}?)\\u200d(?=[${EMOJI}])|(?<=[${EMOJI}0-9#*])${STYLE}`;
const INVISIBLE = `(?!${PART_OF_EMOJI})[\\p{Cf}\\p{Zl}\\p{Zp}\\p{Default_Ignorable_Code_Point}]`;
const CONTROL = '[\\0-\\x08\\x0b-\\x1f\\x7f-\\x9f]';

// A string for the terminal (a title, a link) ends on its line, before the next
// sequence; one that does not hides nothing and stays as text.
const STRING = '(?:[^\\x07\\x1b\\n\\x90\\x98\\x9b-\\x9f]*(?:\\x07|\\x9c|\\x1b\\\\))?';
const SEQUENCE = new RegExp(
  `(?:\\x1b\\[|\\x9b)[0-?]*[ -/]*[@-~]?|(?:\\x1b[\\]PX^_]|[\\x90\\x98\\x9d-\\x9f])${STRING}|\\x1b(?:[ -/]*[0-~])?|${CONTROL}`,
  'gu',
);
const INVISIBLE_CHARS = new RegExp(INVISIBLE, 'gu');

/** What a code editor must not leave to the eye: controls, too. */
export const SPECIAL_CHARS = new RegExp(`${CONTROL}|\\ufffc|${INVISIBLE}`, 'gu');

/** ‹U+202E›, or the picture of a control character. */
export function nameOf(code) {
  if (code < 0x20) return String.fromCodePoint(0x2400 + code);
  if (code === 0x7f) return '␡';
  return `‹U+${code.toString(16).toUpperCase().padStart(4, '0')}›`;
}

/** Without terminal sequences and controls; what is invisible is written out. */
export function clean(value) {
  const text = String(value ?? '').toWellFormed();
  return text.replace(SEQUENCE, '').replace(INVISIBLE_CHARS, (char) => nameOf(char.codePointAt(0)));
}

/** `clean` on one line. */
export function line(value) {
  return clean(value).replace(/^ *[\n\t][ \n\t]*/, '').replace(/ *[\n\t][ \n\t]*$/, '').replace(/ *[\n\t][ \n\t]*/g, ' ');
}

/** A copy of a value from JSON with `clean` over every text and name in it. */
export function cleanAll(value) {
  if (typeof value === 'string') return clean(value);
  if (value === null || typeof value !== 'object') return value;
  if (Array.isArray(value)) return value.map(cleanAll);
  return Object.fromEntries(Object.entries(value).map(([name, v]) => [clean(name), cleanAll(v)]));
}

/** `JSON.parse`, with `clean` over what an escape in it stood for. */
export function unpackJSON(text) {
  return cleanAll(JSON.parse(text));
}

/** A text with every character that does not show written out, controls too: for a
    text that the owner approves as it is. */
export function spell(text) {
  return pieces([String(text ?? '')])[0].map((p) => p.text ?? p.mark).join('');
}

/** The parts of one text in order, each split so that a special character is apart. */
export function pieces(texts) {
  const whole = texts.join('');
  const found = [...whole.matchAll(SPECIAL_CHARS)];
  let next = 0;
  let end = 0; // of this part
  let from = 0; // what no piece holds yet
  return texts.map((text) => {
    const out = [];
    end += text.length;
    while (next < found.length && found[next].index < end) {
      const { 0: char, index } = found[next];
      next += 1;
      if (index > from) out.push({ text: whole.slice(from, index) });
      const code = char.codePointAt(0);
      out.push({ mark: nameOf(code), code });
      from = index + char.length;
    }
    if (from < end) out.push({ text: whole.slice(from, end) });
    from = Math.max(from, end);
    return out;
  });
}
