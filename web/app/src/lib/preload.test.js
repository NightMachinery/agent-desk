import { test } from 'node:test';
import assert from 'node:assert/strict';
import { preloader } from './preload.js';

/** A fetch whose answers the test hands out. */
function fakeFetch() {
  const calls = [];
  const fetch = (id, signal) =>
    new Promise((resolve, reject) => {
      calls.push({ id, signal, resolve: () => resolve({ id, n: calls.length }) });
      signal.addEventListener('abort', () => reject(new Error('aborted')));
    });
  return { fetch, calls };
}
const settle = () => new Promise((r) => setTimeout(r, 0));

test('preloads what is wanted, once, and hands it over', async () => {
  const f = fakeFetch();
  const p = preloader(f.fetch);
  p.want(['t-2', 't-0']);
  p.want(['t-2', 't-0']); // asked again while on its way: no second fetch
  assert.deepEqual(f.calls.map((c) => c.id), ['t-2', 't-0']);
  f.calls.forEach((c) => c.resolve());
  await settle();
  assert.equal(p.take('t-2').id, 't-2');
  p.want(['t-2', 't-0']); // kept: nothing fetched again
  assert.equal(f.calls.length, 2);
});

test('an item no longer wanted is aborted or dropped', async () => {
  const f = fakeFetch();
  const p = preloader(f.fetch);
  p.want(['t-2']);
  p.want(['t-3']); // the target moved on (t-2 was read)
  assert.ok(f.calls[0].signal.aborted);
  f.calls[1].resolve();
  await settle();
  assert.equal(p.take('t-2'), undefined);
  assert.deepEqual(p.state, { cached: ['t-3'], flying: [] });
  p.want([]);
  assert.deepEqual(p.state, { cached: [], flying: [] });
});

test('a change on the desk fetches the wanted items again', async () => {
  const f = fakeFetch();
  const p = preloader(f.fetch);
  p.want(['t-2']);
  f.calls[0].resolve();
  await settle();
  p.want(['t-2'], true);
  assert.equal(f.calls.length, 2);
  assert.equal(p.take('t-2').n, 1, 'the old copy serves until the new one lands');
  f.calls[1].resolve();
  await settle();
  assert.equal(p.take('t-2').n, 2);
});

test('a late answer for an aborted fetch is not kept', async () => {
  const f = fakeFetch();
  const p = preloader(f.fetch);
  p.want(['t-2']);
  const first = f.calls[0];
  p.want(['t-2'], true); // refetch: the first is aborted
  first.resolve();
  await settle();
  assert.equal(p.take('t-2'), undefined);
});

test('fetched again, an unchanged item keeps the copy it has', async () => {
  const answers = [{ id: 't-2', hash: 'h1' }, { same: true, hash: 'h1' }];
  const seen = [];
  const p = preloader((id, signal, had) => {
    seen.push(had?.hash ?? '');
    return Promise.resolve(answers.shift());
  });
  p.want(['t-2']);
  await settle();
  p.want(['t-2'], true); // the desk changed
  await settle();
  assert.deepEqual(seen, ['', 'h1']);
  assert.deepEqual(p.take('t-2'), { id: 't-2', hash: 'h1' });
});
