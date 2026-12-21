import { test } from 'node:test';
import assert from 'node:assert/strict';
import { answerLine, answered } from './answerlines.js';

const q = { options: [{ key: 'A', label: 'Reuse' }, { key: 'B', label: 'Regenerate' }] };

test('answer lines: pick, pick with note, own text, none', () => {
  assert.equal(answerLine(q, { picked: ['B'], text: '' }, 0), '1. B: Regenerate');
  assert.equal(answerLine(q, { picked: ['A', 'B'], text: ' keep it ' }, 1), '2. A, B: Reuse; Regenerate. Note: keep it');
  assert.equal(answerLine(q, { picked: [], text: 'only seed 7' }, 2), '3. Other: only seed 7');
  assert.equal(answerLine(q, { picked: [], text: ' ' }, 3), '4. (no answer)');
  assert.equal(answered({ picked: [], text: ' ' }), false);
  assert.equal(answered({ picked: ['A'], text: '' }), true);
});

test('a Markdown label is quoted by its plain form', () => {
  const md = { markdown: true, options: [{ key: 'A', label: 'Say ~~five~~ **six**', plain: 'Say six' }, { key: 'B', label: 'Keep' }] };
  assert.equal(answerLine(md, { picked: ['A'], text: 'yes' }, 0), '1. A: Say six. Note: yes');
  assert.equal(answerLine(md, { picked: ['B'], text: '' }, 1), '2. B: Keep');
});
