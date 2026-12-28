import { test } from 'node:test';
import assert from 'node:assert/strict';
import { inRole, roleBase, roleOf, stepURL } from './role.js';

test('a hash names its role; an item link names none', () => {
  assert.equal(roleOf('#/p/a/r%201/coord?item=q-1'), 'a/r 1/coord');
  assert.equal(roleOf('#/?item=q-1'), '');
  assert.equal(roleOf('#/i/q-1'), null);
  assert.equal(roleBase('a/r 1'), '#/p/a/r%201');
  assert.equal(inRole('#/p/a?item=q-1', ''), '#/?item=q-1');
  assert.equal(inRole('#/', 'a/b'), '#/p/a/b');
});

test('n and N along an item link keep the role shown now', () => {
  const place = { id: 't-1', url: '#/p/x?item=t-1', href: '#/i/q-9' };
  assert.equal(stepURL(place, ''), '#/?item=t-1'); // Everything chosen meanwhile
  assert.equal(stepURL({ id: 'q-9', url: '#/p/x?item=q-9', from: place }, 'y'), '#/p/y?item=q-9');
  assert.equal(stepURL({ id: 't-1', url: '#/p/x?item=t-1', href: '#/p/x?item=t-2' }, ''), '#/?item=t-1');
});

test('N undoes a link that entered a role, and n enters it again', () => {
  const place = { id: 't-1', url: '#/?item=t-1', href: '#/p/x/y' };
  assert.equal(stepURL(place, 'x/y'), '#/?item=t-1');
  assert.equal(stepURL({ id: '', url: '#/p/x/y', from: place }, ''), '#/p/x/y');
});
