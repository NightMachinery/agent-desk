import { test } from 'node:test';
import assert from 'node:assert/strict';
import { remember, byRecent, load, save, use } from './recent.js';

const memory = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)) };
};

test('remember: the value moves to the front, the list is capped', () => {
  assert.deepEqual(remember([], 'a'), ['a']);
  assert.deepEqual(remember(['a', 'b', 'c'], 'c'), ['c', 'a', 'b']);
  assert.deepEqual(remember(['a', 'b', 'c'], 'd', 3), ['d', 'a', 'b']);
});

test('byRecent: first, then recent ones most recent first, then the rest as given', () => {
  const tree = ['p', 'p/r', 'p/r/a', 'p/r/b', 'q'];
  assert.deepEqual(byRecent(tree, []), tree);
  assert.deepEqual(byRecent(tree, ['p/r/b', 'q']), ['p/r/b', 'q', 'p', 'p/r', 'p/r/a']);
  // Gone from the tree: skipped.
  assert.deepEqual(byRecent(tree, ['gone', 'q']), ['q', 'p', 'p/r', 'p/r/a', 'p/r/b']);
  // first wins, and is not repeated among the recent ones.
  assert.deepEqual(byRecent(tree, ['p/r/b', 'q', 'p/r/a'], ['p/r/a']), ['p/r/a', 'p/r/b', 'q', 'p', 'p/r']);
  assert.deepEqual(byRecent(tree, ['q'], ['', 'gone']), ['q', 'p', 'p/r', 'p/r/a', 'p/r/b']);
});

test('load, save and use: per key, damaged or missing entries start empty', () => {
  const s = memory();
  assert.deepEqual(load('k', s), []);
  use('k', ['a', 'b'], s);
  assert.deepEqual(load('k', s), ['b', 'a']);
  use('k', ['a'], s);
  assert.deepEqual(load('k', s), ['a', 'b']);
  assert.deepEqual(load('other', s), []);
  s.setItem('k', '{not json');
  assert.deepEqual(load('k', s), []);
  s.setItem('k', JSON.stringify(['x', 3, null, 'y']));
  assert.deepEqual(load('k', s), ['x', 'y']);
  save('k', ['z'], undefined); // no storage: nothing happens
  assert.deepEqual(load('k', undefined), []);
});
