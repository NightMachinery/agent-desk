// n and N's history (and the Next and Previous buttons'), like a browser's
// back and forward. n records the item it leaves on `back`, and so does the
// page when it moves on by itself after an answer or a message (moveOn in
// Detail); N pops `back` and records the item it leaves on `ahead`, for n
// to go forward again, read or not, as a browser's Forward does. Opening
// any other way (the list, a link) is a new step: the trail ahead is
// forgotten. Steps to items the
// list no longer shows are skipped, except the items the page moved on
// from: the toast's Back returns to those, so N does too, even after the
// item has left the list (an answered question leaves Needs you).

/** Display ids, most recent last. */
export const back = [];
export const ahead = [];
const LIMIT = 100;
/** Items the page moved on from: N returns to them even when unlisted. */
const left = new Set();
/** Where the last n or N step landed: `ahead` holds only from there. */
let landed = '';

/** An n or N step arrived at id. */
export function stepped(id) {
  landed = id;
}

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

/** Where n and Next go from here: forward along the steps N retraced,
 * read or not (listed, or an item the page moved on from), so Next after
 * Previous returns to the item Previous left. With none to retrace,
 * auto-navigation's next (autoNext), which never shows an item already
 * read. Off the trail N left (here is not where the last step landed),
 * the trail is forgotten. '' for none. */
export function nextStep(here, listed, autoNext) {
  if (here !== landed) ahead.length = 0;
  return popStep(ahead, here, listed) || autoNext(here);
}

/** Where nextStep would go, without taking the step: for fetching ahead. */
export function peekNext(here, listed, autoNext) {
  if (here === landed) {
    for (let i = ahead.length - 1; i >= 0; i--) {
      const id = ahead[i];
      if (id && id !== here && (left.has(id) || listed(id))) return id;
    }
  }
  return autoNext(here);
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
  landed = '';
}
