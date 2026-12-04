import { test } from 'node:test';
import assert from 'node:assert/strict';
import { canCare, quotaBack, byHost, pickCaretakerProvider, caretakerTitle, caretakerName } from './caretaker.js';

const ready = { launch_ready: true };
const claude = { id: 'claude', verdict: 'blocked' };
const work = { id: 'work', verdict: 'usable' };
const codex = { id: 'codex', verdict: 'usable' };
const agy = { id: 'agy' };

test('only an out-of-quota agent on a machine that launches, not covered already', () => {
  assert.equal(canCare({ why: 'quota' }, ready), true);
  assert.equal(canCare({}, ready), true, 'why defaults to quota');
  assert.equal(canCare({ why: 'error' }, ready), false);
  assert.equal(canCare({ why: 'quota' }, { launch_ready: false }), false);
  assert.equal(canCare({ why: 'quota' }, undefined), false);
  assert.equal(canCare({ care: { state: 'covering' } }, ready), false);
  assert.equal(canCare({ care: { state: 'released' } }, ready), true);
});

test('an agent whose quota is back needs no care-taker; an unjudged seat still can get one', () => {
  assert.equal(canCare({ seat: { verdict: 'usable' } }, ready), false);
  assert.equal(quotaBack({ seat: { verdict: 'usable' } }), true);
  for (const seat of [undefined, {}, { verdict: 'blocked' }, { verdict: 'unknown' }]) {
    assert.equal(canCare({ seat }, ready), true, JSON.stringify(seat));
    assert.equal(quotaBack({ seat }), false);
  }
});

test('wards group by machine, in order of first appearance', () => {
  const a = { paseo: 'a', host: 'mb2' }, b = { paseo: 'b', host: 'scion' }, c = { paseo: 'c', host: 'mb2' }, d = { paseo: 'd' };
  assert.deepEqual(byHost([a, b, c, d]), [['mb2', [a, c]], ['scion', [b]], ['', [d]]]);
  assert.deepEqual(byHost([]), []);
});

test('provider: the last one with quota, else one no ward runs on', () => {
  const wards = [{ provider: 'claude' }, { provider: 'work' }];
  assert.equal(pickCaretakerProvider([claude, work, codex], wards, 'work'), 'work');
  assert.equal(pickCaretakerProvider([claude, work, codex], wards, 'claude'), 'codex', 'the last one is out of quota');
  assert.equal(pickCaretakerProvider([claude, work, codex], wards), 'codex');
  assert.equal(pickCaretakerProvider([claude, work], wards), 'work', 'only a ward provider has quota');
  assert.equal(pickCaretakerProvider([claude, { ...work, verdict: 'blocked' }], wards), 'claude');
  assert.equal(pickCaretakerProvider([claude, agy], wards), 'agy', 'unknown quota counts as free');
  assert.equal(pickCaretakerProvider([], wards), '');
});

test('title: the one ward by name, else the count', () => {
  assert.equal(caretakerTitle([{ title: 'Eval lead', paseo: 'x' }]), 'Care-taker for “Eval lead”');
  assert.equal(caretakerTitle([{ paseo: '3f9a1c2b-0000' }]), 'Care-taker for “3f9a1c2b”');
  assert.equal(caretakerTitle([{ paseo: 'a' }, { paseo: 'b' }]), 'Care-taker for 2 agents');
});

test('name: the care-taker is called that once', () => {
  assert.equal(caretakerName({ caretaker: { title: 'care-taker Eval lead, Plot helper', paseo: 'x' } }), 'care-taker Eval lead, Plot helper');
  assert.equal(caretakerName({ caretaker: { title: 'Night shift', paseo: 'x' } }), 'care-taker Night shift');
  assert.equal(caretakerName({ caretaker: { paseo: '3f9a1c2b-0000' } }), 'care-taker 3f9a1c2b');
  assert.equal(caretakerName(undefined), 'a care-taker');
});
