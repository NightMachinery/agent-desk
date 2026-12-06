// npm test (node --test)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { toastBottom } from './toastfloor.js';

const box = (top, bottom, left = 0, right = 400) => ({ top, bottom, left, right });

test('nothing in the way: the toasts stay at the bottom', () => {
  assert.equal(toastBottom([], 800, 60, 0, 400, 300), 800);
  assert.equal(toastBottom([box(100, 200)], 800, 60, 0, 400, 300), 800);
});

test('they climb over Previous / Next and the docked box stacked on it', () => {
  // stepper 750..800, docked box 560..750
  assert.equal(toastBottom([box(750, 800), box(560, 750)], 800, 60, 0, 400, 300), 560);
});

test('a control a little above the stepper, within the toasts height, is climbed too', () => {
  assert.equal(toastBottom([box(750, 800), box(700, 720)], 800, 60, 0, 400, 300), 700);
  // farther up than the toasts are tall: left alone
  assert.equal(toastBottom([box(750, 800), box(600, 640)], 800, 60, 0, 400, 300), 750);
});

test('a control beside the toasts does not lift them, and they never go above top', () => {
  assert.equal(toastBottom([box(750, 800, 500, 900)], 800, 60, 0, 400, 300), 800);
  assert.equal(toastBottom([box(750, 800), box(100, 750)], 800, 60, 0, 400, 300), 300);
});
