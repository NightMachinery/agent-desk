import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ahead, back, movedOnFrom, nextStep, peekNext, popStep, prevStep, push, resetSteps, stepped } from './steps.js';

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

// The item page's Next and Previous, and n and N: Next first retraces what
// Previous stepped back over, read or not (w-scg9), like a browser's
// Forward; with nothing to retrace it goes to the next open item.
test('Next after Previous returns to the item Previous left, though read', () => {
  resetSteps();
  const order = ['t-6', 't-5', 't-4', 't-3', 't-2', 't-1'];
  const listed = (id) => order.includes(id);
  const autoNext = () => 't-2';
  for (const id of ['t-6', 't-5', 't-4']) push(back, id); // Next, Next, Next: on t-3
  assert.equal(prevStep('t-3', listed, order), 't-4'); // Previous: back to t-4
  push(ahead, 't-3');
  stepped('t-4');
  assert.equal(peekNext('t-4', listed, autoNext), 't-3');
  assert.equal(nextStep('t-4', listed, autoNext), 't-3'); // back to t-3, read
  stepped('t-3');
  assert.equal(nextStep('t-3', listed, autoNext), 't-2'); // trail done: the next open item
});

test('Opening another item drops the trail Previous left', () => {
  resetSteps();
  push(ahead, 't-3');
  stepped('t-4');
  // The user opened t-8 from the list: a new step, as in a browser.
  assert.equal(peekNext('t-8', () => true, () => 't-2'), 't-2');
  assert.equal(nextStep('t-8', () => true, () => 't-2'), 't-2');
  assert.deepEqual(ahead, []);
});

test('Next skips a retraced item that left the list', () => {
  resetSteps();
  push(ahead, 't-3');
  push(ahead, 't-9'); // dismissed since
  stepped('t-4');
  assert.equal(nextStep('t-4', (id) => id !== 't-9', () => 't-2'), 't-3');
});

test('Previous with no steps taken is the item before in the list, read or not', () => {
  resetSteps();
  assert.equal(prevStep('t-2', () => true, ['t-1', 't-2']), 't-1');
  assert.equal(prevStep('t-1', () => true, ['t-1', 't-2']), '');
});
