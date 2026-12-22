import test from 'node:test';
import assert from 'node:assert/strict';
import { placeOptionValue, resolvePlaceId } from '../assets/app/place-picker.js';

const places = [
  { id: 'roma', name: { en: 'Rome', pl: 'Rzym' } },
  { id: 'carthago-nova', name: { en: 'New Carthage', pl: 'Nowa Kartagina' } },
];

test('a place option shows the localized name and the stored id', () => {
  assert.equal(placeOptionValue(places[0], 'pl'), 'Rzym · roma');
  assert.equal(placeOptionValue(places[1], 'en'), 'New Carthage · carthago-nova');
});

test('typed or picked text resolves to a place id', () => {
  assert.equal(resolvePlaceId('Rzym · roma', places, 'pl'), 'roma');
  assert.equal(resolvePlaceId('  rzym ', places, 'pl'), 'roma');
  assert.equal(resolvePlaceId('carthago-nova', places, 'en'), 'carthago-nova');
  assert.equal(resolvePlaceId('Atlantis', places, 'en'), '');
  assert.equal(resolvePlaceId('', places, 'en'), '');
});
