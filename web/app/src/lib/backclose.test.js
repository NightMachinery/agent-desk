import { test } from 'node:test';
import assert from 'node:assert/strict';
import { backCloser } from './backclose.js';

// A history of URL + state entries, with Back firing popstate.
function fakeWindow(url = '#/') {
  const entries = [{ url, state: null }];
  let at = 0;
  const listeners = [];
  const timers = [];
  const w = {
    history: {
      get state() {
        return entries[at].state;
      },
      pushState(state) {
        entries.splice(at + 1, Infinity, { url: entries[at].url, state });
        at++;
      },
      back() {
        if (at > 0) at--;
        listeners.forEach((f) => f());
      },
    },
    addEventListener: (_, f) => listeners.push(f),
    setTimeout: (f) => timers.push(f),
    navigate(u) {
      entries.splice(at + 1, Infinity, { url: u, state: null });
      at++;
    },
    tick: () => timers.splice(0).forEach((f) => f()),
    get url() {
      return entries[at].url;
    },
    get depth() {
      return at;
    },
  };
  return w;
}

test('Back closes the open overlay, not the page', () => {
  const w = fakeWindow();
  const closeOnBack = backCloser(w);
  let closed = 0;
  closeOnBack(() => closed++);
  assert.equal(w.depth, 1);
  w.history.back(); // the phone's Back
  assert.equal(closed, 1);
  assert.equal(w.depth, 0);
  assert.equal(w.url, '#/');
});

test('an overlay closed another way takes its entry back', () => {
  const w = fakeWindow();
  const closeOnBack = backCloser(w);
  let closed = 0;
  const release = closeOnBack(() => closed++);
  release();
  w.tick();
  assert.equal(w.depth, 0);
  assert.equal(closed, 0);
});

test('a pick that navigates keeps the new view', () => {
  const w = fakeWindow();
  const closeOnBack = backCloser(w);
  const release = closeOnBack(() => {});
  release();
  w.navigate('#/?item=q-1');
  w.tick();
  assert.equal(w.url, '#/?item=q-1');
});

test('two overlays: Back closes the top one, then the other', () => {
  const w = fakeWindow();
  const closeOnBack = backCloser(w);
  const order = [];
  closeOnBack(() => order.push('sheet'));
  closeOnBack(() => order.push('palette'));
  assert.equal(w.depth, 1); // one entry stands for both
  w.history.back();
  assert.deepEqual(order, ['palette']);
  assert.equal(w.depth, 1); // stands again for the sheet
  w.history.back();
  assert.deepEqual(order, ['palette', 'sheet']);
  assert.equal(w.depth, 0);
});

test('one overlay replacing another keeps a single entry', () => {
  const w = fakeWindow();
  const closeOnBack = backCloser(w);
  const first = closeOnBack(() => {});
  first();
  let closed = 0;
  closeOnBack(() => closed++);
  w.tick();
  assert.equal(w.depth, 1);
  w.history.back();
  assert.equal(closed, 1);
  assert.equal(w.depth, 0);
});
