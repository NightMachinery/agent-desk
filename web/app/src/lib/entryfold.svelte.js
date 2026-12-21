// Entries of a conversation the user folded to one line (Thread.svelte), by
// display id, kept per device in the browser (localStorage) so they stay
// folded after a reload. The list keeps the most recently folded first and
// forgets the oldest past MAX.
import { load, save, remember } from './recent.js';

export const KEY = 'agent-desk.folded-entries';
const MAX = 2000;

const folded = $state({ ids: load(KEY) });
let set = $derived(new Set(folded.ids));

export const isFolded = (id) => set.has(id);

/** Folds or unfolds the entries ids: open true unfolds, false folds,
 * undefined flips each. */
export function foldEntries(ids, open) {
  let list = folded.ids;
  for (const id of ids) {
    const shut = open === undefined ? !list.includes(id) : !open;
    list = shut ? remember(list, id, MAX) : list.filter((v) => v !== id);
  }
  if (list === folded.ids) return;
  folded.ids = list;
  save(KEY, list);
}

/** A first line to show for a folded entry: its title, else its text's
 * first line, with the commonest Markdown marks taken off. */
export function foldLine(title, body) {
  if (title) return title;
  const line = (body ?? '').split('\n').map((l) => l.trim()).find(Boolean) ?? '';
  return line.replace(/^(#+|>|[-*+]|\d+[.)])\s+/, '').replace(/[*_`]+/g, '').replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1');
}
