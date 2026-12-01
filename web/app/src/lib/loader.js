// One kind of load (the list, the open item) that never throws away the
// answer for what is on screen. Asked again for the same key while a request
// is on its way, it does not start another: it marks the load dirty and asks
// once more after the answer lands, with the latest arguments. So a desk that
// changes faster than one round trip still gets an answer shown after every
// round trip, where restarting on each change showed none. Asked for another
// key, it aborts the request for the old one.

/**
 * @template A, R
 * @param {{
 *   fetch: (args: A, signal: AbortSignal) => Promise<R>,
 *   done: (key: string, res: R, args: A) => boolean | void,
 *   fail?: (key: string, err: any, args: A) => void,
 * }} o done returns false to ask again (the answer is no longer enough).
 */
export function loader(o) {
  /** @type {null | {key: string, args: A, next: A, ctrl: AbortController, dirty: boolean}} */
  let cur = null;
  function run(key, args) {
    const mine = { key, args, next: args, ctrl: new AbortController(), dirty: false };
    cur = mine;
    o.fetch(args, mine.ctrl.signal)
      .then(
        (res) => {
          if (cur === mine && o.done(key, res, args) === false) mine.dirty = true;
        },
        (err) => {
          if (cur === mine) o.fail?.(key, err, args);
        },
      )
      .finally(() => {
        if (cur !== mine) return;
        cur = null;
        if (mine.dirty) run(key, mine.next);
      });
  }
  return {
    /** Load key with args, or fold this ask into the load on its way. */
    ask(/** @type {string} */ key, /** @type {A} */ args) {
      if (cur && cur.key === key) {
        cur.dirty = true;
        cur.next = args;
        return;
      }
      cur?.ctrl.abort();
      run(key, args);
    },
    /** Drops the load on its way, if any. */
    cancel() {
      cur?.ctrl.abort();
      cur = null;
    },
    /** The key being loaded, or null. */
    get busy() {
      return cur ? cur.key : null;
    },
  };
}
