import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { offerSignIn, signInOffered } from '../assets/core/sign-in-again.js';
import { PANEL_I18N } from '../assets/steward/i18n.js';
import { el, installDocument } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

/** The two functions of app.js itself, with `answer` in place of the hub. */
function panel(answer) {
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const take = (start) => src.match(new RegExp(`${start}[\\s\\S]*?\\n\\}`))[0];
  return new Function('fetch', 'offerSignIn', 'el', 'state', `
    let bannerTimer = null;
    ${take('async function apiFetch\\(')}
    ${take('function showBanner\\(')}
    return { apiFetch, showBanner };
  `)(async () => answer(), offerSignIn, el, {});
}

const refused = (to) => new Response('{"error":"sign in"}', { status: 401, headers: to ? { 'X-AgentInk-Sign-In': to } : {} });

test('after its session ended the panel offers the sign-in page, and a message of a view does not cover it', async (t) => {
  const $ = installDocument(t, 'en');
  $('sign-in-banner').hidden = true;
  let answer = () => refused('/login');
  const { apiFetch, showBanner } = panel(() => answer());

  const err = await apiFetch('/v1/questions').catch((e) => e);
  assert.equal(err.status, 401);
  showBanner('Could not load the inbox: sign in', 'error');

  assert.equal($('sign-in-banner').hidden, false);
  assert.equal($('sign-in-link').href, '/login');

  // Another failure says nothing about the session; the next answer does.
  answer = () => new Response('{}', { status: 502 });
  await apiFetch('/v1/questions').catch(() => {});
  assert.equal($('sign-in-banner').hidden, false);

  answer = () => new Response('{}');
  await apiFetch('/v1/questions');
  assert.equal($('sign-in-banner').hidden, true);
});

test('while the sign-in page is offered the panel does not poll, and it loads again once the stream is back', async (t) => {
  const $ = installDocument(t, 'en');
  $('sign-in-banner').hidden = true;
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const asked = [];
  let resync;
  const ask = (name) => () => asked.push(name);
  new Function('createRealtimeClient', 'signInOffered', 'refreshReviews', 'scheduleRefresh', 'refreshOrders', 'refreshInbox', 'refreshMissions', `
    ${src.match(/function wireSSE\(\)[\s\S]*?\n\}/)[0]}
    wireSSE();
  `)((options) => {
    resync = options.onResync;
    return { addEventListener() {} };
  }, signInOffered, ask('reviews'), ask('all'), ask('orders'), ask('inbox'), ask('missions'));

  offerSignIn(refused('/login'));
  resync('fallback');
  assert.deepEqual(asked, []);

  // Signed in again in another tab: the stream opens, or the owner comes back to this one.
  resync('reconnect');
  assert.deepEqual(asked, ['reviews', 'all', 'orders']);
  asked.length = 0;
  resync('visibility');
  assert.deepEqual(asked, ['reviews', 'inbox', 'missions']);

  // A hub that is only away is still polled.
  offerSignIn(new Response('{}'));
  asked.length = 0;
  resync('fallback');
  assert.deepEqual(asked, ['reviews', 'inbox', 'missions']);
});

test('only a page of this origin is offered, and a hub without a sign-in page offers none', (t) => {
  const $ = installDocument(t, 'en');
  $('sign-in-banner').hidden = true;
  for (const to of ['', 'https://evil.example/login', '//evil.example/login', '/\\evil.example', 'javascript:alert(1)']) {
    offerSignIn(refused(to));
    assert.equal($('sign-in-banner').hidden, true, `offered ${to}`);
  }
});

test('the offer is its own alert in the page, in both languages', () => {
  const html = fs.readFileSync(path.join(ASSETS_DIR, 'index.html'), 'utf8');
  const banner = html.match(/<div id="sign-in-banner"[^>]*>[\s\S]*?<\/div>/)?.[0] ?? '';
  assert.match(banner, /role="alert"[^>]* hidden/);
  assert.match(banner, /<a id="sign-in-link"/);
  assert.doesNotMatch(banner, /<button/, 'it cannot be dismissed');
  for (const [, key] of banner.matchAll(/data-i18n="(\w+)"/g)) {
    assert.ok(PANEL_I18N.en[key] && PANEL_I18N.pl[key], key);
    assert.notEqual(PANEL_I18N.en[key], PANEL_I18N.pl[key]);
  }
});
