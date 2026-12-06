import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ahead, back, movedOnFrom, nextStep, popStep, prevStep, push, resetSteps } from './steps.js';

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

// The item page's Next and Previous, and n and N (w-baad): Next never shows
// an item already read; Previous walks back through what was visited.
test('Next after Previous skips the item read on the way back', () => {
  resetSteps();
  const order = ['t-6', 't-5', 't-4', 't-3', 't-2', 't-1'];
  const open = new Set(['t-2', 't-1']); // t-6..t-3 read by visiting them
  const isOpen = (id) => open.has(id);
  const autoNext = (here) => order.find((x) => x !== here && open.has(x)) ?? '';
  for (const id of ['t-6', 't-5', 't-4']) push(back, id); // Next, Next, Next: on t-3
  assert.equal(prevStep('t-3', () => true, order), 't-4'); // Previous: back to t-4, read
  push(ahead, 't-3');
  assert.equal(nextStep('t-4', isOpen, autoNext), 't-2'); // not t-3 again
  assert.deepEqual(ahead, []);
});

test('Next retraces forward to an item still open', () => {
  resetSteps();
  push(ahead, 'q-1'); // N came back from a question, still open
  assert.equal(nextStep('t-2', (id) => id === 'q-1', () => 't-9'), 'q-1');
});

test('Next skips pinned and read items however they are listed', () => {
  resetSteps();
  const open = new Set(['t-3']);
  const pinned = new Set(['t-2']);
  push(ahead, 't-2'); // pinned, read
  assert.equal(nextStep('t-1', (id) => open.has(id) && !pinned.has(id), () => 't-3'), 't-3');
});

test('Previous with no steps taken is the item before in the list, read or not', () => {
  resetSteps();
  assert.equal(prevStep('t-2', () => true, ['t-1', 't-2']), 't-1');
  assert.equal(prevStep('t-1', () => true, ['t-1', 't-2']), '');
});
