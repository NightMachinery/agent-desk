// The Spend page's data: agent-quotas' spend document (rows per local day,
// provider and model) shaped into days, series and seats for its charts.

/** The range choices, in days. */
export const RANGES = [7, 14, 30, 90];

/** Named series beyond this fold into "Other" (the eighth colour slot). */
const MAX_NAMED = 7;

/** A dollar amount: "$12.34", "<$0.01", "$1.2k"; on an axis, "$5". */
export function money(v, axis = false) {
  if (v == null || Number.isNaN(v)) return '';
  // An axis tick keeps its fraction below $10 ($1.5, not a second "$2").
  if (axis) return v >= 1000 ? `$${+(v / 1000).toFixed(1)}k` : `$${+v.toFixed(v < 10 ? 2 : 0)}`;
  if (v > 0 && v < 0.005) return '<$0.01';
  if (v >= 10000) return `$${(v / 1000).toFixed(1)}k`;
  return `$${v.toFixed(2)}`;
}

/** A tile's amount, to a tenth (half up): "$26.6", "$0", "<$0.1"; the
 * table and the chart keep cents. */
export function moneyTenth(v) {
  if (v == null || Number.isNaN(v)) return '';
  if (v >= 10000) return `$${(v / 1000).toFixed(1)}k`;
  const t = Math.round(v * 10);
  if (t === 0) return v > 0 ? '<$0.1' : '$0';
  return `$${(t / 10).toFixed(1)}`;
}

/** A token count: "1.2M", "340k", "12". */
export function tokens(v) {
  if (v == null || Number.isNaN(v)) return '';
  if (v >= 1e9) return `${+(v / 1e9).toFixed(1)}B`;
  if (v >= 1e6) return `${+(v / 1e6).toFixed(1)}M`;
  if (v >= 1e3) return `${Math.round(v / 1e3)}k`;
  return String(Math.round(v));
}

const rowTokens = (r) =>
  (r.input_tokens ?? 0) + (r.output_tokens ?? 0) + (r.reasoning_tokens ?? 0) + (r.cache_read_tokens ?? 0) + (r.cache_write_tokens ?? 0);

/** The local days from since, count of them, as YYYY-MM-DD. */
function dayList(since, count) {
  const [y, mo, d] = since.split('-').map(Number);
  const out = [];
  for (let i = 0; i < count; i++) {
    const t = new Date(y, mo - 1, d + i);
    const iso = `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`;
    out.push({
      date: iso,
      short: t.toLocaleDateString([], { month: 'short', day: 'numeric' }),
      long: t.toLocaleDateString([], { weekday: 'short', month: 'short', day: 'numeric' }),
    });
  }
  return out;
}

/**
 * @param {{since: string, days: number, rows?: any[], seats?: any[]}} doc
 */
export function spendModel(doc) {
  const rows = doc.rows ?? [];
  const seatLabel = Object.fromEntries((doc.seats ?? []).map((s) => [s.name, s.label]));
  const label = (p) => seatLabel[p] ?? p;

  // Series: one per provider and model; colour slots follow the key's
  // name, never its rank, so a range change does not repaint the survivors.
  const totals = new Map();
  for (const r of rows) {
    const key = `${r.provider}/${r.model}`;
    const t = totals.get(key) ?? { key, provider: r.provider, model: r.model, cost: 0, tokens: 0 };
    t.cost += r.cost ?? 0;
    t.tokens += rowTokens(r);
    totals.set(key, t);
  }
  const ranked = [...totals.values()].sort((a, b) => b.cost - a.cost || b.tokens - a.tokens);
  const named = new Set((ranked.length > MAX_NAMED + 1 ? ranked.slice(0, MAX_NAMED) : ranked).map((s) => s.key));
  const keyOf = (k) => (named.has(k) ? k : 'other');
  const series = [...named].sort().map((k, i) => {
    const t = totals.get(k);
    return { key: k, slot: i + 1, label: `${t.model} · ${label(t.provider)}`, cost: 0, tokens: 0 };
  });
  if (named.size < totals.size) series.push({ key: 'other', slot: 8, label: 'Other', cost: 0, tokens: 0 });
  const byKey = Object.fromEntries(series.map((s) => [s.key, s]));

  const days = dayList(doc.since, doc.days).map((d) => ({ ...d, cost: 0, tokens: 0, calls: 0, by: /** @type {Record<string, {cost: number, tokens: number}>} */ ({}) }));
  const dayIndex = Object.fromEntries(days.map((d, i) => [d.date, i]));
  for (const r of rows) {
    const i = dayIndex[r.date];
    if (i == null) continue;
    const d = days[i], k = keyOf(`${r.provider}/${r.model}`), t = rowTokens(r), c = r.cost ?? 0;
    const cell = (d.by[k] ??= { cost: 0, tokens: 0 });
    cell.cost += c;
    cell.tokens += t;
    d.cost += c;
    d.tokens += t;
    d.calls += r.calls ?? 0;
    byKey[k].cost += c;
    byKey[k].tokens += t;
  }

  const seats = (doc.seats ?? []).map((s) => ({
    ...s,
    tokens: rows.filter((r) => r.provider === s.name).reduce((n, r) => n + rowTokens(r), 0),
  }));
  const table = rows
    .map((r) => ({ date: r.date, provider: r.provider, seat: label(r.provider), model: r.model, calls: r.calls, cost: r.cost ?? 0, tokens: rowTokens(r) }))
    .sort((a, b) => (a.date === b.date ? b.cost - a.cost || b.tokens - a.tokens : a.date < b.date ? 1 : -1));
  return { days, series, seats, rows: table, sources: sourceLines(doc, label) };
}

/**
 * Where each provider's figures come from, one line each, for the charts'
 * captions: OpenRouter's activity covers the whole account (UTC days), else
 * OpenCode's own records cover the calls it made on this machine.
 * @param {{sources?: any[], timezone?: string}} doc
 * @param {(p: string) => string} label
 */
function sourceLines(doc, label) {
  return (doc.sources ?? []).map((s) => {
    if (s.source === 'openrouter-activity') {
      // host: the hub desk's machine read it (another desk shows its figures).
      const from = s.host ? `from ${s.host}, which reads OpenRouter's activity` : "from OpenRouter's activity";
      return { provider: s.provider, wide: true,
        text: `${label(s.provider)}: the whole account, ${from} (UTC days to ${s.through}); today from ${s.host ? "this machine's" : "OpenCode's"} records` };
    }
    return { provider: s.provider, wide: false,
      text: `${label(s.provider)}: calls through OpenCode on this machine${s.note ? ` (${s.note.replace(/:.*$/, '')})` : ''}` };
  });
}
