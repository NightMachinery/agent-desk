import test from 'node:test';
import assert from 'node:assert/strict';
import { agentLabel, findMention, insertion, nodesShown, pickAgents, projectShown } from './mention.js';

const atEnd = (text) => findMention(text, text.length);

test('@@ opens the list and takes the words behind it, up to the caret', () => {
  assert.deepEqual(atEnd('@@'), { start: 0, end: 2, query: '' });
  assert.deepEqual(atEnd('ask @@kettle copp'), { start: 4, end: 17, query: 'kettle copp' });
  assert.deepEqual(atEnd('first\n(@@ket'), { start: 7, end: 12, query: 'ket' });
  assert.deepEqual(findMention('ask @@ket please', 9), { start: 4, end: 9, query: 'ket' });
  assert.equal(findMention('ask @@ket', 5), null);
  assert.equal(findMention('@@ket\n', 0), null);
});

test('other text is left alone', () => {
  for (const t of ['', '@', '@file', 'me@@host', '@@@', '@@ -1,3 +1,4', '@@x\ny', '+@@x']) assert.equal(atEnd(t), null, t);
});

test('the id goes in with a space, unless one or punctuation follows', () => {
  const insert = (text, caret) => {
    const m = findMention(text, caret);
    const id = insertion(text, m, '1234-abcd');
    return [text.slice(0, m.start) + id + text.slice(m.end), m.start + id.length];
  };
  assert.deepEqual(insert('ask @@ket', 9), ['ask 1234-abcd ', 14]);
  assert.deepEqual(insert('ask @@ketplease', 9), ['ask 1234-abcd please', 14]);
  assert.deepEqual(insert('ask @@ket please', 9), ['ask 1234-abcd please', 13]);
  assert.deepEqual(insert('ask @@ket, please', 9), ['ask 1234-abcd, please', 13]);
});

const at = '2026-03-04T10:00:00Z';
const agents = [
  { id: 'me', title: 'Current work', at, folder: 'code/kettle' },
  { id: 'b', title: 'Fix the kettle', at, workspace: 'Garden', project: 'betterborg', nodes: ['p/new/coord', 'p/old/coord'] },
  { id: 'c', title: 'Kettle', at, provider: 'codex', model: 'gpt', host: 'scion' },
];
const ids = (query, current) => pickAgents(agents, query, current).map((a) => a.id);

test('the order given stays, but the agent written to is not first', () => {
  assert.deepEqual(ids('', (a) => a.id === 'me'), ['b', 'me', 'c']);
  assert.deepEqual(ids(''), ['me', 'b', 'c']);
  assert.deepEqual(pickAgents([agents[0]], '', () => true).map((a) => a.id), ['me']);
});

test('words match names in any order, then the project and folder', () => {
  assert.deepEqual(ids('kettle fix'), ['b']);
  assert.deepEqual(ids('garden'), ['b']);
  assert.deepEqual(ids('old/coord'), ['b']);
  assert.deepEqual(ids('scion gpt'), ['c']);
  assert.deepEqual(ids('borg'), ['b']);
  assert.deepEqual(ids('kettle'), ['b', 'c', 'me'], 'by folder last');
  assert.deepEqual(ids('nothing'), []);
  assert.deepEqual(ids('ftk'), ['b'], 'initials');
});

test('what a row shows', () => {
  assert.equal(agentLabel({ id: 'x', at, nodes: ['p/a'] }), 'p/a');
  assert.deepEqual(nodesShown({ id: 'x', at, nodes: ['p/a', 'p/b'] }, ''), ['p/b']);
  assert.deepEqual(nodesShown(agents[1], 'old'), ['p/old/coord', 'p/new/coord']);
  assert.equal(projectShown(agents[1]), 'betterborg');
  assert.equal(projectShown(agents[0]), 'kettle');
  assert.equal(projectShown({ id: 'x', at, title: 'Fix betterborg', project: 'betterborg' }), '');
});
