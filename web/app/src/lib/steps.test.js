import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ahead, back, movedOnFrom, popStep, push, resetSteps } from './steps.js';

test('N returns to the item the page moved on from, though the list no longer shows it', () => {
  resetSteps();
  const shown = new Set(['t-2', 't-3']); // q-1 was answered: out of Needs you
  const listed = (id) => shown.has(id);
  movedOnFrom('q-1'); // answered q-1; the page opened t-2
  assert.equal(popStep(back, 't-2', listed), 'q-1');
});

test('n steps to items the list dropped are skipped', () => {
  resetSteps();
  const listed = (id) => id === 't-2';
  push(back, 't-1'); // n from t-1, which has since left the list
  assert.equal(popStep(back, 't-2', listed), '');
});

test('the page moving on forgets what N had retraced, and never retraces to here', () => {
  resetSteps();
  const listed = () => true;
  push(ahead, 't-9'); // N had come back from t-9
  push(back, 't-2');
  movedOnFrom('t-2'); // then the user answered t-2, the item shown
  assert.deepEqual(ahead, []);
  assert.equal(popStep(back, 't-2', listed), ''); // both entries are t-2 itself
});

test('the history keeps the last 100 steps', () => {
  resetSteps();
  for (let i = 0; i < 150; i++) push(back, `t-${i}`);
  assert.equal(back.length, 100);
  assert.equal(back[0], 't-50');
});
