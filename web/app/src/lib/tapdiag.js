// Tap diagnostics: a record of the presses on the page and what came of them,
// to find a press that seems lost on a phone (the Answer button). Every
// pointer down, up and cancel and every click is kept with the element it
// hit and the one under the finger at release (a layout that moved between
// the two shows there), whether that was disabled, the focused element, and
// the visible height (the on-screen keyboard). Send paths add what they did
// with a press (diag('send', ...)). Batches go to the desk (POST api/diag,
// internal/cli/diag.go) every minute and when the page is hidden. No typed
// text is kept: a field is named by its tag and id only.

const MAX = 600;
const FLUSH_AT = 150;
const buf = [];

/** Notes an event of the page's own (a send attempt and its outcome). */
export function diag(type, data = {}) {
  buf.push({ t: Date.now(), type, ...data });
  if (buf.length > MAX) buf.shift();
  if (buf.length >= FLUSH_AT) void flush();
}

/** A short name for an element: tag, data-cmd, id, first class, and a
 * button's label (never a field's contents). */
export function describe(el) {
  if (!el || typeof el !== 'object' || !el.tagName) return '';
  const tag = el.tagName.toLowerCase();
  let s = tag;
  const cmd = el.getAttribute?.('data-cmd');
  if (cmd) s += `[${cmd}]`;
  if (el.id) s += `#${el.id}`;
  const cls = typeof el.className === 'string' ? el.className.split(/\s+/).find((c) => c && !c.startsWith('svelte-')) : '';
  if (cls) s += `.${cls}`;
  if (tag === 'button' || tag === 'a') {
    const label = (el.getAttribute('aria-label') || el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 30);
    if (label) s += ` "${label}"`;
  }
  if (el.disabled) s += ' (disabled)';
  return s;
}

/** The control a press is about: the nearest button, link or field. */
const control = (el) => el?.closest?.('button, a, label, input, textarea, select, [role="button"]') ?? el;

let build = () => '';

/** Starts recording; getBuild names the page's build for each batch. */
export function startTapDiag(getBuild = () => '') {
  if (typeof window !== 'object') return;
  build = getBuild;
  const vv = window.visualViewport;
  const height = () => Math.round(vv?.height ?? window.innerHeight);
  const press = (ev) => {
    const hit = control(ev.target);
    const rec = { el: describe(hit), x: Math.round(ev.clientX), y: Math.round(ev.clientY), vh: height(), focus: describe(control(document.activeElement)) };
    if (ev.pointerType) rec.pt = ev.pointerType;
    if (ev.type === 'pointerup' || ev.type === 'click') {
      const under = control(document.elementFromPoint(ev.clientX, ev.clientY));
      if (under !== hit) rec.under = describe(under);
    }
    if (ev.type === 'click' && !ev.isTrusted) rec.synthetic = true;
    diag(ev.type, rec);
  };
  for (const t of ['pointerdown', 'pointerup', 'pointercancel', 'click']) window.addEventListener(t, press, { capture: true, passive: true });
  vv?.addEventListener('resize', () => diag('viewport', { vh: height() }));
  setInterval(() => void flush(), 60_000);
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && void flush());
}

async function flush() {
  if (!buf.length) return;
  const events = buf.splice(0);
  try {
    await fetch('./api/diag', {
      method: 'POST',
      keepalive: true,
      headers: { 'Content-Type': 'application/json', 'X-Agent-Desk': '1' },
      body: JSON.stringify({ build: build(), ua: navigator.userAgent, page: location.hash, events }),
    });
  } catch {
    // Offline: this batch is lost, which a diagnostic can afford.
  }
}
