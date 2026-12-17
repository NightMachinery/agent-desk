// Rows about to leave the list (marked read in bulk) fold away first, so
// the list closes up smoothly instead of jumping. A group whose rows all
// leave folds its heading with them; rows under [data-stays] are left.
// Resolves when the fold is done; call the returned undo if the rows stay
// after all (the request failed).

const FOLD_MS = 200;


/** The elements to fold for these display ids: their rows, and the heading
 * and box of any group they empty. */
export function foldTargets(root, ids) {
  const want = new Set(ids);
  const rows = new Set();
  for (const a of root.querySelectorAll('[data-item]')) {
    // Pinned rows stay listed when read.
    if (want.has(a.dataset.item) && !a.closest('[data-stays]')) rows.add(a.closest('.wrap') || a);
  }
  const out = [...rows];
  for (const box of new Set(out.map((r) => r.parentElement))) {
    if (!box?.classList.contains('rows')) continue;
    const all = [...box.children].every((c) => rows.has(c));
    if (!all) continue;
    out.push(box);
    if (box.previousElementSibling?.classList.contains('group-line')) out.push(box.previousElementSibling);
  }
  return out;
}

/**
 * animate false (Settings, Animations off): nothing folds, the rows just leave.
 * @param {string[]} ids
 * @param {boolean} [animate]
 * @param {ParentNode | null} [root]
 */
export async function foldAway(ids, animate = true, root = typeof document === 'object' ? document : null) {
  if (!root || !animate) return () => {};
  const els = foldTargets(root, ids).filter((el) => typeof el.animate === 'function');
  const runs = els.map((el) => {
    const h = el.getBoundingClientRect().height;
    el.style.overflow = 'hidden';
    return el.animate(
      [
        { height: `${h}px`, opacity: 1 },
        { height: '0px', opacity: 0, marginTop: '0px', marginBottom: '0px', paddingTop: '0px', paddingBottom: '0px' },
      ],
      { duration: FOLD_MS, easing: 'ease-in', fill: 'forwards' },
    );
  });
  await Promise.all(runs.map((r) => r.finished.catch(() => {})));
  return () => {
    for (const r of runs) r.cancel();
    for (const el of els) el.style.overflow = '';
  };
}
