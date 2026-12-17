import { test } from 'node:test';
import assert from 'node:assert/strict';
import { nextAt, whenLabel } from './screenat.js';

test('nextAt is the next time the clock shows it', () => {
  const now = new Date(2026, 11, 17, 22, 10);
  assert.deepEqual(nextAt('23:00', now), new Date(2026, 11, 17, 23, 0));
  assert.deepEqual(nextAt('09:30', now), new Date(2026, 11, 18, 9, 30));
  assert.deepEqual(nextAt('22:10', now), new Date(2026, 11, 18, 22, 10));
  assert.equal(nextAt('24:00', now), null);
  assert.equal(nextAt('', now), null);
});

test('whenLabel names the day only when it is not today', () => {
  const now = new Date(2026, 11, 17, 22, 10);
  assert.doesNotMatch(whenLabel(new Date(2026, 11, 17, 23, 0), now), /tomorrow|[A-Z][a-z]{2} /);
  assert.match(whenLabel(new Date(2026, 11, 18, 9, 30), now), /^tomorrow /);
  assert.doesNotMatch(whenLabel(new Date(2026, 11, 20, 9, 30), now), /tomorrow/);
});
