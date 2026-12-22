import { test } from 'node:test';
import assert from 'node:assert/strict';
import { arrival, arrivalHooks, arrivedAuto, cancelArrival, isAutoArrival, opened, pageHas, readsOnOpen, routeMoved, settleArrival, stepArrival } from './arrival.js';

const sent = [];
arrivalHooks({ poster: async (id) => sent.push(id) });
const reset = () => { sent.length = 0; arrivedAuto(''); opened('', ''); };

test('an auto arrival stays unread until the user leaves it', async () => {
  reset();
  arrivedAuto('t-1');
  arrival.pending = true; // Detail: opening would have read it
  assert.ok(isAutoArrival('t-1'));
  routeMoved('t-0', 't-1'); // the move-on itself
  assert.deepEqual(sent, []);
  routeMoved('t-1', 't-2'); // the user goes on
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1']);
  assert.ok(!isAutoArrival('t-1'));
});

test('leaving for the list reads it too', async () => {
  reset();
  arrivedAuto('t-1');
  arrival.pending = true;
  routeMoved('t-1', '');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1']);
});

test('acting on it (answer, message) reads it', async () => {
  reset();
  arrivedAuto('t-1');
  arrival.pending = true;
  settleArrival('t-1');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1']);
});

test('a question, or an item already read, is never marked read', async () => {
  reset();
  arrivedAuto('q-1'); // pending stays false
  routeMoved('q-1', 't-2');
  await Promise.resolve();
  assert.deepEqual(sent, []);
});

test('Back or Undo cancels it: left unread', async () => {
  reset();
  arrivedAuto('t-1');
  arrival.pending = true;
  cancelArrival('t-1');
  routeMoved('t-1', 't-0');
  await Promise.resolve();
  assert.deepEqual(sent, []);
});

test('items opened by the user are not arrivals', async () => {
  reset();
  routeMoved('t-5', 't-6');
  settleArrival('t-6');
  await Promise.resolve();
  assert.deepEqual(sent, []);
});

test('an auto arrival with a draft stays unread when the user leaves it', async () => {
  reset();
  const drafted = new Set(['t-7']);
  arrivalHooks({ kept: (id) => drafted.has(id) });
  arrivedAuto('t-7');
  arrival.pending = true;
  routeMoved('t-7', 't-8');
  await Promise.resolve();
  assert.deepEqual(sent, []);
  arrivalHooks({ kept: () => false });
});

test('settling keeps the row listed before the read goes out', async () => {
  reset();
  const order = [];
  arrivalHooks({ poster: async (id) => (order.push('read ' + id), sent.push(id)), hold: (ev, id) => order.push(`hold ${ev} ${id}`) });
  arrivedAuto('t-1');
  arrival.pending = true;
  arrival.event = 'e-full-1';
  routeMoved('t-1', 't-2');
  await Promise.resolve();
  assert.deepEqual(order, ['hold e-full-1 t-1', 'read t-1']);
  arrivalHooks({ poster: async (id) => sent.push(id), hold: () => {} });
});

test('n opens an arrival, and reads the arrival it leaves only once', async () => {
  reset();
  stepArrival('', 't-1', true); // n from the list
  arrival.pending = true; // Detail: opening would have read it
  routeMoved('', 't-1');
  await Promise.resolve();
  assert.deepEqual(sent, [], 'shown, not read');
  stepArrival('t-1', 't-2', true); // n again
  routeMoved('t-1', 't-2');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1']);
  assert.ok(isAutoArrival('t-2'));
});

test('N back from an arrival leaves it unread', async () => {
  reset();
  arrivedAuto('t-2');
  arrival.pending = true;
  stepArrival('t-2', 't-1', false);
  routeMoved('t-2', 't-1');
  await Promise.resolve();
  assert.deepEqual(sent, []);
  assert.ok(isAutoArrival('t-1'));
});

test('N back from an item n stepped to reads it, so n never shows it again', async () => {
  reset();
  stepArrival('t-1', 't-2', true); // n (or Next) to t-2
  arrival.pending = true;
  routeMoved('t-1', 't-2');
  stepArrival('t-2', 't-1', false); // N (or Previous)
  routeMoved('t-2', 't-1');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-2']);
  assert.ok(isAutoArrival('t-1'));
});

test('J J J: an item left before its page loaded is read', async () => {
  reset();
  opened('t-1', 'e-1');
  routeMoved('t-1', 't-2');
  opened('t-2', 'e-2');
  routeMoved('t-2', 't-3');
  opened('t-3', ''); // a question, say
  routeMoved('t-3', 't-4');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1', 't-2']);
});

test('once its page has it, the page decides', async () => {
  reset();
  opened('t-1', 'e-1');
  pageHas('t-1');
  routeMoved('t-1', 't-2');
  await Promise.resolve();
  assert.deepEqual(sent, []);
});

test('n n n: a stepped arrival left before it loaded is read, once', async () => {
  reset();
  stepArrival('', 't-1', true);
  routeMoved('', 't-1');
  opened('t-1', 'e-1');
  stepArrival('t-1', 't-2', true);
  routeMoved('t-1', 't-2');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-1']);
});

test('left early, still unread: N back from the page\'s own move, marked by hand, or a draft', async () => {
  reset();
  arrivedAuto('t-2');
  opened('t-2', 'e-2');
  stepArrival('t-2', 't-1', false);
  routeMoved('t-2', 't-1');
  opened('t-3', 'e-3');
  cancelArrival('t-3');
  routeMoved('t-3', 't-4');
  arrivalHooks({ kept: () => true });
  opened('t-5', 'e-5');
  routeMoved('t-5', 't-6');
  arrivalHooks({ kept: () => false });
  await Promise.resolve();
  assert.deepEqual(sent, []);
});

test('N from an item opened with J, before it loaded, reads it', async () => {
  reset();
  opened('t-2', 'e-2');
  stepArrival('t-2', 't-1', false);
  routeMoved('t-2', 't-1');
  await Promise.resolve();
  assert.deepEqual(sent, ['t-2']);
});

test('readsOnOpen: what a row says opening it does', () => {
  const row = (over = {}, event = {}) => ({ unread: true, ...over, event: { id: 'e', kind: 'tell', ...event } });
  assert.ok(readsOnOpen(row()));
  assert.ok(readsOnOpen(row({}, { kind: 'deliverable', body: 'plain' })));
  for (const no of [
    null,
    row({ unread: false }),
    row({ deferred: true }),
    row({ draft: true }),
    row({}, { kind: 'ask' }),
    row({ attachments: 1 }, { kind: 'deliverable' }),
    row({}, { kind: 'deliverable', meta: { url: 'https://example.com' } }),
    row({}, { kind: 'deliverable', body: 'see https://example.com' }),
  ]) assert.ok(!readsOnOpen(no));
});
