/**
 * Native Intl-powered formatting for relative timestamps, durations, lists,
 * and compact metrics (zero third-party date/number dependencies).
 * @module core/format
 */

/** @type {Array<[Intl.RelativeTimeFormatUnit, number]>} */
const RELATIVE_UNITS = [
  ['year', 365 * 24 * 60 * 60],
  ['month', 30 * 24 * 60 * 60],
  ['week', 7 * 24 * 60 * 60],
  ['day', 24 * 60 * 60],
  ['hour', 60 * 60],
  ['minute', 60],
  ['second', 1],
];

/** @type {Map<string, Intl.RelativeTimeFormat>} */
const rtfCache = new Map();

/**
 * Format a timestamp relative to `now` using Intl.RelativeTimeFormat.
 * @param {Date | string | number} input
 * @param {{ now?: number, locale?: string, numeric?: 'always' | 'auto' }} [options]
 * @returns {string}
 */
export function formatRelativeTime(input, options = {}) {
  const { now = Date.now(), locale = 'en', numeric = 'auto' } = options;
  const ts = input instanceof Date ? input.getTime() : new Date(input).getTime();
  if (!Number.isFinite(ts)) {
    return '';
  }
  const diffSec = Math.round((ts - now) / 1000);
  if (Math.abs(diffSec) < 5) {
    return numeric === 'auto' ? 'just now' : '0 seconds ago';
  }
  const cacheKey = `${locale}:${numeric}`;
  let rtf = rtfCache.get(cacheKey);
  if (!rtf) {
    rtf = new Intl.RelativeTimeFormat(locale, { numeric });
    rtfCache.set(cacheKey, rtf);
  }
  for (const [unit, unitSeconds] of RELATIVE_UNITS) {
    if (Math.abs(diffSec) >= unitSeconds || unit === 'second') {
      return rtf.format(Math.trunc(diffSec / unitSeconds), unit);
    }
  }
  return '';
}

/**
 * Format a human-readable list using Intl.ListFormat.
 * @param {string[]} items
 * @param {{ locale?: string, style?: 'long' | 'short' | 'narrow', type?: 'conjunction' | 'disjunction' | 'unit' }} [options]
 * @returns {string}
 */
export function formatList(items, options = {}) {
  if (!Array.isArray(items) || items.length === 0) {
    return '';
  }
  const { locale = 'en', style = 'long', type = 'conjunction' } = options;
  return new Intl.ListFormat(locale, { style, type }).format(items);
}

/**
 * Format a compact metric count (e.g. 1.2K, 3.4M) using Intl.NumberFormat.
 * @param {number} value
 * @param {string} [locale]
 * @returns {string}
 */
export function formatCompactNumber(value, locale = 'en') {
  if (!Number.isFinite(value)) {
    return '0';
  }
  return new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 }).format(value);
}

/**
 * Format an elapsed millisecond duration concisely.
 * @param {number} ms
 * @returns {string}
 */
export function formatDuration(ms) {
  if (!Number.isFinite(ms) || ms < 0) {
    return '0ms';
  }
  if (ms < 1000) {
    return `${Math.round(ms)}ms`;
  }
  const totalSec = ms / 1000;
  if (totalSec < 60) {
    return `${totalSec.toFixed(1)}s`;
  }
  const mins = Math.floor(totalSec / 60);
  const secs = Math.floor(totalSec % 60);
  if (mins < 60) {
    return `${mins}m ${String(secs).padStart(2, '0')}s`;
  }
  const hrs = Math.floor(mins / 60);
  const remMins = mins % 60;
  return `${hrs}h ${String(remMins).padStart(2, '0')}m`;
}
