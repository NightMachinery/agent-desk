import { test } from 'node:test';
import assert from 'node:assert/strict';
import { loginState, programState, refusals, share, usedText } from './gate.js';

const now = 1_800_000_000_000;
const doc = (over = {}) => ({
  host: 'vps', here: true, paused: false, programs: [{ name: 'bot', accounts: [] }],
  gate: { problems: {}, state: { accounts: [], programs: [] } }, ...over,
});

test('an account says whether it is at the gate, and what is wrong', () => {
  assert.equal(loginState(doc(), 'a', now).text, 'sent within a minute');
  assert.equal(loginState(doc({ host: '' }), 'a', now).text, 'no gate is set');
  assert.equal(loginState(doc({ here: false, hub: 'host-a' }), 'a', now).text, 'host-a sends it');
  const at = (a) => doc({ gate: { state: { accounts: [{ name: 'a', expires: now / 1000 + 9000, ...a }] } } });
  assert.match(loginState(at({}), 'a', now).text, /^at the gate until /);
  assert.deepEqual([loginState(at({ trouble: 'rejected' }), 'a', now).bad, loginState(at({ spent: now / 1000 + 60 }), 'a', now).bad], [true, true]);
  assert.equal(loginState(at({ spent: now / 1000 - 60 }), 'a', now).bad, false);
  assert.deepEqual(loginState(doc({ gate: { problems: { a: 'kept off the gate: a login there could open Gmail' } } }), 'a', now), {
    text: 'kept off the gate: a login there could open Gmail', bad: true,
  });
});

test('a program says why it gets nothing', () => {
  const at = (p) => doc({ gate: { state: { programs: [{ name: 'bot', blocked: '', key_made: 1, key_used: 0, until: 0, ...p }] } } });
  assert.equal(programState(doc({ paused: true }), 'bot', now).text, 'stopped with every program');
  assert.equal(programState(doc(), 'bot', now).text, 'not at the gate yet');
  assert.match(programState(at({ blocked: 'limit', until: now / 1000 + 60 }), 'bot', now).text, /^its limit is reached until /);
  assert.equal(programState(at({ blocked: 'something new' }), 'bot', now).text, 'something new');
  assert.equal(programState(at({ key_made: 0 }), 'bot', now).text, 'ready; it has no key yet');
  assert.equal(programState(at({}), 'bot', now).text, 'ready, not used yet');
});

test('shares and usage', () => {
  assert.deepEqual(['15', ' 15% ', '0', '', 'x', '51', '-1'].map((t) => share(t, 50)), [15, 15, 0, null, null, null, null]);
  const d = doc({ gate: { state: { accounts: [{ name: 'a', windows: [{ minutes: 300, used: 2.4 }, { minutes: 10080, used: 13 }] }] } } });
  assert.equal(usedText(d, 'a'), '2% of 5 hours, 13% of the week');
  assert.equal(usedText(d, 'b'), '');
});

test('what was turned down shows for its program, a week long', () => {
  const s = now / 1000;
  const d = doc({ gate: { state: { refused: [
    { program: 'bot', what: 'strict: unknown tool "x"', times: 2, last: s - 60 },
    { program: 'mac', what: 'a remote tool', times: 1, last: s - 60 },
    { program: 'bot', what: 'old', times: 1, last: s - 8 * 86400 },
  ] } } });
  const got = refusals(d, 'bot', now);
  assert.equal(got.length, 1);
  assert.match(got[0], /^strict: unknown tool "x", 2 times, last /);
  assert.deepEqual(refusals(doc(), 'bot', now), []);
});
