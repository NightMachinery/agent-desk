import { test } from 'node:test';
import assert from 'node:assert/strict';
import { hostOrder, accountRows, loginSteps, cellState, aliasProblem, signedIn, pushTargets, pushNote } from './codexaccounts.js';

const acc = (alias, email, more = {}) => ({ alias, email, plan: 'plus', active: false, ...more });
const machines = {
  scion: { codex: { accounts: [acc('a', 'ann@example.invalid'), acc('c', '', { problem: 'not a Codex auth file' })] } },
  mb2: { codex: { accounts: [acc('a', 'ann@example.invalid', { active: true }), acc('b', 'bob@example.invalid')] } },
  old: {}, // a desk that does not report Codex accounts
};

test('this machine first, then the others by name; a desk without accounts is left out', () => {
  assert.deepEqual(hostOrder(machines, 'mb2'), ['mb2', 'scion']);
  assert.deepEqual(hostOrder(machines, 'scion'), ['scion', 'mb2']);
  assert.deepEqual(hostOrder(undefined, 'mb2'), []);
});

test('one row per account, a cell per machine, null where it is not stored', () => {
  const hosts = hostOrder(machines, 'mb2');
  const rows = accountRows(machines, hosts, ['d']);
  assert.deepEqual(rows.map((r) => r.alias), ['a', 'b', 'c', 'd']);
  assert.equal(rows[0].email, 'ann@example.invalid');
  assert.equal(rows[0].cells.mb2.active, true);
  assert.equal(rows[1].cells.scion, null);
  assert.equal(rows[2].email, '', 'an unusable login names no account');
  assert.deepEqual(rows[3].cells, { mb2: null, scion: null });
  assert.equal(rows.some((r) => r.mixed), false);
});

test('two machines holding different accounts under one name are flagged', () => {
  const mixed = { x: { codex: { accounts: [acc('a', 'ann@example.invalid')] } }, y: { codex: { accounts: [acc('a', 'bob@example.invalid')] } } };
  assert.equal(accountRows(mixed, ['x', 'y'])[0].mixed, true);
});

test('sign-ins are grouped by account, with the machines that lack it', () => {
  const hosts = hostOrder(machines, 'mb2');
  const steps = loginSteps(accountRows(machines, hosts, ['d']), hosts);
  assert.deepEqual(steps, [
    { alias: 'b', email: 'bob@example.invalid', hosts: ['scion'] },
    { alias: 'c', email: '', hosts: ['mb2', 'scion'] },
    { alias: 'd', email: '', hosts: ['mb2', 'scion'] },
  ]);
  assert.equal(signedIn(null), false);
  assert.equal(signedIn({ problem: 'x' }), false);
});

test('a cell in words', () => {
  const now = Date.parse('2026-12-12T12:00:00Z');
  const at = (h) => now / 1000 + h * 3600;
  assert.deepEqual(cellState(null), { kind: 'none', text: 'not signed in' });
  assert.equal(cellState(acc('a', 'x', { problem: 'no ChatGPT login in it' })).kind, 'problem');
  assert.deepEqual(cellState(acc('a', 'x', { active: true, quota: { verdict: 'usable' } }), null, now), { kind: 'active', text: 'in use · quota available now' });
  assert.equal(cellState(acc('a', 'x'), null, now).text, 'quota not read yet');
  const out = cellState(acc('a', 'x', { quota: { verdict: 'blocked', available_at: at(2) } }), null, now);
  assert.equal(out.kind, 'out');
  assert.match(out.text, /^quota back in 2h 0m/);
  // An account rotation left because an agent stopped on it, whatever the reading says.
  const spent = cellState(acc('a', 'x', { quota: { verdict: 'usable' } }), { spent: { a: at(0.5) }, why: { a: 'an agent stopped at its usage limit' } }, now);
  assert.equal(spent.kind, 'out');
  assert.match(spent.text, /^ran out; tried again in 30m/);
  const dead = cellState(acc('a', 'x', { active: true }), { spent: { a: at(20) }, why: { a: 'sign in again' } }, now);
  assert.deepEqual(dead, { kind: 'problem', text: 'in use · its login failed: sign in again' });
  // A mark whose time has passed says nothing.
  assert.equal(cellState(acc('a', 'x', { quota: { verdict: 'usable' } }), { spent: { a: at(-1) }, why: { a: 'out of quota' } }, now).kind, 'ready');
});

test('a machine that gets its logins from the hub needs no sign-in', () => {
  const hosts = hostOrder(machines, 'mb2');
  assert.deepEqual(loginSteps(accountRows(machines, hosts), hosts, ['scion']), [{ alias: 'c', email: '', hosts: ['mb2'] }]);
});

test('the machines the hub can keep logins for', () => {
  assert.deepEqual(pushTargets(['mb2', 'scion'], 'mb2', 'off'), { all: ['scion'], on: [] });
  assert.deepEqual(pushTargets(['mb2'], 'mb2', 'scion, box'), { all: ['box', 'scion'], on: ['scion', 'box'] });
  assert.deepEqual(pushTargets(['mb2'], '', 'off'), { all: [], on: [] });
});

test('a login from the hub says until when it is good', () => {
  const now = Date.UTC(2026, 11, 27, 12);
  const cell = acc('a', 'x', { pushed: true, ends: '2027-01-05T12:00:00Z' });
  assert.deepEqual(pushNote('a', cell, { from: 'mb2' }, now), { text: 'login from mb2, good until 5 Jan', bad: '' });
  assert.equal(pushNote('a', cell, { from: 'mb2', problems: { a: 'sign in again' } }, now).bad, 'sign in again');
  assert.equal(pushNote('a', cell, null, now + 20 * 86400e3).bad, 'its login from another machine has ended');
  assert.deepEqual(pushNote('a', acc('a', 'x'), null, now), { text: '', bad: '' });
});

test('a new account name', () => {
  const rows = [{ alias: 'a' }];
  assert.equal(aliasProblem('b', rows), '');
  assert.match(aliasProblem('', rows), /Type a short name/);
  assert.match(aliasProblem('a', rows), /already/);
  for (const bad of ['A', 'a b', '-a', 'a/b', 'x'.repeat(33)]) assert.notEqual(aliasProblem(bad, rows), '', bad);
});

test('an account past its reserve says so, not out of quota', () => {
  const now = Date.UTC(2026, 11, 13, 10, 0);
  const cell = { alias: 'a', quota: { verdict: 'blocked', reserve: '5h at 91%, past the 10% kept', available_at: now / 1000 + 3600 } };
  const s = cellState(cell, null, now);
  assert.equal(s.kind, 'out');
  assert.match(s.text, /^reserve reached; agents back in 1h 0m/);
});
