// n and N's history, like a browser's back and forward. n records the item
// it leaves on `back`, and so does the page when it moves on by itself after
// an answer or a message (moveOn in Detail); N pops `back` and records the
// item it leaves on `ahead`, for n to go forward again. Steps to items the
// list no longer shows are skipped, except the items the page moved on
// from: the toast's Back returns to those, so N does too, even after the
// item has left the list (an answered question leaves Needs you).

/** Display ids, most recent last. */
export const back = [];
export const ahead = [];
const LIMIT = 100;
/** Items the page moved on from: N returns to them even when unlisted. */
const left = new Set();

export function push(stack, id) {
  if (!id) return;
  stack.push(id);
  if (stack.length > LIMIT) stack.shift();
}

/** The page moved on from id by itself. A new step forward, as a link
 * followed in a browser is: what N had retraced is forgotten. */
export function movedOnFrom(id) {
  if (!id) return;
  push(back, id);
  ahead.length = 0;
  left.delete(id);
  left.add(id);
  if (left.size > LIMIT) left.delete(left.values().next().value);
}

/** Pops stack down to the first step that may be taken from here: not
 * here itself, and listed or an item the page moved on from. '' for none. */
export function popStep(stack, here, listed) {
  while (stack.length) {
    const id = stack.pop();
    if (id && id !== here && (left.has(id) || listed(id))) return id;
  }
  return '';
}

/** For tests. */
export function resetSteps() {
  back.length = 0;
  ahead.length = 0;
  left.clear();
}
