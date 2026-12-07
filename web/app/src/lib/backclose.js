// The phone's Back (and the browser's) closes the open dialog or palette
// instead of moving the page behind it. While any overlay is open, one
// history entry at the same URL stands for them; Back pops it and closes the
// topmost overlay (and stands again for the rest). An overlay that closes
// another way takes the entry back, unless the page has moved on since (a
// pick that navigates): then the entry stays, a step back to the same view.

/** @param {{history: History, addEventListener: Function, setTimeout: Function}} [w] */
export function backCloser(w = window) {
  const open = []; // close functions, topmost last
  let pushed = false;
  let skip = 0;
  const push = () => {
    w.history.pushState({ deskOverlay: true }, '');
    pushed = true;
  };
  const settle = () => {
    if (open.length || !pushed) return;
    pushed = false;
    // Still on the entry it pushed: nothing navigated meanwhile.
    if (w.history.state?.deskOverlay) {
      skip++;
      w.history.back();
    }
  };
  w.addEventListener('popstate', () => {
    if (skip) return void skip--;
    if (!pushed) return; // an ordinary Back between views
    pushed = false;
    open.pop()?.();
    if (open.length) push();
  });
  /** Registers an open overlay; call the result when it closes by itself. */
  return function closeOnBack(close) {
    const entry = () => close();
    open.push(entry);
    if (!pushed) push();
    return () => {
      const i = open.indexOf(entry);
      if (i < 0) return;
      open.splice(i, 1);
      // After the tick: a pick runs after its palette closes.
      if (!open.length) w.setTimeout(settle, 0);
    };
  };
}

export const closeOnBack = typeof window === 'object' ? backCloser(window) : () => () => {};
