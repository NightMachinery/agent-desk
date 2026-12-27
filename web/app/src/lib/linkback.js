// A link followed in the detail pane (or in the node panel a phone shows in
// the list) is a step in N's history (steps.js): N returns to the view it
// was clicked in, scrolled to the link, with the link focused. The list's
// rows and the sidebar are not such links: they choose what to look at.
import { followed } from './steps.js';
import { route } from './route.svelte.js';

const FROM = '[data-pane="detail"], .phone-node';
const visible = (el) => el.getClientRects().length > 0;
const alike = (box, href) => [...box.querySelectorAll('a[href]')].filter((a) => a.getAttribute('href') === href && visible(a));

/** The nearest ancestor that scrolls, else the page. */
function scroller(el) {
  for (let p = el; p && p !== document.body; p = p.parentElement)
    if (/auto|scroll/.test(getComputedStyle(p).overflowY) && p.scrollHeight > p.clientHeight) return p;
  return document.scrollingElement ?? document.documentElement;
}

/** The item a hash opens, '' for a place or a page. */
const itemOf = (hash) => (hash.startsWith('#/i/') ? decodeURIComponent(hash.slice(4).split('?')[0]) : (new URLSearchParams(hash.split('?')[1] ?? '').get('item') ?? ''));

/** Records a plain click on a link inside the dashboard. */
export function noteLink(/** @type {MouseEvent} */ e) {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = e.target instanceof Element ? e.target.closest('a[href^="#/"]') : null;
  const box = a?.closest(FROM);
  if (!a || !box || a.getAttribute('target') === '_blank') return;
  const href = a.getAttribute('href') ?? '';
  const to = itemOf(href);
  // The same item with another list beside it is not a step away from it.
  const url = location.hash || '#/';
  if (href === url || (to && to === route.item)) return;
  followed({ id: route.item, url, href, nth: alike(box, href).indexOf(a), at: a.getBoundingClientRect().top, top: scroller(a).scrollTop }, to);
}

/** Puts a place N returned to as it was when its link was clicked. What it
 * shows arrives in pieces, so it is held until it settles or the user moves. */
export function restorePlace(place) {
  const until = Date.now() + 4000;
  let last = '';
  let still = 0;
  const stop = new AbortController();
  for (const type of ['wheel', 'touchstart', 'keydown', 'pointerdown'])
    window.addEventListener(type, () => stop.abort(), { capture: true, passive: true, signal: stop.signal });
  const step = () => {
    if (stop.signal.aborted) return;
    if (location.hash !== place.url) return stop.abort();
    const box = [...document.querySelectorAll(FROM)].find(visible);
    const same = box ? alike(box, place.href) : [];
    const a = same[place.nth] ?? same[0];
    const s = scroller(a ?? box);
    if (a) {
      s.scrollTop += a.getBoundingClientRect().top - place.at;
      if (document.activeElement !== a) /** @type {HTMLElement} */ (a).focus({ preventScroll: true });
    } else if (box) s.scrollTop = place.top;
    const now = `${s.scrollTop} ${s.scrollHeight}`;
    still = a && now === last ? still + 1 : 0;
    last = now;
    if (still < 5 && Date.now() < until) setTimeout(step, 80);
    else stop.abort();
  };
  setTimeout(step, 0);
}
