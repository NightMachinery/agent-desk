// When a stopped agent's account has quota again, in words: "quota back in
// 2h 14m, at 21:30" (a weekday when it is not today), "quota available now",
// or '' when the keeper has not said. A window nearly full (FULL% or more)
// still stops the agent even when the keeper rates the account usable (a
// Codex workspace runs out of credits short of 100%): then its reset is the
// time given, "5h window 97% used".

/** A window this full counts as the one holding the agent back. */
export const FULL = 90;

/** "in 2h 14m, at 21:30", with the weekday when it is not today. */
function backIn(at, now) {
  const mins = Math.ceil((at - now) / 60000);
  if (mins <= 0) return '';
  const d = Math.floor(mins / 1440), h = Math.floor((mins % 1440) / 60), m = mins % 60;
  const span = d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
  const when = new Date(at);
  const clock = when.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  const sameDay = new Date(now).toDateString() === when.toDateString();
  const day = sameDay ? '' : when.toLocaleDateString([], { weekday: 'short' }) + ' ';
  return `in ${span}, at ${day}${clock}`;
}

/**
 * The seat's state for a stopped card: its text and whether it means the
 * agent can run (ok).
 * @param {{verdict?: string, available_at?: number, windows?: {window: string, used: number, resets_at?: number}[]} | null | undefined} seat
 * @param {number} now milliseconds since the epoch
 * @returns {{text: string, ok: boolean, detail?: string}}
 */
export function seatState(seat, now = Date.now()) {
  if (!seat) return { text: '', ok: false };
  const full = (seat.windows ?? []).find((w) => w.used >= FULL && w.resets_at && w.resets_at * 1000 > now);
  const fullText = full ? `${full.window} window ${Math.round(full.used)}% used` : '';
  if (seat.verdict === 'blocked') {
    const at = seat.available_at ?? full?.resets_at;
    if (!at) return { text: 'quota used up; reset time unknown', ok: false };
    const when = backIn(at * 1000, now);
    return { text: when ? `quota back ${when}` : 'quota due back now', detail: seat.available_at ? '' : fullText, ok: false };
  }
  if (full) return { text: `quota back ${backIn(full.resets_at * 1000, now)}`, detail: fullText, ok: false };
  if (seat.verdict === 'usable') return { text: 'quota available now', ok: true };
  return { text: '', ok: false };
}

/** seatState's text, with its detail in parentheses. */
export function availableText(seat, now = Date.now()) {
  const st = seatState(seat, now);
  return st.detail ? `${st.text} (${st.detail})` : st.text;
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
  // A Codex label is the ChatGPT workspace, which several logins share:
  // the login's own name (its alias) tells them apart.
  if (kind === 'codex') return `Codex ${id.split(':')[1] || label}`;
  return `${KINDS[kind] ?? kind.charAt(0).toUpperCase() + kind.slice(1)} ${label}`;
}
