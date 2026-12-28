// Auto-navigation: where Next open item (n) goes, and where a wide screen
// moves on to once an item is dealt with (answered, approved, denied,
// dismissed, a message sent). Only open items are destinations (an open
// question, an unread item): a read one still listed (lingering, or under
// Show: All) is not waiting. Pinned items never are: they stay on top by
// choice. Previous and Next still walk every item in list order.
//
// The order (the "nav" setting, shared by every device): four criteria, in
// the order the user drags them to (order), the default one being:
// 1. Fewer views first (views): how often the dashboard has opened the item,
//    on any device. Most items are read on opening and leave the open set,
//    but an open question stays, so this sends n to the questions not yet
//    looked at, and never back and forth between two open questions.
// 2. Kind (kind, ordered by kinds): blocked questions, questions with a
//    default, deliverables, responses, notices, unless reordered.
// 3. Nearness (near): the item nearest the one just left in the run tree,
//    by the longest shared node path: the same node, then the same run,
//    then the same project, then the rest. With nothing left in this
//    project, the other criteria pick the next item, and nearness then
//    counts from it, so the walk stays in its project. No effect from the
//    list (no item just left).
// 4. Age (age): newest first (the default), or oldest first.
// Views, kind and nearness can each be turned off; age always breaks the
// remaining ties, then the list's order.

/**
 * The Needs you items still waiting: open questions, by display id. A
 * question answered or dismissed can stay listed (Last hour, Show: All, a
 * row kept while you read it), but it no longer waits, so auto-navigation
 * and Next must not go back to it.
 * @param {{ items: any[] }[]} groups
 */
export function openQuestions(groups) {
  return groups
    .flatMap((g) => g.items)
    .filter((it) => !it.answered && !it.question?.answer_id && !it.dismissed)
    .map((it) => it.display_id);
}

export const navKinds = ['blocked', 'default', 'deliverable', 'response', 'notice'];

export const navKindNames = {
  blocked: 'Blocked questions',
  default: 'Questions with a default',
  deliverable: 'Deliverables',
  response: 'Responses to you',
  notice: 'Notices',
};

export const navCriteria = ['views', 'kind', 'near', 'age'];

export const navCriterionNames = {
  views: 'Fewer views',
  kind: 'Kind',
  near: 'Nearness',
  age: 'Age',
};

/** @typedef {{ order: string[], views: boolean, kind: boolean, near: boolean, kinds: string[], age: 'old' | 'new' }} NavPrefs */
/** @typedef {{ kind?: string, ts?: number, views?: number, path?: string }} NavInfo */

/** @type {NavPrefs} */
export const defaultNav = { order: navCriteria, views: true, kind: true, near: true, kinds: navKinds, age: 'new' };

/** names made whole: unknown or repeated ones dropped, missing ones
 * appended in all's order. */
const whole = (names, all) => {
  const known = (Array.isArray(names) ? names : []).filter((k, i, xs) => all.includes(k) && xs.indexOf(k) === i);
  return [...known, ...all.filter((k) => !known.includes(k))];
};
const bool = (v, d) => (typeof v === 'boolean' ? v : d);

/** prefs made whole: unknown kinds dropped, missing ones appended in the
 * default order, anything else back to its default.
 * @returns {NavPrefs} */
export function normNav(prefs) {
  const p = prefs && typeof prefs === 'object' ? prefs : {};
  return {
    order: whole(p.order, navCriteria),
    views: bool(p.views, defaultNav.views),
    kind: bool(p.kind, defaultNav.kind),
    near: bool(p.near, defaultNav.near),
    kinds: whole(p.kinds, navKinds),
    age: p.age === 'old' ? 'old' : 'new',
  };
}

/** Whether prefs are the default ones (saved as null). */
export function isDefaultNav(prefs) {
  return JSON.stringify(normNav(prefs)) === JSON.stringify(defaultNav);
}

/**
 * The open, unpinned item auto-navigation goes to from here, or '' when no
 * other is open.
 * @param {string[]} order the list's ids, in the order shown (the last tie-break)
 * @param {string} here the item shown, never the answer
 * @param {Set<string>} pinned ids of pinned items, in any section
 * @param {Set<string>} open ids of open items
 * @param {(id: string) => NavInfo | undefined} info each item's kind, time (ms), views and node path
 * @param {NavPrefs} prefs
 * @param {string} [from] the node path of here, when info does not know it
 */
export function navTarget(order, here, pinned, open, info = () => undefined, prefs = defaultNav, from = info(here)?.path ?? '') {
  const p = normNav(prefs);
  const rank = new Map(p.kinds.map((k, i) => [k, i]));
  const sign = p.age === 'new' ? -1 : 1;
  const at = here && from ? from.split('/') : null;
  /** @type {Record<string, (x: NavInfo) => number>} */
  const by = {
    views: (x) => (p.views ? (x.views ?? 0) : 0),
    kind: (x) => (p.kind ? (rank.get(x.kind ?? '') ?? rank.size) : 0),
    near: (x) => (p.near && at ? -shared(at, x.path) : 0),
    age: (x) => (x.ts == null ? Infinity : sign * x.ts),
  };
  let best = '';
  /** @type {number[] | null} */
  let bestKey = null;
  order.forEach((id, i) => {
    if (id === here || pinned.has(id) || !open.has(id)) return;
    const x = info(id) ?? {};
    const key = [...p.order.map((c) => by[c](x)), i];
    if (!bestKey || before(key, bestKey)) [best, bestKey] = [id, key];
  });
  return best;
}

/** How many leading segments of the node path path shares with at. */
function shared(at, path) {
  if (!path) return 0;
  const segs = path.split('/');
  let n = 0;
  while (n < at.length && n < segs.length && at[n] === segs[n]) n++;
  return n;
}

/** @param {number[]} a @param {number[]} b */
function before(a, b) {
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return a[i] < b[i];
  return false;
}

// When nothing open is left (n finds nothing, or the last open item was just
// dealt with), the toast says so, once: ALL_CLEAR_KEY keeps a repeat from
// stacking a second copy. n and N's other stops (only the item shown is
// open, nothing open before it) use the same key, so they replace it.
export const ALL_CLEAR = '🎉 All caught up';
export const ALL_CLEAR_KEY = 'all-clear';

/** What a clear list says: in a role (or one session's list), only that it
 * is clear, with how many items are open elsewhere. */
export function clearText(path, elsewhere = 0) {
  if (!elsewhere) return ALL_CLEAR;
  return `Caught up in ${path.split('/').at(-1) || 'this session'}, ${elsewhere} open elsewhere`;
}
