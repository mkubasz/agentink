import test from 'node:test';
import assert from 'node:assert/strict';
import { missionInputError } from '../assets/app/mission-validation.js';

test('mission preview rejects partial values only for restricted profiles', () => {
  const profile = { allowed_models: ['sonnet'], allowed_efforts: ['high'] };
  for (const model of ['son', 'sample', 'sample12']) {
    assert.match(missionInputError({ model }, profile), /model/);
    assert.equal(missionInputError({ model }, {}), '');
  }
  assert.match(missionInputError({ effort: 'max' }, profile), /effort/);
  assert.equal(missionInputError({ model: 'sonnet', effort: 'high' }, profile), '');
  assert.equal(missionInputError({ model: '', effort: '' }, profile), '');
});

test('mission directories accept default, home and absolute paths', () => {
  for (const cwd of ['', '~', '~/repo', '/tmp', 'C:\\repo', '\\\\host\\share']) {
    assert.equal(missionInputError({ cwd }), '');
  }
  for (const cwd of ['folder', '../repo', '~user', 'C:relative']) {
    assert.match(missionInputError({ cwd }), /absolute/);
  }
});
