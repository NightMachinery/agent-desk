// Pausing agents until a reset, without the page: what ends a pause in
// words, which agents the Pause dialog ticks, and what it sends
// (PauseDialog.svelte, PausedAgents.svelte, PauseButton.svelte).

/** "Mon 14:00", the weekday left out today and the date added past a week. */
export function clockText(at, now = Date.now()) {
  const d = new Date(at);
  const clock = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  if (new Date(now).toDateString() === d.toDateString()) return clock;
  const far = Math.abs(at - now) > 6 * 864e5;
  return `${d.toLocaleDateString([], far ? { weekday: 'short', day: 'numeric', month: 'short' } : { weekday: 'short' })} ${clock}`;
}

/** "3d 2h", "2h 14m", "5m"; '' when the time has come. */
export function spanText(ms) {
  const mins = Math.ceil(ms / 60000);
  if (mins <= 0) return '';
  const d = Math.floor(mins / 1440), h = Math.floor((mins % 1440) / 60), m = mins % 60;
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
}

/** "Mon 14:00 (in 3d 2h)", or '' for no time. */
export function whenText(at, now = Date.now()) {
  if (!at) return '';
  const span = spanText(at - now);
  return clockText(at, now) + (span ? ` (in ${span})` : '');
}

const WINDOWS = { weekly: 'weekly', '5h': '5-hour' };

/** When a pause is due to end (ms), or 0 when nothing says. */
export function dueAt(until) {
  const at = until?.at || until?.resets_at;
  return at ? new Date(at).getTime() : 0;
}

/** What ends a pause: "until its weekly reset, Mon 14:00". */
export function untilText(until, now = Date.now()) {
  if (!until) return '';
  if (until.clear) return 'until its account is back under its reserve';
  const at = dueAt(until);
  if (until.window) return `until its ${WINDOWS[until.window] ?? until.window} reset${at ? `, ${clockText(at, now)}` : ''}`;
  return at ? `until ${clockText(at, now)}` : '';
}

/** A seat's window (weekly, 5h), or undefined. */
export const windowOf = (seat, name) => (seat?.windows ?? []).find((w) => w.window === name);

/** When a seat's window resets (ms), or 0. */
export const resetOf = (seat, name) => (windowOf(seat, name)?.resets_at ?? 0) * 1000;

/** States in which an agent has work a pause holds back. */
export const working = (c) => c.state === 'running' || c.state === 'quota' || c.state === 'error';

export const stateText = { running: 'running', quota: 'out of quota', error: 'stopped by an error', paused: 'paused', idle: 'idle' };

/** The ids under agent id in the tree, at any depth. */
export function branch(tree, id) {
  const at = tree.findIndex((c) => c.paseo === id);
  const out = [];
  for (let i = at + 1; at >= 0 && i < tree.length && tree[i].depth > tree[at].depth; i++) out.push(tree[i].paseo);
  return out;
}

/** Whether the dialog ticks an agent at first: the one it is for, and its
 * subagents with work in hand. A subagent paused on its own keeps its own
 * end, unless the dialog changes a pause that covers the parent too. */
export function tickedAtFirst(tree, c) {
  if (c.depth === 0) return true;
  return working(c) || (c.state === 'paused' && tree[0]?.state === 'paused');
}

/** The subagents ticked at first: what "its subagents too" stands for. */
export const subsAtFirst = (tree) => tree.filter((c) => c.depth > 0 && tickedAtFirst(tree, c)).map((c) => c.paseo);

/** The ticked agents whose account is known to have no such window: they
 * need a time. */
export const lacking = (tree, picked, name) =>
  tree.filter((c) => picked.has(c.paseo) && (c.seat?.windows ?? []).length > 0 && !windowOf(c.seat, name));

/**
 * What ends the pause, from the dialog's fields, or why it cannot be sent.
 * @param {{kind: string, hours?: number | null, at?: string}} f kind: weekly,
 *   5h, hours or at (a datetime-local value)
 * @returns {{until?: {window?: string, at?: string}, why?: string}}
 */
export function untilOf(f, now = Date.now()) {
  if (f.kind === 'weekly' || f.kind === '5h') return { until: { window: f.kind } };
  if (f.kind === 'hours') {
    const h = Number(f.hours);
    if (!f.hours || !Number.isFinite(h) || h <= 0) return { why: 'Say for how many hours' };
    return { until: { at: new Date(now + h * 3600e3).toISOString() } };
  }
  const at = f.at ? new Date(f.at).getTime() : NaN;
  if (Number.isNaN(at)) return { why: 'Pick a date and time' };
  if (at <= now) return { why: 'That time has passed: pick a later one' };
  return { until: { at: new Date(at).toISOString() } };
}

/** A time as a datetime-local value, in local time. */
export function localInput(ms) {
  const d = new Date(ms);
  return new Date(ms - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}

/** Paused agents as families: each one whose parent is not paused, with the
 * paused agents under it, parents first. */
export function families(list) {
  const ids = new Set(list.map((p) => p.paseo));
  const kids = new Map();
  for (const p of list) if (p.parent && ids.has(p.parent.paseo)) kids.set(p.parent.paseo, [...(kids.get(p.parent.paseo) ?? []), p]);
  const under = (id, depth) => (kids.get(id) ?? []).flatMap((p) => [{ ...p, depth }, ...under(p.paseo, depth + 1)]);
  return list.filter((p) => !p.parent || !ids.has(p.parent.paseo)).map((top) => ({ top, subs: under(top.paseo, 1) }));
}
