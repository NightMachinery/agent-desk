// Care-taker dialog: which stopped agents can be a care-taker's wards, how
// one launch splits by machine, and which provider to offer first.
//
// A ward is a card of GET api/quota (why "quota"); its care, when it has
// one, is {id, caretaker: {paseo, title}, since, state: "covering" |
// "released"}. A provider is one entry of GET api/providers, as in
// replace.js.
import { short } from './format.js';

/** Whether a's quota is back: it can resume, and needs no care-taker. A
 * seat the keeper has not judged is not back. */
export const quotaBack = (a) => a?.seat?.verdict === 'usable';

/**
 * How a care names its care-taker, saying "care-taker" once: the launcher
 * titles it "care-taker <its wards>", so the word is added only to a title
 * without it, or to the short id of an agent with no title.
 * @param {any} care the care of a card of api/quota
 */
export function caretakerName(care) {
  const c = care?.caretaker ?? {};
  const title = (c.title ?? '').trim();
  if (/^care-taker(\s|$)/i.test(title)) return title;
  const rest = title || short(c.paseo ?? '');
  return rest ? `care-taker ${rest}` : 'a care-taker';
}

/**
 * Whether agent a can get a care-taker: stopped at a usage limit (not by an
 * error), on a machine that can launch agents, not covered already, and its
 * quota not back (the server refuses that: resume it instead). A released
 * care can start again.
 * @param {any} a a card of api/quota
 * @param {any} machine what a's machine offers (launch_ready)
 */
export function canCare(a, machine) {
  return !!a && (a.why || 'quota') === 'quota' && !!machine?.launch_ready && a.care?.state !== 'covering' && !quotaBack(a);
}

/**
 * The wards grouped by the machine they run on, in order of first
 * appearance: [[host, wards]]. One request starts one care-taker on one
 * machine, so a launch makes one request per group.
 * @param {any[]} wards
 * @returns {[string, any[]][]}
 */
export function byHost(wards) {
  const groups = new Map();
  for (const a of wards ?? []) {
    const h = a.host ?? '';
    if (!groups.has(h)) groups.set(h, []);
    groups.get(h).push(a);
  }
  return [...groups.entries()];
}

/**
 * The provider to select first: the one the user last started a care-taker
 * on, if it has quota; else the first with quota that no ward runs on (a
 * ward's provider is likely the one out of quota); else the first with
 * quota; else the first.
 */
export function pickCaretakerProvider(providers, wards = [], lastProvider = '') {
  if (!providers?.length) return '';
  const free = providers.filter((p) => p.verdict !== 'blocked');
  const last = free.find((p) => p.id === lastProvider);
  if (last) return last.id;
  const theirs = new Set((wards ?? []).map((a) => a.provider));
  return (free.find((p) => !theirs.has(p.id)) ?? free[0] ?? providers[0]).id;
}

/** The dialog's title: the ward's name for one, the count for several. */
export function caretakerTitle(wards) {
  const n = wards?.length ?? 0;
  if (n === 1) return `Care-taker for “${wards[0].title || short(wards[0].paseo)}”`;
  return `Care-taker for ${n} agents`;
}
