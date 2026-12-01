import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parse, matcher, exact } from './exact.js';

const paths = ['skills/agent-desk', 'skills/agent-desk/build/coordinator', 'skills/agent-desk/build/Reviewer', 'paper/draft/writer', 'paper/draft/coordinator', 'Desk'];
const items = paths.map((label) => ({ label, detail: 'running' }));
const find = (q) => exact(items, q).map((it) => it.label);

test('every term matches as a substring, in any order; matches keep the given order', () => {
  assert.deepEqual(find('coord'), ['skills/agent-desk/build/coordinator', 'paper/draft/coordinator']);
  assert.deepEqual(find('coord paper'), ['paper/draft/coordinator']);
  assert.deepEqual(find('paper coord'), ['paper/draft/coordinator']);
  // Exact, not fuzzy: the letters must be adjacent.
  assert.deepEqual(find('cdr'), []);
  // Only the label is matched, not the detail.
  assert.deepEqual(find('running'), []);
  // Nothing typed (or only spaces): every item, in order.
  assert.deepEqual(exact(items, ''), items);
  assert.deepEqual(exact(items, '   '), items);
});

test('smart case: case-insensitive unless the term has an upper-case letter, per term', () => {
  assert.deepEqual(find('reviewer'), ['skills/agent-desk/build/Reviewer']);
  assert.deepEqual(find('Reviewer'), ['skills/agent-desk/build/Reviewer']);
  assert.deepEqual(find('REVIEWER'), []);
  assert.deepEqual(find('desk'), ['skills/agent-desk', 'skills/agent-desk/build/coordinator', 'skills/agent-desk/build/Reviewer', 'Desk']);
  assert.deepEqual(find('Desk'), ['Desk']);
  // Each term decides for itself: "Desk" is case-sensitive, "skills" is not.
  assert.deepEqual(find('Desk skills'), []);
  assert.deepEqual(find('SKILLS'), []);
});

test('^prefix, suffix$, ^equal$', () => {
  assert.deepEqual(find('^paper'), ['paper/draft/writer', 'paper/draft/coordinator']);
  assert.deepEqual(find('^draft'), []);
  assert.deepEqual(find('coordinator$'), ['skills/agent-desk/build/coordinator', 'paper/draft/coordinator']);
  assert.deepEqual(find('desk$'), ['skills/agent-desk', 'Desk']);
  assert.deepEqual(find('^skills/agent-desk$'), ['skills/agent-desk']);
  assert.deepEqual(find('^paper coordinator$'), ['paper/draft/coordinator']);
  // A lone $ is literal text, a lone ^ is nothing.
  assert.deepEqual(exact([{ label: 'cost $5' }, { label: 'free' }], '$').map((x) => x.label), ['cost $5']);
  assert.deepEqual(find('^'), paths);
});

test('!term negates, also with ^ and $', () => {
  assert.deepEqual(find('coordinator !paper'), ['skills/agent-desk/build/coordinator']);
  assert.deepEqual(find('!skills'), ['paper/draft/writer', 'paper/draft/coordinator', 'Desk']);
  assert.deepEqual(find('!^skills !^paper'), ['Desk']);
  assert.deepEqual(find('draft !coordinator$'), ['paper/draft/writer']);
  // Smart case holds under !: "!Desk" drops only the capitalised one.
  assert.deepEqual(find('desk !Desk'), ['skills/agent-desk', 'skills/agent-desk/build/coordinator', 'skills/agent-desk/build/Reviewer']);
  // A bare ! is nothing.
  assert.deepEqual(find('!'), paths);
});

test("'term matches fuzzily, | joins alternatives, \\ is a literal space", () => {
  assert.deepEqual(find("'pdw"), ['paper/draft/writer']);
  assert.deepEqual(find('writer | reviewer'), ['skills/agent-desk/build/Reviewer', 'paper/draft/writer']);
  assert.deepEqual(find('writer | reviewer ^skills'), ['skills/agent-desk/build/Reviewer']);
  // A leading | is a term like any other.
  assert.deepEqual(find('|'), []);
  const spaced = [{ label: 'a b' }, { label: 'ab' }, { label: 'b a' }];
  assert.deepEqual(exact(spaced, 'a\\ b').map((x) => x.label), ['a b']);
  assert.deepEqual(exact(spaced, 'a b').map((x) => x.label), ['a b', 'ab', 'b a']);
});

test('parse and matcher', () => {
  assert.deepEqual(parse('Foo !^bar baz$ | ^q$'), [
    [{ type: 'exact', inverse: false, text: 'Foo', caseSensitive: true }],
    [{ type: 'prefix', inverse: true, text: 'bar', caseSensitive: false }],
    [
      { type: 'suffix', inverse: false, text: 'baz', caseSensitive: false },
      { type: 'equal', inverse: false, text: 'q', caseSensitive: false },
    ],
  ]);
  const m = matcher('^a !c');
  assert.equal(m('ab'), true);
  assert.equal(m('abc'), false);
  assert.equal(m('  ab'), true, 'an anchor ignores the whitespace at its end');
  // A custom text: what the picker matches on.
  assert.deepEqual(exact(items, 'running', (it) => `${it.label} ${it.detail}`).length, items.length);
});
