// When a stopped agent's account has quota again, in words: "quota back in
// 2h 14m, at 21:30" (a weekday when it is not today), "quota available now",
// or '' when the keeper has not said.

/**
 * @param {{verdict?: string, available_at?: number} | null | undefined} seat
 * @param {number} now milliseconds since the epoch
 */
export function availableText(seat, now = Date.now()) {
  if (!seat) return '';
  if (seat.verdict === 'usable') return 'quota available now';
  if (seat.verdict !== 'blocked') return '';
  if (!seat.available_at) return 'quota used up; reset time unknown';
  const at = seat.available_at * 1000;
  const mins = Math.ceil((at - now) / 60000);
  if (mins <= 0) return 'quota due back now';
  const d = Math.floor(mins / 1440), h = Math.floor((mins % 1440) / 60), m = mins % 60;
  const span = d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
  const when = new Date(at);
  const clock = when.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  const sameDay = new Date(now).toDateString() === when.toDateString();
  const day = sameDay ? '' : when.toLocaleDateString([], { weekday: 'short' }) + ' ';
  return `quota back in ${span}, at ${day}${clock}`;
}

/**
 * What agent-quotas is doing about a temporary error (a stopped card's
 * retry: resumes so far of cap, next_at in Unix seconds, stopped once no
 * more will be sent): "retrying in 4m (2 of 5)", or that retries ran out.
 */
export function retryText(retry, now = Date.now()) {
  if (!retry) return '';
  const tries = retry.cap ? ` (${retry.resumes} of ${retry.cap} tried)` : '';
  if (retry.stopped) return `automatic retries stopped${tries}`;
  if (!retry.next_at) return '';
  const mins = Math.ceil((retry.next_at * 1000 - now) / 60000);
  if (mins <= 0) return `retrying now${tries}`;
  const h = Math.floor(mins / 60), m = mins % 60;
  return `retrying in ${h ? `${h}h ${m}m` : `${m}m`}${tries}`;
}

const KINDS = { claude: 'Claude', codex: 'Codex', agy: 'Antigravity', gemini: 'Gemini' };
// Kinds whose accounts are named by their label alone: an OpenCode seat is
// a provider ("OpenRouter", "Alibaba Cloud Token Plan"), not OpenCode's.
const LABEL_ONLY = new Set(['opencode']);

/**
 * The account an agent runs on, as the user names it: its kind and its
 * agent-quotas label ("Claude work", "Antigravity m", "OpenRouter" for an
 * OpenCode seat); the Paseo provider id
 * when the keeper has not seated it.
 * @param {any} a a card of api/quota
 */
export function accountName(a) {
  const id = a?.seat?.account ?? '';
  const label = a?.seat?.label || id.split(':')[1] || '';
  if (!id || !label) return a?.provider ?? '';
  const kind = id.split(':')[0];
  if (LABEL_ONLY.has(kind)) return label;
  return `${KINDS[kind] ?? kind.charAt(0).toUpperCase() + kind.slice(1)} ${label}`;
}
