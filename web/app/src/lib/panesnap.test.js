import test from 'node:test';
import assert from 'node:assert/strict';
import { MAGNET, SLACK, snapPane } from './panesnap.js';

const side = { min: 160, max: 560, def: 248, shut: false };

test('the pane follows the pointer between its limits', () => {
  assert.deepEqual(snapPane(300, side), { hide: false, width: 300 });
  assert.deepEqual(snapPane(900, side), { hide: false, width: 560 });
});

test('it holds at its minimum, then snaps shut at half of it', () => {
  assert.deepEqual(snapPane(120, side), { hide: false, width: 160 });
  assert.deepEqual(snapPane(80, side), { hide: false, width: 160 });
  assert.equal(snapPane(79, side).hide, true);
  assert.equal(snapPane(-40, side).hide, true);
});

test('shut, it opens again only a little further out', () => {
  const shut = { ...side, shut: true };
  assert.equal(snapPane(80, shut).hide, true);
  assert.equal(snapPane(80 + SLACK - 1, shut).hide, true);
  assert.deepEqual(snapPane(80 + SLACK, shut), { hide: false, width: 160 });
});

test('near its default width it settles on it', () => {
  assert.equal(snapPane(248 + MAGNET, side).width, 248);
  assert.equal(snapPane(248 - MAGNET, side).width, 248);
  assert.equal(snapPane(248 + MAGNET + 1, side).width, 257);
});

test('a default that does not fit the window is no target, and the minimum wins over the maximum', () => {
  assert.equal(snapPane(300, { min: 280, max: 300, def: 305, shut: false }).width, 300);
  assert.equal(snapPane(400, { min: 280, max: 200, def: 500, shut: false }).width, 280);
});
