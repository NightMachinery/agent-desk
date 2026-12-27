// "@@" in a text box lists the agents and puts the id of the one picked in
// its place, as YPaseo's composer does (the pure part; the list itself is
// components/AgentMention.svelte, and its rows are GET api/agents).
import { matcher } from './mx.js';

const TRIGGER = '@@';

/** @typedef {{start: number, end: number, query: string}} Mention */
/** @typedef {{id: string, title?: string, workspace?: string, project?: string, folder?: string,
 *   provider?: string, model?: string, host?: string, status?: string, at: string, nodes?: string[]}} Agent */

// What follows "@@" may hold spaces, so several words narrow the list; "@@ "
// is none, which leaves a diff's "@@ -1,3 +1,4 @@" alone.
/** The "@@…" the caret is at the end of, or null; start is where it starts,
 * end the caret.
 * @returns {Mention | null} */
export function findMention(text, caret) {
  const end = Math.max(0, Math.min(caret, text.length));
  const line = text.slice(text.slice(0, end).lastIndexOf('\n') + 1, end);
  const at = line.lastIndexOf(TRIGGER);
  if (at < 0 || (at > 0 && /[\w@+]/.test(line[at - 1]))) return null;
  const query = line.slice(at + TRIGGER.length);
  return /^[\s@]/.test(query) ? null : { start: end - query.length - TRIGGER.length, end, query };
}

/** What replaces the mention: the id, and a space unless one or a
 * punctuation mark follows. */
export function insertion(text, mention, id) {
  return /^[\s.,;:!?)\]}]/.test(text.slice(mention.end)) ? id : id + ' ';
}

/** An agent's name in the list. */
export const agentLabel = (a) => a.title || a.workspace || a.nodes?.[0] || a.id;

/** The agents matching query: those named by it (title, workspace, desk
 * node, id, provider, model, machine) before those only their project or
 * folder matches, each in the order given (the most recently active first).
 * The agent written to (current) is never first.
 * @param {Agent[]} agents
 * @param {(a: Agent) => boolean} [current]
 * @returns {Agent[]} */
export function pickAgents(agents, query, current = () => false) {
  const matches = matcher(query);
  const names = (a) => [a.title, a.workspace, ...(a.nodes ?? []), a.id, a.provider, a.model, a.host].filter(Boolean).join(' ');
  const named = agents.filter((a) => matches(names(a), agentLabel(a)));
  const found = new Set(named);
  const placed = agents.filter((a) => !found.has(a) && matches(`${names(a)} ${a.project ?? ''} ${a.folder ?? ''}`, agentLabel(a)));
  const out = [...named, ...placed];
  if (out.length > 1 && current(out[0])) out.splice(0, 2, out[1], out[0]);
  return out;
}

/** The nodes shown under an agent: those the words match first, and never
 * the one that is its label. */
export function nodesShown(a, query) {
  const nodes = (a.nodes ?? []).filter((n) => n !== agentLabel(a));
  if (!query.trim()) return nodes;
  const matches = matcher(query);
  const typed = nodes.filter((n) => matches(n, n));
  return [...typed, ...nodes.filter((n) => !typed.includes(n))];
}

/** The project's name, unless the row says it already. */
export function projectShown(a) {
  const name = a.project || (a.folder ?? '').split('/').filter(Boolean).at(-1) || '';
  return [a.title, a.workspace].some((t) => t?.toLowerCase().includes(name.toLowerCase())) ? '' : name;
}
