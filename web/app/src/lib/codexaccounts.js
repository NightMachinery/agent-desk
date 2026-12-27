// The logic of the Codex page's accounts (components/CodexAccounts.svelte): the
// accounts of every machine as one row per account, which sign-ins are
// still missing, and the order to make them in. Server:
// internal/cli/codexaccounts.go.
import { availableText } from './quotatime.js';

/** An account's name: lower-case letters, digits and hyphens, at most 32. */
export const ALIAS = /^[a-z0-9][a-z0-9-]{0,31}$/;

/**
 * The machines that report their Codex accounts, this one first, then by
 * name.
 * @param {Record<string, any>} machines api/quota's machines
 * @param {string} own this machine's host
 */
export function hostOrder(machines, own) {
  return Object.keys(machines ?? {})
    .filter((h) => machines[h]?.codex)
    .sort((a, b) => (a === own ? -1 : b === own ? 1 : a.localeCompare(b)));
}

/** A cell is signed in when its machine stores a usable login for the account. */
export const signedIn = (cell) => !!cell && !cell.problem;

/**
 * One row per account, with a cell per machine (null where that machine
 * does not store it). extra are names added in the dialog and signed in
 * nowhere yet. mixed: two machines hold different ChatGPT accounts under
 * the name, which a sign-in with the wrong browser account causes.
 * @param {Record<string, any>} machines
 * @param {string[]} hosts
 * @param {string[]} extra
 */
export function accountRows(machines, hosts, extra = []) {
  const rows = new Map();
  const row = (alias) => {
    if (!rows.has(alias)) rows.set(alias, { alias, email: '', plan: '', cells: {}, mixed: false });
    return rows.get(alias);
  };
  for (const host of hosts) {
    for (const acc of machines?.[host]?.codex?.accounts ?? []) {
      const r = row(acc.alias);
      r.cells[host] = acc;
      if (!signedIn(acc)) continue;
      if (r.email && acc.email && r.email !== acc.email) r.mixed = true;
      r.email ||= acc.email ?? '';
      r.plan ||= acc.plan ?? '';
    }
  }
  for (const alias of extra) row(alias);
  for (const r of rows.values()) for (const host of hosts) r.cells[host] ??= null;
  return [...rows.values()].sort((a, b) => a.alias.localeCompare(b.alias));
}

/**
 * The sign-ins still to make, one step per account: the ChatGPT account the
 * browser is signed in to decides which account a code signs in, so every
 * machine's code for one account is entered before the browser moves to the
 * next account. A machine in fed gets its logins from the hub and needs none.
 * @returns {{alias: string, email: string, hosts: string[]}[]}
 */
export function loginSteps(rows, hosts, fed = []) {
  return rows
    .map((r) => ({ alias: r.alias, email: r.email, hosts: hosts.filter((h) => !fed.includes(h) && !signedIn(r.cells[h])) }))
    .filter((s) => s.hosts.length > 0);
}

/**
 * A cell in words, and its kind for the styling: none (not signed in),
 * problem, active, out, ready or unknown.
 * @param {any} cell a CodexAccount, or null
 * @param {any} rotation the machine's rotation state
 * @param {number} now milliseconds
 */
export function cellState(cell, rotation = null, now = Date.now()) {
  if (!cell) return { kind: 'none', text: 'not signed in' };
  if (cell.problem) return { kind: 'problem', text: `sign in again (${cell.problem})` };
  const spent = (rotation?.spent?.[cell.alias] ?? 0) * 1000;
  const why = rotation?.why?.[cell.alias] ?? '';
  let quota = availableText(cell.quota, now) || 'quota not read yet';
  // Past the share kept for the user's own chats: agents leave it, the user still has quota.
  if (cell.quota?.reserve) quota = quota.replace('quota back', 'reserve reached; agents back').replace('quota used up', 'reserve reached');
  let kind = cell.quota?.verdict === 'usable' ? 'ready' : cell.quota?.verdict === 'blocked' ? 'out' : 'unknown';
  if (why === 'sign in again' && spent > now) {
    kind = 'problem';
    quota = 'its login failed: sign in again';
  } else if (spent > now && kind !== 'out') {
    kind = 'out';
    quota = availableText({ verdict: 'blocked', available_at: spent / 1000 }, now).replace('quota back', 'ran out; tried again');
  }
  if (cell.active) return { kind: kind === 'ready' || kind === 'unknown' ? 'active' : kind, text: `in use · ${quota}` };
  return { kind, text: quota };
}

/**
 * The machines codex.push can name: every one but the hub, and the ones it
 * names already, in touch or not.
 * @param {string[]} hosts
 * @param {string} hub
 * @param {string} value the setting
 */
export function pushTargets(hosts, hub, value) {
  if (!hub) return { all: [], on: [] };
  const on = !value || value === 'off' ? [] : value.split(',').map((h) => h.trim()).filter(Boolean);
  return { all: [...new Set([...hosts, ...on])].filter((h) => h !== hub).sort(), on };
}

/**
 * What to say of a login that comes from the hub, or that the hub keeps for
 * others: where from and until when, and what is wrong with it.
 * @param {string} alias
 * @param {any} cell a CodexAccount, or null
 * @param {any} push the machine's push state
 * @param {number} now milliseconds
 */
export function pushNote(alias, cell, push, now = Date.now()) {
  const bad = push?.problems?.[alias] ?? '';
  if (!cell?.pushed) return { text: '', bad };
  const ends = Date.parse(cell.ends ?? '');
  const from = push?.from ? `from ${push.from}` : 'from another machine';
  if (!(ends > now)) return { text: '', bad: bad || `its login ${from} has ended` };
  const day = new Date(ends).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
  return { text: `login ${from}, good until ${day}`, bad };
}

/** What a new account name lacks, or '' when it can be added. */
export function aliasProblem(alias, rows) {
  if (!alias) return 'Type a short name for the account';
  if (!ALIAS.test(alias)) return 'Lower-case letters, digits and hyphens, at most 32, starting with a letter or digit';
  if (rows.some((r) => r.alias === alias)) return `There is an account ${alias} already`;
  return '';
}
