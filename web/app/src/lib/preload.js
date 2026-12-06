// Preloading the item Next or Previous would open (w-d4rn): on a phone over
// the tailnet, opening an item waits a round trip for api/item. Once an item
// is shown, the pages Next and Previous would go to are fetched ahead, so
// either draws at once from here, and the usual load then revalidates it.
//
// Bounded: only the items asked for in the latest want() are kept or
// fetched; a fetch for one no longer wanted is aborted. Fetching an item
// reads nothing and counts no view (api/item has no side effects; the item
// page counts its views and reads on showing).

/**
 * @template R
 * @param {(id: string, signal: AbortSignal, had?: R) => Promise<R>} fetch
 *   had: the copy kept, if any; an answer {same: true} keeps it.
 */
export function preloader(fetch) {
  /** @type {Map<string, R>} */
  const cached = new Map();
  /** @type {Map<string, AbortController>} */
  const flying = new Map();

  function load(id) {
    const ctrl = new AbortController();
    const had = cached.get(id);
    flying.set(id, ctrl);
    fetch(id, ctrl.signal, had).then(
      (res) => {
        if (flying.get(id) !== ctrl) return;
        flying.delete(id);
        cached.set(id, /** @type {any} */ (res)?.same && had ? had : res);
      },
      () => {
        if (flying.get(id) === ctrl) flying.delete(id);
      },
    );
  }

  return {
    /** Keeps ids (the next and previous items) loaded and drops the rest.
     * fresh: the desk changed since they were fetched; fetch them again. */
    want(/** @type {string[]} */ ids, fresh = false) {
      const keep = new Set(ids.filter(Boolean));
      for (const [id, ctrl] of flying) if (!keep.has(id)) (ctrl.abort(), flying.delete(id));
      for (const id of cached.keys()) if (!keep.has(id)) cached.delete(id);
      for (const id of keep) {
        if (flying.has(id)) {
          if (!fresh) continue;
          flying.get(id).abort();
        } else if (cached.has(id) && !fresh) continue;
        load(id);
      }
    },
    /** The preloaded item id, or undefined. */
    take(/** @type {string} */ id) {
      return cached.get(id);
    },
    /** For tests: what is kept and on its way. */
    get state() {
      return { cached: [...cached.keys()], flying: [...flying.keys()] };
    },
  };
}
