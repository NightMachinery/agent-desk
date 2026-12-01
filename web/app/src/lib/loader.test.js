import test from 'node:test';
import assert from 'node:assert/strict';
import { loader } from './loader.js';

// A fetch whose answers the test hands out by hand.
function manual() {
  const calls = [];
  const fetch = (args, signal) =>
    new Promise((resolve, reject) => {
      const c = { args, signal, resolve, reject };
      signal.addEventListener('abort', () => reject(Object.assign(new Error('aborted'), { name: 'AbortError' })));
      calls.push(c);
    });
  return { calls, fetch };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

test('asks for the same key while loading fold into one follow-up, and every answer is shown', async () => {
  const m = manual();
  const shown = [];
  const l = loader({ fetch: m.fetch, done: (key, res) => void shown.push([key, res]) });
  l.ask('a', 1);
  l.ask('a', 2);
  l.ask('a', 3);
  assert.equal(m.calls.length, 1);
  m.calls[0].resolve('r1');
  await tick();
  assert.deepEqual(shown, [['a', 'r1']]);
  assert.equal(m.calls.length, 2);
  assert.equal(m.calls[1].args, 3, 'the follow-up uses the latest arguments');
  m.calls[1].resolve('r3');
  await tick();
  assert.deepEqual(shown, [['a', 'r1'], ['a', 'r3']]);
  assert.equal(l.busy, null);
});

test('another key aborts the old request, whose answer is never shown', async () => {
  const m = manual();
  const shown = [];
  const failed = [];
  const l = loader({ fetch: m.fetch, done: (key, res) => void shown.push([key, res]), fail: (key) => failed.push(key) });
  l.ask('a', 1);
  l.ask('b', 2);
  assert.equal(m.calls[0].signal.aborted, true);
  m.calls[1].resolve('rb');
  await tick();
  assert.deepEqual(shown, [['b', 'rb']]);
  assert.deepEqual(failed, [], 'an aborted load is not a failure');
});

test('done returning false asks again', async () => {
  const m = manual();
  let n = 0;
  const l = loader({ fetch: m.fetch, done: () => ++n > 1 });
  l.ask('a', 1);
  m.calls[0].resolve('x');
  await tick();
  assert.equal(m.calls.length, 2);
  m.calls[1].resolve('y');
  await tick();
  assert.equal(m.calls.length, 2);
});

test('a failure is reported, and a pending follow-up still runs', async () => {
  const m = manual();
  const failed = [];
  const l = loader({ fetch: m.fetch, done: () => {}, fail: (key, err) => failed.push(err.message) });
  l.ask('a', 1);
  l.ask('a', 2);
  m.calls[0].reject(new Error('down'));
  await tick();
  assert.deepEqual(failed, ['down']);
  assert.equal(m.calls.length, 2);
});

test('cancel drops the load on its way', async () => {
  const m = manual();
  const shown = [];
  const l = loader({ fetch: m.fetch, done: (k, r) => void shown.push(r) });
  l.ask('a', 1);
  l.cancel();
  assert.equal(m.calls[0].signal.aborted, true);
  await tick();
  assert.deepEqual(shown, []);
  assert.equal(l.busy, null);
});
