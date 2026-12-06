import test from 'node:test';
import assert from 'node:assert/strict';
import { retrying, transient } from './retry.js';

const fakeClock = () => {
  let t = 0;
  return { now: () => t, wait: async (ms) => void (t += ms) };
};

test('transient: no answer or a proxy error, not a refusal', () => {
  assert.equal(transient(new TypeError('Failed to fetch')), true);
  assert.equal(transient({ status: 502 }), true);
  assert.equal(transient({ status: 409 }), false);
  assert.equal(transient({ status: 413 }), false);
});

test('a send that fails during a restart is sent again until it gets through', async () => {
  const c = fakeClock();
  let calls = 0;
  const got = await retrying(async () => {
    if (++calls < 4) throw Object.assign(new Error('down'), { status: 502 });
    return 'ok';
  }, c.wait, c.now);
  assert.equal(got, 'ok');
  assert.equal(calls, 4);
});

test('a refusal is not retried', async () => {
  const c = fakeClock();
  let calls = 0;
  await assert.rejects(retrying(async () => { calls++; throw Object.assign(new Error('Recording has stopped'), { status: 409 }); }, c.wait, c.now), /stopped/);
  assert.equal(calls, 1);
});

test('it gives up after 30 s of failures', async () => {
  const c = fakeClock();
  await assert.rejects(retrying(async () => { throw new TypeError('Failed to fetch'); }, c.wait, c.now), /fetch/);
  assert.ok(c.now() <= 30000 && c.now() > 25000, `gave up at ${c.now()} ms`);
});
