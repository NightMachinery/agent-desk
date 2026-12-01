// fzf's extended search in --exact mode, for the pickers that keep their own
// order (SPC RET's places, the New task form's recipient). It follows fzf's
// parseTerms (src/pattern.go):
// - terms are separated by whitespace ("\ " is a literal space); every term
//   must match, in any order;
// - a term matches as a substring, ignoring case unless it has an upper-case
//   letter (smart case, per term);
// - ^term matches at the start, term$ at the end, ^term$ the whole text;
// - !term must not match (!^term, !term$ too);
// - 'term matches fuzzily (its letters in order), as fzf flips it in
//   --exact mode;
// - a lone | between terms makes them alternatives: "a | b c" is (a or b)
//   and c.
// Matching only filters: the matches keep the order they were given in.

/** @typedef {{type: 'exact' | 'prefix' | 'suffix' | 'equal' | 'fuzzy', inverse: boolean, text: string, caseSensitive: boolean}} Term */

/** The query as fzf reads it: a list of sets, every set must match, and a
 * set matches when any of its terms does.
 * @returns {Term[][]} */
export function parse(query) {
  const tokens = query.replace(/\\ /g, '\0').split(/\s+/).filter(Boolean);
  const sets = [];
  let set = [];
  let next = false; // the next term starts a new set
  let afterBar = false;
  for (const token of tokens) {
    let text = token.replace(/\0/g, ' ');
    const lower = text.toLowerCase();
    const caseSensitive = text !== lower;
    if (!caseSensitive) text = lower;
    if (set.length && !afterBar && text === '|') {
      next = false;
      afterBar = true;
      continue;
    }
    afterBar = false;
    /** @type {Term['type']} */
    let type = 'exact';
    let inverse = false;
    if (text.startsWith('!')) {
      inverse = true;
      text = text.slice(1);
    }
    if (text !== '$' && text.endsWith('$')) {
      type = 'suffix';
      text = text.slice(0, -1);
    }
    if (text.startsWith("'")) {
      type = 'fuzzy';
      text = text.slice(1);
    } else if (text.startsWith('^')) {
      type = type === 'suffix' ? 'equal' : 'prefix';
      text = text.slice(1);
    }
    if (!text) continue;
    if (next) {
      sets.push(set);
      set = [];
    }
    set.push({ type, inverse, text, caseSensitive });
    next = true;
  }
  if (set.length) sets.push(set);
  return sets;
}

/** Whether the letters of needle appear in hay in order. */
function fuzzy(hay, needle) {
  let i = 0;
  for (const ch of hay) if (ch === needle[i] && ++i === needle.length) return true;
  return false;
}

/** Whether one term matches text (before its ! is applied). As in fzf, an
 * anchor ignores the whitespace at that end of the text. */
function found(term, text) {
  const hay = term.caseSensitive ? text : text.toLowerCase();
  const t = term.text;
  const head = /^\s/.test(t) ? hay : hay.trimStart();
  const tail = /\s$/.test(t) ? hay : hay.trimEnd();
  switch (term.type) {
    case 'prefix':
      return head.startsWith(t);
    case 'suffix':
      return tail.endsWith(t);
    case 'equal':
      return hay.trim() === t.trim();
    case 'fuzzy':
      return fuzzy(hay, t);
    default:
      return hay.includes(t);
  }
}

const matchesAll = (sets, text) => sets.every((set) => set.some((term) => found(term, text) !== term.inverse));

/** A test for query: (text) => whether it matches. */
export function matcher(query) {
  const sets = parse(query);
  return (text) => matchesAll(sets, text);
}

/** The items whose text (by default the label) matches query, in the order
 * given. */
export function exact(items, query, textOf = (it) => it.label) {
  const sets = parse(query);
  if (!sets.length) return items;
  return items.filter((it) => matchesAll(sets, String(textOf(it) ?? '')));
}
