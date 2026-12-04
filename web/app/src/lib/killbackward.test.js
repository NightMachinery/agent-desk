import { test } from 'node:test';
import assert from 'node:assert/strict';
import { killBackwardStart } from './killbackward.js';

const kill = (s) => s.slice(0, killBackwardStart(s, s.length));

test('M-DEL deletes the blanks, the line break, or the word or punctuation run', () => {
  assert.equal(kill('foo bar   '), 'foo bar');
  assert.equal(kill('foo\n'), 'foo');
  assert.equal(kill('foo.bar'), 'foo.');
  assert.equal(kill('foo..'), 'foo');
  assert.equal(kill('foo bar'), 'foo ');
  assert.equal(kill('héllo wörld'), 'héllo ');
  assert.equal(kill('سلام دنیا'), 'سلام ');
});

test('M-DEL never crosses the start of the line', () => {
  assert.equal(kill('a\nbar'), 'a\n');
  assert.equal(kill('a\n..'), 'a\n');
  assert.equal(killBackwardStart('', 0), 0);
  assert.equal(killBackwardStart('foo bar', 3), 0);
});
