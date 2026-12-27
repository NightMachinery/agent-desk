// n and N's history (and the Next and Previous buttons'), like a browser's
// back and forward. n records the item it leaves on `back`, and so does the
// page when it moves on by itself after an answer or a message (moveOn in
// Detail); N pops `back` and records the item it leaves on `ahead`, for n
// to go forward again, read or not, as a browser's Forward does. A link
// followed (linkback.js) is a step too: N returns to the place it was
// clicked in, an item or a page. Opening from the list is a new start: the
// trail ahead is forgotten. Steps to items the
// list no longer shows are skipped, except the items the page moved on
// from: the toast's Back returns to those, so N does too, even after the
// item has left the list (an answered question leaves Needs you).

/** A place a link was followed from: the item shown ('' for a page or a
 * node), its URL, and where the link stood. Or, on `ahead`, where the link
 * led, with that place as `from`.
 * @typedef {{ id: string, url: string, href?: string, nth?: number, at?: number, top?: number, from?: Place }} Place */

/** Display ids or places, most recent last.
 * @type {(string | Place)[]} */
export const back = [];
/** @type {(string | Place)[]} */
export const ahead = [];
const LIMIT = 100;
/** Items the page moved on from, and both ends of a link: N returns to them even when unlisted. */
const left = new Set();
/** Where the last n or N step landed: `ahead` holds only from there. */
let landed = '';

const url = () => globalThis.location?.hash || '#/';
/** What tells where one is: the item, else the page's URL. */
const spot = (here) => here || url();
/** The item a step shows, '' for a page. */
export const idOf = (/** @type {string | Place} */ step) => (typeof step === 'string' ? step : step.id);
const isHere = (step, here) => (typeof step === 'string' ? step === here : step.url === url() || (!!step.id && step.id === here));
const may = (step, ok) => typeof step !== 'string' || left.has(step) || ok(step);

/** An n or N step arrived there. */
export function stepped(/** @type {string | Place} */ step) {
  landed = typeof step === 'string' ? step : step.id || step.url;
}

function keep(id) {
  if (!id) return;
  left.delete(id);
  left.add(id);
  if (left.size > LIMIT) left.delete(left.values().next().value);
}

/** A link in place was followed, to the item to ('' for a page). */
export function followed(/** @type {Place} */ place, to) {
  push(back, place);
  ahead.length = 0;
  keep(place.id);
  keep(to);
}

/** Records the step from here (an item, or '') that n (forward) or N takes
 * to step: a link's two ends stay together, so going back and forth along
 * it ends where it was clicked every time. */
export function leave(here, step, forward) {
  if (typeof step === 'string') push(forward ? back : ahead, here);
  else if (forward) push(back, step.from ?? here);
  else push(ahead, { id: here, url: url(), from: step });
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
  keep(id);
}

/** Pops stack down to the first step that may be taken from here: not
 * here itself, and a place, ok(id), or an item the page moved on from.
 * '' for none. */
export function popStep(stack, here, ok) {
  while (stack.length) {
    const step = stack.pop();
    if (step && !isHere(step, here) && may(step, ok)) return step;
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
  if (spot(here) !== landed) ahead.length = 0;
  return popStep(ahead, here, listed) || autoNext(here);
}

/** Where nextStep would go, without taking the step: for fetching ahead. */
export function peekNext(here, listed, autoNext) {
  if (spot(here) === landed) {
    const step = ahead.findLast((x) => x && !isHere(x, here) && may(x, listed));
    if (step) return step;
  }
  return autoNext(here);
}

/** Where N and Previous go from here: back along the steps taken, read or
 * not (listed, or an item the page moved on from), else the item before
 * here in the list (order). '' for none. */
export function prevStep(here, listed, order) {
  const step = popStep(back, here, listed);
  if (step) return step;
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
