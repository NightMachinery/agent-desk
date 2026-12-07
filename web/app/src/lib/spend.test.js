// npm test (node --test)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spendModel, money, moneyTenth, tokens } from './spend.js';

const row = (date, provider, model, cost, input) => ({ date, provider, model, calls: 1, cost, input_tokens: input, output_tokens: 10 });

test('days fill the range, series sum per day', () => {
  const m = spendModel({
    since: '2026-01-30', days: 4,
    rows: [row('2026-01-31', 'openrouter', 'a', 1.5, 100), row('2026-01-31', 'alibaba', 'b', 0, 1000), row('2026-02-02', 'openrouter', 'a', 0.25, 50)],
    seats: [{ id: 'opencode:openrouter', name: 'openrouter', label: 'OpenRouter', verdict: 'usable', credit: { remaining: 5, total: 10 } }],
  });
  assert.deepEqual(m.days.map((d) => d.date), ['2026-01-30', '2026-01-31', '2026-02-01', '2026-02-02']);
  assert.equal(m.days[1].cost, 1.5);
  assert.equal(m.days[1].tokens, 1120);
  assert.equal(m.days[3].by['openrouter/a'].cost, 0.25);
  assert.deepEqual(m.series.map((s) => [s.key, s.slot]), [['alibaba/b', 1], ['openrouter/a', 2]]);
  assert.equal(m.series[1].label, 'a · OpenRouter');
  assert.equal(m.seats[0].tokens, 170);
  assert.equal(m.rows[0].date, '2026-02-02');
});

test('a ninth series folds into Other in the eighth slot', () => {
  const rows = Array.from({ length: 9 }, (_, i) => row('2026-01-01', 'p', `m${i}`, i + 1, 1));
  const m = spendModel({ since: '2026-01-01', days: 1, rows, seats: [] });
  assert.equal(m.series.length, 8);
  assert.deepEqual(m.series.at(-1), { key: 'other', slot: 8, label: 'Other', cost: 3, tokens: 22 });
  assert.equal(m.days[0].by.other.cost, 3);
});

test('money and tokens', () => {
  assert.equal(money(12.345), '$12.35');
  assert.deepEqual([26.552, 16.7, 0, 0.02, 1.25].map(moneyTenth), ['$26.6', '$16.7', '$0', '<$0.1', '$1.3']);
  assert.equal(money(0.001), '<$0.01');
  assert.equal(money(0), '$0.00');
  assert.equal(money(5, true), '$5');
  assert.equal(money(0.5, true), '$0.5');
  assert.equal(tokens(66_500_000), '66.5M');
  assert.equal(tokens(5300), '5k');
});

test('sources say which figures cover the whole account', () => {
  const m = spendModel({
    since: '2026-01-01', days: 1, rows: [],
    seats: [{ id: 'opencode:openrouter', name: 'openrouter', label: 'OpenRouter', verdict: 'usable' }],
    sources: [
      { provider: 'alibaba-model-studio', source: 'opencode-db' },
      { provider: 'openrouter', source: 'openrouter-activity', from: '2025-12-02', through: '2025-12-31' },
    ],
  });
  assert.equal(m.sources[0].wide, false);
  assert.match(m.sources[0].text, /^alibaba-model-studio: calls through OpenCode on this machine$/);
  assert.equal(m.sources[1].wide, true);
  assert.match(m.sources[1].text, /^OpenRouter: the whole account.*2025-12-31/);
  const hub = spendModel({ since: '2026-01-01', days: 1, rows: [], seats: [],
    sources: [{ provider: 'openrouter', source: 'openrouter-activity', through: '2025-12-31', host: 'hubhost' }] });
  assert.equal(hub.sources[0].text,
    "openrouter: the whole account, from hubhost, which reads OpenRouter's activity (UTC days to 2025-12-31); today from this machine's records");
  const none = spendModel({ since: '2026-01-01', days: 1, rows: [], seats: [],
    sources: [{ provider: 'openrouter', source: 'opencode-db', note: 'no OpenRouter management key stored: calls through OpenCode only' }] });
  assert.equal(none.sources[0].text, 'openrouter: calls through OpenCode on this machine (no OpenRouter management key stored)');
});

test('axis ticks keep their fractions below $10', () => {
  assert.deepEqual([0, 0.5, 1, 1.5, 2, 15, 2500].map((v) => money(v, true)), ['$0', '$0.5', '$1', '$1.5', '$2', '$15', '$2.5k']);
});
