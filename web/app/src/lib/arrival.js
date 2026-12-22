// Auto arrivals: an item auto-navigation picked (the page moving on by
// itself after an answer, a dismissal or a message, or n and N) is not read
// just by being shown. It is read once the user acts: leaves it for another
// item or the list (n onward included), or answers or messages from it.
// Back or Undo on the move-on toast, or N back from an item the page moved
// to by itself, cancels the arrival, leaving the item unread. An item you
// stepped to yourself (n, N, Next, Previous) you chose to see: leaving it
// either way reads it, so Next never shows it again (stepped).
//
// pending: the open arrival is one opening would have read (not a question,
// which reading would dismiss, and still unread). Only then does settling
// mark it read. event: its full id, set with pending, for keeping its row.
//
// An item is read by its page (Detail), which first has to load. glimpse is
// the open item until then, when opening it will read it (readsOnOpen, told
// from its row): leaving it sooner, as J J J pressed fast does, reads it all
// the same.

export const arrival = { id: '', pending: false, event: '', stepped: false };
let glimpse = { id: '', event: '' };

/** Whether opening a list row's item reads it, as its page would decide
 * (Detail): not a question, a deferred item, one with a draft, or a
 * deliverable with something to open. When a deliverable's text may hold a
 * link, no: only its page can tell for sure.
 * @param {any} row */
export function readsOnOpen(row) {
  const e = row?.event;
  if (!e || !row.unread || row.deferred || row.draft || e.kind === 'ask') return false;
  return e.kind !== 'deliverable' || !(e.meta?.url || row.attachments || /:\/\/|www\.|mailto:/i.test(e.body ?? ''));
}

/** The item id was opened; event is its full id if opening it reads it, else ''. */
export function opened(id, event) {
  glimpse = event ? { id, event } : { id: '', event: '' };
}

/** The page of id has it (or could not load it), and decides from here on. */
export function pageHas(id) {
  if (glimpse.id === id) opened('', '');
}

// The app sets the request (App.svelte); this module stays free of the API
// so node tests can load it.
let send = async (/** @type {string} */ _id) => {};
let after = () => {};
let held = (/** @type {string} */ _id) => false;
let keep = (/** @type {string} */ _event, /** @type {string} */ _id) => {};

/**
 * poster(id) marks id read; onRead runs once it has; kept(id) says a draft
 * keeps it unread; hold(event, id) keeps its row listed, from before the
 * read is sent (linger.svelte.js).
 */
export function arrivalHooks({ poster, onRead, kept, hold } = {}) {
  if (poster) send = poster;
  if (onRead) after = onRead;
  if (kept) held = kept;
  if (hold) keep = hold;
}

/** The page is about to move to id by itself. */
export function arrivedAuto(id) {
  arrival.id = id || '';
  arrival.pending = false;
  arrival.event = '';
  arrival.stepped = false;
}

export const isAutoArrival = (id) => !!id && arrival.id === id;

/** Back, Undo, or an explicit read/unread: forget it without reading. */
export function cancelArrival(id = arrival.id) {
  pageHas(id);
  if (arrival.id === id) arrivedAuto('');
}

/** The user acted on id or moved on from it: read it if opening would have. */
export function settleArrival(id) {
  const early = !!id && glimpse.id === id;
  if (!early && !isAutoArrival(id)) return;
  const pending = early || arrival.pending;
  const event = early ? glimpse.event : arrival.event;
  pageHas(id);
  if (isAutoArrival(id)) arrivedAuto('');
  if (!pending || held(id)) return;
  if (event) keep(event, id);
  send(id).then(() => after(), () => {});
}

/** n (forward) or N is about to open id from here: n reads an arrival it
 * leaves, as moving on does, and so does N from one stepped to; N from one
 * the page moved to leaves it unread, as Back does. Either way id is a
 * stepped arrival itself. Settled before id is set: there is one arrival. */
export function stepArrival(here, id, forward) {
  if (forward || (isAutoArrival(here) && arrival.stepped)) settleArrival(here);
  else if (isAutoArrival(here)) cancelArrival(here);
  arrivedAuto(id);
  arrival.stepped = !!id;
}

/** The open item changed from prev to cur. */
export function routeMoved(prev, cur) {
  if (prev && prev !== cur) settleArrival(prev);
}
