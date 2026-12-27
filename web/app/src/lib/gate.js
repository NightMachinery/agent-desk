// What the Codex page says of a program and an account
// (components/Gate.svelte), from GET api/gate.

/** Why an account is not at the gate, or since when it is; bad marks a
 * problem. */
export function loginState(doc, alias, now = Date.now()) {
  const problem = doc.gate?.problems?.[alias];
  const at = doc.gate?.state?.accounts?.find((a) => a.name === alias);
  const until = at ? ` until ${day(at.expires * 1000)}` : '';
  if (problem) return { text: at ? `there${until}, but ${problem}` : problem, bad: true };
  if (at?.trouble === 'rejected') return { text: 'ChatGPT rejects its login there: sign it in again under Codex accounts', bad: true };
  if (at?.trouble) return { text: `there${until}, but the gate says: ${at.trouble}`, bad: true };
  if (at?.spent * 1000 > now) return { text: `used up until ${day(at.spent * 1000)}`, bad: true };
  if (at) return { text: `at the gate${until}`, bad: false };
  if (!doc.host) return { text: 'no gate is set', bad: false };
  return { text: doc.here ? 'sent within a minute' : `${doc.hub} sends it`, bad: false };
}

/** What a program is doing now, in the gate's words made plain. */
export function programState(doc, name, now = Date.now()) {
  const p = doc.programs.find((x) => x.name === name);
  if (doc.paused) return { text: 'stopped with every program', bad: true };
  if (p?.paused) return { text: 'stopped', bad: true };
  const at = doc.gate?.state?.programs?.find((x) => x.name === name);
  if (!at) return { text: 'not at the gate yet', bad: false };
  const until = at.until * 1000 > now ? ` until ${day(at.until * 1000)}` : '';
  const why = {
    limit: `its limit is reached${until}`,
    spent: `ChatGPT's own limit is reached${until}`,
    'no account': 'none of its accounts is at the gate',
    'lapsed login': 'the login has ended',
    paused: 'stopped',
    'not in the rules': 'waiting for the new rules',
  };
  if (at.blocked) return { text: why[at.blocked] ?? at.blocked, bad: true };
  if (!at.key_made) return { text: 'ready; it has no key yet', bad: false };
  if (at.busy) return { text: `answering${at.account ? ` on ${at.account}` : ''}`, bad: false };
  return { text: at.key_used ? `last used ${day(at.key_used * 1000)}` : 'ready, not used yet', bad: false };
}

/** What the gate did not pass on for a program in the last week, the latest
 * first, three at most. */
export function refusals(doc, name, now = Date.now()) {
  return (doc.gate?.state?.refused ?? [])
    .filter((r) => r.program === name && r.last * 1000 > now - 7 * 86400_000)
    .slice(0, 3)
    .map((r) => `${r.what}${r.times > 1 ? `, ${r.times} times` : ''}, last ${day(r.last * 1000)}`);
}

/** How much is used of an account's windows, as the gate last read it. */
export function usedText(doc, alias) {
  const ws = doc.gate?.state?.accounts?.find((a) => a.name === alias)?.windows ?? [];
  return ws.map((w) => `${Math.round(w.used)}% of ${w.minutes >= 10000 ? 'the week' : `${Math.round(w.minutes / 60)} hours`}`).join(', ');
}

export function day(ms) {
  return new Date(ms).toLocaleString([], { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
}

/** A share typed as a percent: a number from 0 to max, or null. */
export function share(text, max) {
  const t = String(text ?? '').trim().replace(/%$/, '');
  const n = Number(t);
  return t && n >= 0 && n <= max ? n : null;
}
