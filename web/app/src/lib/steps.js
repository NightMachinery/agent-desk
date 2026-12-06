// n and N's history (and the Next and Previous buttons'), like a browser's
// back and forward. n records the item it leaves on `back`, and so does the
// page when it moves on by itself after an answer or a message (moveOn in
// Detail); N pops `back` and records the item it leaves on `ahead`, for n
// to go forward again, to those still open. Steps to items the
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
 * here itself, and ok(id) or (unless strict) an item the page moved on
 * from. '' for none. */
export function popStep(stack, here, ok, strict = false) {
  while (stack.length) {
    const id = stack.pop();
    if (id && id !== here && ((!strict && left.has(id)) || ok(id))) return id;
  }
  return '';
}

/** Where n and Next go from here: forward along the steps N retraced, but
 * only to an item still open (open: unread or an open question, and not
 * pinned), else auto-navigation's next (autoNext). Next never shows an
 * item already read: one read on the way back is skipped. '' for none. */
export function nextStep(here, open, autoNext) {
  return popStep(ahead, here, open, true) || autoNext(here);
}

/** Where N and Previous go from here: back along the steps taken, read or
 * not (listed, or an item the page moved on from), else the item before
 * here in the list (order). '' for none. */
export function prevStep(here, listed, order) {
  const id = popStep(back, here, listed);
  if (id) return id;
  const i = order.indexOf(here);
  return i > 0 ? order[i - 1] : '';
}

/** For tests. */
export function resetSteps() {
  back.length = 0;
  ahead.length = 0;
  left.clear();
}
