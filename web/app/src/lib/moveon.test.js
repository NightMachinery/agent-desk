// npm test (node --test)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ALL_CLEAR, clearText, navTarget, normNav, isDefaultNav, defaultNav, openQuestions } from './moveon.js';

const none = new Set();
const all = (order) => new Set(order);
/** info from { id: [kind, ts, views] } */
const infoOf = (m) => (id) => (m[id] ? { kind: m[id][0], ts: m[id][1], views: m[id][2] } : undefined);

test('fewer views first: a question already opened goes after everything unseen', () => {
  const order = ['q-a', 'q-b', 'b-c', 't-d'];
  const views = { 'q-a': 1, 'q-b': 0, 'b-c': 0, 't-d': 0 };
  const kinds = { 'q-a': 'blocked', 'q-b': 'blocked', 'b-c': 'deliverable', 't-d': 'notice' };
  const info = (id) => ({ kind: kinds[id], ts: order.indexOf(id), views: views[id] });
  const open = all(order);
  const walk = [];
  let here = '';
  for (let i = 0; i < 5; i++) {
    here = navTarget(order, here, none, open, info);
    walk.push(here);
    views[here]++;
    if (!here.startsWith('q')) open.delete(here); // read on opening; a question stays open
  }
  assert.deepEqual(walk, ['q-b', 'b-c', 't-d', 'q-b', 'q-a']); // the two questions tie on views: the newer first
});

test('two open questions do not trap it once each has a view', () => {
  const order = ['q-a', 'q-b', 'b-c'];
  const views = { 'q-a': 0, 'q-b': 0, 'b-c': 0 };
  const info = (id) => ({ kind: id.startsWith('q') ? 'blocked' : 'deliverable', ts: 1, views: views[id] });
  const seen = [];
  let here = '';
  for (let i = 0; i < 3; i++) {
    here = navTarget(order, here, none, all(order), info);
    views[here]++; // opening counts a view
    seen.push(here);
  }
  assert.deepEqual(seen, ['q-a', 'q-b', 'b-c']);
});

test('kinds: blocked, default, deliverable, response, notice; then newest first', () => {
  const order = ['t-n', 't-r', 'b-d', 'q-d', 'q-b2', 'q-b1'];
  const info = infoOf({ 't-n': ['notice', 1], 't-r': ['response', 1], 'b-d': ['deliverable', 1], 'q-d': ['default', 1], 'q-b2': ['blocked', 9], 'q-b1': ['blocked', 5] });
  const walk = [];
  const open = all(order);
  let here = '';
  while ((here = navTarget(order, here, none, open, info))) {
    walk.push(here);
    open.delete(here); // read on opening
  }
  assert.deepEqual(walk, ['q-b2', 'q-b1', 'q-d', 'b-d', 't-r', 't-n']);
});

test('the settings: views off, kinds reordered, oldest first', () => {
  const order = ['q-a', 'b-old', 'b-new'];
  const info = infoOf({ 'q-a': ['blocked', 1, 3], 'b-old': ['deliverable', 1, 0], 'b-new': ['deliverable', 2, 0] });
  const open = all(order);
  assert.equal(navTarget(order, '', none, open, info, { ...defaultNav, views: false }), 'q-a');
  assert.equal(navTarget(order, '', none, open, info, { ...defaultNav, views: false, kinds: ['deliverable', 'blocked', 'default', 'response', 'notice'] }), 'b-new');
  assert.equal(navTarget(order, '', none, open, info, { ...defaultNav, age: 'old' }), 'b-old');
});

test('skips here, pinned and read items; nothing else open gives ""', () => {
  const info = infoOf({ 'q-a': ['blocked', 1], 'q-p': ['blocked', 0], 'b-read': ['deliverable', 0] });
  assert.equal(navTarget(['q-p', 'b-read', 'q-a'], '', new Set(['q-p']), new Set(['q-p', 'q-a']), info), 'q-a');
  assert.equal(navTarget(['q-a', 'b-read'], 'q-a', none, new Set(['q-a']), info), '');
});

test('an item with no kind or time ranks after those with them, then by list order', () => {
  const order = ['x-1', 'x-2', 'b-c'];
  const info = infoOf({ 'b-c': ['deliverable', 5] });
  assert.equal(navTarget(order, '', none, all(order), info), 'b-c');
  assert.equal(navTarget(order, 'b-c', none, all(order), info), 'x-1');
});

test('normNav fills in and orders what is saved', () => {
  assert.deepEqual(normNav(null), defaultNav);
  assert.deepEqual(normNav({ views: false, kinds: ['notice', 'bogus', 'notice'], age: 'new' }), {
    order: ['views', 'kind', 'near', 'age'],
    views: false,
    kind: true,
    near: true,
    kinds: ['notice', 'blocked', 'default', 'deliverable', 'response'],
    age: 'new',
  });
  assert.ok(isDefaultNav({}));
  assert.ok(!isDefaultNav({ age: 'old' }));
});

// Nearness (w-0e834): the item nearest the one just left, by node path.
/** info from { id: [kind, ts, path] }, no views */
const at = (m) => (id) => (m[id] ? { kind: m[id][0], ts: m[id][1], path: m[id][2], views: 0 } : undefined);

test('by default kind beats nearness: a blocked question elsewhere first', () => {
  const info = at({ here: ['notice', 1, 'p1/r1/a'], 't-same': ['notice', 1, 'p1/r1/a'], 'q-far': ['blocked', 1, 'p2/r9/z'] });
  const order = ['here', 't-same', 'q-far'];
  assert.equal(navTarget(order, 'here', none, all(order), info), 'q-far');
});

test('with nearness first, a notice on the same node beats a blocked question in another project', () => {
  const info = at({ here: ['notice', 1, 'p1/r1/a'], 't-same': ['notice', 1, 'p1/r1/a'], 'q-far': ['blocked', 1, 'p2/r9/z'] });
  const order = ['here', 'q-far', 't-same'];
  assert.equal(navTarget(order, 'here', none, all(order), info, { ...defaultNav, order: ['near', 'views', 'kind', 'age'] }), 't-same');
});

test('within a kind the nearest: same node, then run, then project, then the rest', () => {
  const info = at({
    here: ['notice', 0, 'p1/r1/a'],
    't-node': ['notice', 1, 'p1/r1/a'],
    't-run': ['notice', 2, 'p1/r1/b'],
    't-proj': ['notice', 3, 'p1/r2/c'],
    't-far': ['notice', 9, 'p2/r1/a'],
  });
  const order = ['t-far', 't-proj', 't-run', 't-node'];
  const open = all(order);
  const walk = [];
  let here = 'here';
  while ((here = navTarget(order, here, none, open, info, defaultNav, here === 'here' ? 'p1/r1/a' : undefined))) {
    walk.push(here);
    open.delete(here);
  }
  assert.deepEqual(walk, ['t-node', 't-run', 't-proj', 't-far']);
});

test('the walk stays in the project it moved to', () => {
  // p1 is done; p2's newest is the newest left, so the walk moves there and
  // finishes p2 before p3, though p3 has the newer of the rest.
  const info = at({ here: ['notice', 0, 'p1/r/a'], 'a-new': ['notice', 9, 'p2/r/a'], 'a-old': ['notice', 1, 'p2/r/b'], 'b-mid': ['notice', 5, 'p3/r/a'] });
  const order = ['a-new', 'b-mid', 'a-old'];
  const open = all(order);
  const walk = [];
  let here = 'here';
  while ((here = navTarget(order, here, none, open, info))) {
    walk.push(here);
    open.delete(here);
  }
  assert.deepEqual(walk, ['a-new', 'a-old', 'b-mid']);
});

test('from the list (no item left) nearness has no effect; turned off, neither', () => {
  const info = at({ 't-old': ['notice', 1, 'p1/r/a'], 't-new': ['notice', 2, 'p2/r/a'] });
  const order = ['t-old', 't-new'];
  assert.equal(navTarget(order, '', none, all(order), info, defaultNav, 'p1/r/a'), 't-new');
  assert.equal(navTarget(order, 'x', none, all(order), info, { ...defaultNav, near: false }, 'p1/r/a'), 't-new');
  assert.equal(navTarget(order, 'x', none, all(order), info, defaultNav, 'p1/r/a'), 't-old');
});

test('kind turned off: nearness decides between kinds', () => {
  const info = at({ 't-same': ['notice', 1, 'p1/r1/a'], 'q-far': ['blocked', 1, 'p2/r9/z'] });
  const order = ['q-far', 't-same'];
  assert.equal(navTarget(order, 'x', none, all(order), info, { ...defaultNav, kind: false }, 'p1/r1/a'), 't-same');
});

test('a setting saved before nearness gets the default criteria', () => {
  const old = { views: false, kinds: ['deliverable', 'blocked', 'default', 'response', 'notice'], age: 'old' };
  const p = normNav(old);
  assert.deepEqual(p.order, ['views', 'kind', 'near', 'age']);
  assert.equal(p.near, true);
  assert.equal(p.kind, true);
  assert.equal(p.views, false);
  assert.ok(isDefaultNav({ views: true, kinds: ['blocked', 'default', 'deliverable', 'response', 'notice'], age: 'new' }));
  assert.deepEqual(normNav({ order: ['near', 'bogus', 'near'] }).order, ['near', 'views', 'kind', 'age']);
});

test('openQuestions leaves out answered and dismissed questions still listed', () => {
  const groups = [
    { items: [{ display_id: 'q-open' }, { display_id: 'q-ans', answered: true }] },
    { items: [{ display_id: 'q-ans2', question: { answer_id: 'a-1' } }, { display_id: 'q-dis', dismissed: true }, { display_id: 'q-two' }] },
  ];
  assert.deepEqual(openQuestions(groups), ['q-open', 'q-two']);
});

test('a clear role says what is open elsewhere, and only a clear desk is all caught up', () => {
  assert.equal(clearText('p/r/coord', 5), 'Caught up in coord, 5 open elsewhere');
  assert.equal(clearText('', 2), 'Caught up in this session, 2 open elsewhere');
  assert.equal(clearText('p/r/coord', 0), ALL_CLEAR);
});
