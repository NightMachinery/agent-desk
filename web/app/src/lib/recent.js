// Most recently used lists, kept per device in the browser (localStorage),
// as M-x's history is (mx.js): the places SPC RET went to, and the nodes
// tasks were filed at. Each list holds strings, the most recent first.

export const PLACES = 'agent-desk.recent-places';
export const FILED = 'agent-desk.recent-filed';
const MAX = 50;

/** The list after using value: it moves to the front. */
export function remember(list, value, max = MAX) {
  return [value, ...list.filter((v) => v !== value)].slice(0, max);
}

/** values ordered: first (those of them present), then the recent ones,
 * most recent first, then the rest as given. */
export function byRecent(values, recent, first = []) {
  const have = new Set(values);
  const out = [];
  const seen = new Set();
  for (const v of [...first, ...recent, ...values]) {
    if (!have.has(v) || seen.has(v)) continue;
    seen.add(v);
    out.push(v);
  }
  return out;
}

/** The saved list under key (an empty one when the browser keeps none). */
export function load(key, store = globalThis.localStorage) {
  try {
    const list = JSON.parse(store?.getItem(key) ?? 'null');
    if (Array.isArray(list)) return list.filter((v) => typeof v === 'string');
  } catch {
    // A damaged entry: start again.
  }
  return [];
}

export function save(key, list, store = globalThis.localStorage) {
  try {
    store?.setItem(key, JSON.stringify(list));
  } catch {
    // Storage full or off: the order just does not learn.
  }
}

/** Records values as used, the last one most recent, and saves the list. */
export function use(key, values, store = globalThis.localStorage) {
  let list = load(key, store);
  for (const v of values) list = remember(list, v);
  save(key, list, store);
}
