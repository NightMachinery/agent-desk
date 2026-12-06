// Which uncaught errors the page reports (main.js): its own bugs, not the
// browser's noise or an extension's.

/** The error to report, or null to stay quiet.
 * @param {unknown} err @param {string} [file] where it was thrown, if known */
export function pageError(err, file = '') {
  if (err == null) return null;
  const e = err instanceof Error ? err : new Error(String(err));
  if (e.name === 'AbortError' || e.name === 'TimeoutError') return null; // a request given up on purpose
  if (/ResizeObserver loop/.test(e.message)) return null; // harmless, and Chrome's
  if (file && !/^https?:/.test(file)) return null; // an extension's script
  if (/** @type {any} */ (e).request) return null; // an API failure, reported where it happened
  return e;
}
