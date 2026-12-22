// Where a divider dragged to x leaves the pane on its left. The pane follows
// the pointer between its limits, holds at its minimum a little further in,
// then snaps shut to its rail; dragged back out it snaps open again. Close to
// its default width it settles on it. Pure, so it is tested without a page.

/** How close to the default width a drag settles on it. */
export const MAGNET = 8;
/** How much further out than it shut a pane opens again, so a hand resting on
 * the line does not flicker it. */
export const SLACK = 12;

/** x: the divider's distance from the pane's left edge. shut: whether the
 * pane is hidden now. Returns whether it hides and, if not, its width.
 * @param {number} x
 * @param {{ min: number, max: number, def: number, shut: boolean }} pane */
export function snapPane(x, { min, max, def, shut }) {
  if (x < min / 2 + (shut ? SLACK : 0)) return { hide: true, width: 0 };
  const top = Math.max(min, max);
  const width = Math.min(top, Math.max(min, x));
  return { hide: false, width: Math.abs(width - def) <= MAGNET && def >= min && def <= top ? def : width };
}
