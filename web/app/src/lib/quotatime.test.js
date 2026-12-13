// npm test (node --test)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { accountName, availableText, retryText, seatState } from './quotatime.js';

const now = new Date(2026, 10, 19, 19, 16, 0).getTime();
const at = (d) => d.getTime() / 1000;

test('no seat or unknown verdict says nothing', () => {
  assert.equal(availableText(null, now), '');
  assert.equal(availableText({ verdict: 'unknown' }, now), '');
});

test('usable now', () => {
  assert.equal(availableText({ verdict: 'usable' }, now), 'quota available now');
});

test('later today: span and clock', () => {
  const s = availableText({ verdict: 'blocked', available_at: at(new Date(2026, 10, 19, 21, 30)) }, now);
  assert.match(s, /^quota back in 2h 14m, at \d/);
  assert.ok(!/Mon|Tue|Wed|Thu|Fri|Sat|Sun/.test(s), s);
});

test('another day names the weekday', () => {
  const s = availableText({ verdict: 'blocked', available_at: at(new Date(2026, 10, 23, 14, 59)) }, now);
  assert.match(s, /^quota back in 3d 19h, at \S+ \d/);
});

test('minutes only, past due, unknown time', () => {
  assert.equal(availableText({ verdict: 'blocked', available_at: at(new Date(2026, 10, 19, 19, 40)) }, now).split(',')[0], 'quota back in 24m');
  assert.equal(availableText({ verdict: 'blocked', available_at: at(new Date(2026, 10, 19, 19, 0)) }, now), 'quota due back now');
  assert.equal(availableText({ verdict: 'blocked' }, now), 'quota used up; reset time unknown');
});

test('a window nearly full holds the agent back though the keeper says usable', () => {
  const resets = at(new Date(2026, 10, 19, 23, 40));
  const windows = [{ window: '5h', used: 97, resets_at: resets }, { window: 'weekly', used: 31, resets_at: resets + 86400 }];
  for (const verdict of ['usable', 'unknown']) {
    const s = seatState({ verdict, windows }, now);
    assert.equal(s.ok, false);
    assert.equal(s.detail, '5h window 97% used');
    assert.match(availableText({ verdict, windows }, now), /^quota back in 4h 24m, at \d.* \(5h window 97% used\)$/);
  }
  // A blocked seat without a time of its own takes the full window's.
  assert.match(availableText({ verdict: 'blocked', windows }, now), /^quota back in 4h 24m/);
  // A window that reset since the reading does not count.
  assert.deepEqual(seatState({ verdict: 'usable', windows: [{ window: '5h', used: 97, resets_at: at(new Date(2026, 10, 19, 19, 0)) }] }, now), { text: 'quota available now', ok: true });
});

test('accountName: kind and keeper label, else the provider id', () => {
  assert.equal(accountName({ provider: 'codex', seat: { account: 'codex:cis', label: "F's Research Workspace" } }), 'Codex cis');
  assert.equal(accountName({ provider: 'handoff-claude-0cb9', seat: { account: 'claude:work', label: 'work' } }), 'Claude work');
  assert.equal(accountName({ provider: 'claude', seat: { account: 'claude:default' } }), 'Claude default');
  assert.equal(accountName({ provider: 'antigravity', seat: { account: 'agy:m', label: 'm' } }), 'Antigravity m');
  assert.equal(accountName({ provider: 'x', seat: { account: 'newkind:a', label: 'a' } }), 'Newkind a');
  assert.equal(accountName({ provider: 'claude' }), 'claude');
  assert.equal(accountName({ provider: 'opencode', seat: { account: 'opencode:openrouter', label: 'OpenRouter' } }), 'OpenRouter');
  assert.equal(accountName({ provider: 'opencode', seat: { account: 'opencode:alibaba-model-studio' } }), 'alibaba-model-studio');
});

test('retryText says when agent-quotas retries a temporary error', () => {
  const now = 1_000_000_000_000;
  assert.equal(retryText(null, now), '');
  assert.equal(retryText({ resumes: 1, cap: 5, next_at: now / 1000 + 240 }, now), 'retrying in 4m (1 of 5 tried)');
  assert.equal(retryText({ resumes: 2, cap: 5, next_at: now / 1000 + 3900 }, now), 'retrying in 1h 5m (2 of 5 tried)');
  assert.equal(retryText({ resumes: 5, cap: 5, stopped: true }, now), 'automatic retries stopped (5 of 5 tried)');
  assert.equal(retryText({ resumes: 0, cap: 5 }, now), '');
});
