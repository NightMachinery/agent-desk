import test from 'node:test';
import assert from 'node:assert/strict';
import { branch, clockText, families, lacking, localInput, spanText, subsAtFirst, tickedAtFirst, untilOf, untilText, whenText } from './pausetree.js';

const now = new Date(2027, 0, 1, 12, 0).getTime();
const seat = (...names) => ({ windows: names.map((window) => ({ window, used: 10, resets_at: (now + 864e5) / 1000 })) });
const tree = [
  { paseo: 'a', depth: 0, state: 'running', seat: seat('5h', 'weekly') },
  { paseo: 'b', depth: 1, state: 'running', seat: seat('5h') },
  { paseo: 'c', depth: 2, state: 'quota' },
  { paseo: 'd', depth: 1, state: 'idle' },
  { paseo: 'e', depth: 1, state: 'paused' },
];

test('a pause says what ends it', () => {
  const mon = new Date(2027, 0, 4, 14, 0);
  assert.equal(untilText({ window: 'weekly', resets_at: mon.toISOString() }, now), `until its weekly reset, ${clockText(mon.getTime(), now)}`);
  assert.equal(untilText({ window: '5h' }, now), 'until its 5-hour reset');
  assert.equal(untilText({ at: mon.toISOString() }, now), `until ${clockText(mon.getTime(), now)}`);
  assert.match(untilText({ clear: true }, now), /reserve/);
  assert.equal(untilText(null), '');
  assert.equal(whenText(now + 3600e3, now), `${clockText(now + 3600e3, now)} (in 1h 0m)`);
  assert.equal(whenText(0, now), '');
  assert.equal(spanText(-1), '');
  assert.equal(spanText(3 * 864e5 + 2 * 3600e3), '3d 2h');
});

test('the dialog ticks the agent and its subagents with work in hand', () => {
  assert.deepEqual(subsAtFirst(tree), ['b', 'c']);
  assert.equal(tickedAtFirst(tree, { ...tree[0], state: 'idle' }), true, 'the one it is for, whatever its state');
  const changing = [{ ...tree[0], state: 'paused' }, ...tree.slice(1)];
  assert.deepEqual(subsAtFirst(changing), ['b', 'c', 'e'], 'changing a pause changes its subagents’ too');
  assert.deepEqual(branch(tree, 'a'), ['b', 'c', 'd', 'e']);
  assert.deepEqual(branch(tree, 'b'), ['c']);
  assert.deepEqual(branch(tree, 'e'), []);
  assert.deepEqual(branch(tree, 'zz'), []);
});

test('an account without the window needs a time', () => {
  const picked = new Set(['a', 'b', 'c']);
  assert.deepEqual(lacking(tree, picked, 'weekly').map((c) => c.paseo), ['b'], 'an unread account may have it');
  assert.deepEqual(lacking(tree, picked, '5h'), []);
});

test('the fields make one end', () => {
  assert.deepEqual(untilOf({ kind: 'weekly' }, now), { until: { window: 'weekly' } });
  assert.deepEqual(untilOf({ kind: 'hours', hours: 2 }, now), { until: { at: new Date(now + 7200e3).toISOString() } });
  assert.ok(untilOf({ kind: 'hours', hours: 0 }, now).why);
  assert.ok(untilOf({ kind: 'hours', hours: null }, now).why);
  assert.ok(untilOf({ kind: 'at', at: '' }, now).why);
  assert.match(untilOf({ kind: 'at', at: localInput(now - 3600e3) }, now).why ?? '', /passed/);
  assert.deepEqual(untilOf({ kind: 'at', at: localInput(now + 3600e3) }, now), { until: { at: new Date(now + 3600e3).toISOString() } });
});

test('paused agents list under the paused parent', () => {
  const p = (paseo, parent) => ({ paseo, ...(parent && { parent: { paseo: parent } }) });
  const got = families([p('a'), p('b', 'a'), p('c', 'b'), p('x', 'gone')]);
  assert.deepEqual(got.map((f) => [f.top.paseo, f.subs.map((s) => `${s.depth}${s.paseo}`)]), [['a', ['1b', '2c']], ['x', []]]);
});
