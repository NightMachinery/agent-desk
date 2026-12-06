// On a wide screen, toasts sit at the bottom, where the page keeps controls:
// Previous and Next, the docked message box, the list's selection bar.
// Those mark themselves with use:toastFloor, and App lifts the toasts
// above the ones they would cover (placeToasts). On a phone they dock at
// the top and push the page down instead (App.svelte), so this is unused.

/** @type {Set<HTMLElement>} */
const floors = new Set();

/** Svelte action: toasts never cover node.
 * @param {HTMLElement} node */
export function toastFloor(node) {
  floors.add(node);
  return { destroy: () => void floors.delete(node) };
}

/** The marked controls' boxes on screen, in viewport coordinates. */
export const floorRects = () => [...floors].map((el) => el.getBoundingClientRect()).filter((r) => r.width > 0 && r.height > 0);

/**
 * Where a stack of toasts h tall, spanning left..right, may end (its bottom,
 * in viewport coordinates) so it covers none of rects: from bottom, it climbs
 * over each control in its way, the ones stacked above that too, but never
 * above top.
 * @param {{ top: number, bottom: number, left: number, right: number }[]} rects
 * @param {number} bottom @param {number} h @param {number} left @param {number} right @param {number} top
 */
export function toastBottom(rects, bottom, h, left, right, top) {
  const across = rects.filter((r) => r.right > left && r.left < right);
  let floor = bottom;
  for (let moved = true; moved; ) {
    moved = false;
    for (const r of across)
      if (r.top < floor && r.bottom > floor - h) {
        floor = r.top;
        moved = true;
      }
  }
  return Math.max(floor, top);
}
