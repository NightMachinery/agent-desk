// What on the page can be copied, in one place: a click on inline code
// copies it (components/Markdown.svelte), and `y f` puts a letter on
// everything here (keymap.js).
import { copy } from './format.js';
import { toast } from './toast.svelte.js';

/** All of it. A button that copies carries data-copy, and pressing it is
 * how it copies. Code in a link counts as the link. */
export const COPYABLE = [
  '[data-item], [data-event]', // an event: its id and text
  '[data-copy], [data-copy-path]',
  '.md pre',
  '.md code:not(pre code, a code)',
  '.md a[href]:not(.att-inline, [data-copy-path])',
].join(', ');

/** The inline code a click on target copies, or null. A link, a button and
 * an answer option keep their own click. */
export function codeToCopy(target) {
  const code = target?.closest?.('.md code');
  return code && !code.closest('pre, a, button, summary, label, [role="button"]') ? code : null;
}

const clip = (s) => (s.length > 60 ? `${s.slice(0, 59)}…` : s);

/** Marks el as copied for a moment. */
function flash(el) {
  el.classList.add('copied');
  setTimeout(() => el.classList.remove('copied'), 900);
}

/** Copies text and says so, showing what was copied; el flashes. */
export async function copyShown(el, text, what = clip(text)) {
  if (!(await copy(text))) return toast('Could not copy: select the text instead.', 'error');
  flash(el);
  toast(`Copied ${what}`, 'ok', 2500, null, 'copied');
}

/** Copies el, any COPYABLE but an event. */
export function copyElement(el) {
  if ('copy' in el.dataset || 'copyPath' in el.dataset) return el.click();
  if (el.matches('pre')) return copyShown(el, el.textContent, 'the code block');
  // A link in the page (an item's id) copies as it reads, others their address.
  if (el.matches('a')) return copyShown(el, el.getAttribute('href').startsWith('#') ? el.textContent : el.href);
  return copyShown(el, el.textContent);
}
