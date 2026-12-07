import { test } from 'node:test';
import assert from 'node:assert/strict';
import { splitChoices, markersAsText } from './choicemarks.js';

test('splitChoices places each question at its marker', () => {
  const body = 'Intro.\n\nContext for one.\n[[choice 1]]\nContext for two.\n\n  [[Choice 2]]  \nClosing.';
  const { parts, placed } = splitChoices(body, 3);
  assert.deepEqual(parts, [{ text: 'Intro.\n\nContext for one.' }, { q: 0 }, { text: 'Context for two.\n' }, { q: 1 }, { text: 'Closing.' }]);
  assert.deepEqual([...placed], [0, 1]);
});

test('splitChoices leaves fenced, repeated and unknown markers as text', () => {
  const body = '```\n[[choice 1]]\n```\n[[choice 9]]\n[[choice 1]]\n[[choice 1]]\nsee [[choice 2]] inline';
  const { parts, placed } = splitChoices(body, 2);
  assert.deepEqual(parts, [{ text: '```\n[[choice 1]]\n```\n[[choice 9]]' }, { q: 0 }, { text: '[[choice 1]]\nsee [[choice 2]] inline' }]);
  assert.deepEqual([...placed], [0]);
});

test('splitChoices without markers is the body', () => {
  assert.deepEqual(splitChoices('Just text.', 2), { parts: [{ text: 'Just text.' }], placed: new Set() });
  assert.deepEqual(splitChoices('', 2).parts, []);
});

test('markersAsText names the question', () => {
  const qs = [{ text: 'Which split?' }];
  assert.equal(markersAsText('Why.\n[[choice 1]]\nMore.', qs), 'Why.\n\n→ **Question 1:** Which split?\n\nMore.');
  assert.equal(markersAsText('No markers.', qs), 'No markers.');
});
