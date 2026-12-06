export const toasts = $state([]);
let next = 0;

/** Shows a short message; kind is info, ok or error. An action
 * ({label, run}) adds a button, such as Undo, that closes the toast; its
 * cmd, when given, names the command whose key does the same, and the
 * button shows that key (the user's keymap, so a rebound key shows); an
 * Undo is the undo command's (u) unless it names another. A key makes the
 * toast single: showing it again while it is up pulses the one shown (with
 * the new text and action) and restarts its timer instead of stacking a
 * copy. */
export function toast(text, kind = 'info', ms = 4500, action = null, key = '') {
  if (action?.label === 'Undo' && !action.cmd) action = { ...action, cmd: UNDO };
  const shown = key && toasts.find((t) => t.key === key);
  if (shown) {
    clearTimeout(shown.timer);
    Object.assign(shown, { text, kind, action });
    shown.bump += 1;
    shown.timer = setTimeout(() => drop(shown.id), ms);
    return;
  }
  const id = ++next;
  toasts.push({ id, text, kind, action, key, bump: 0, timer: setTimeout(() => drop(id), ms) });
}

function drop(id) {
  const i = toasts.findIndex((t) => t.id === id);
  if (i >= 0) toasts.splice(i, 1);
}

/** Closes a toast now, without running its action. */
export function close(t) {
  clearTimeout(t.timer);
  drop(t.id);
}

/** Presses a toast's button: the toast closes and its action runs. */
export function press(t) {
  clearTimeout(t.timer);
  drop(t.id);
  t.action.run();
}

/** The undo command (u) presses Undo on the newest toast that offers it,
 * so it works only while that toast is up. */
export const UNDO = 'undo';
const undoable = () => toasts.slice().reverse().find((t) => t.action?.cmd === UNDO);
export const canUndo = () => !!undoable();
export function undo() {
  const t = undoable();
  if (t) press(t);
}

/** Pulses the toast shown under key and restarts its timer, as is; false
 * when none is up. */
export function bump(key, ms = 4500) {
  const shown = toasts.find((t) => t.key === key);
  if (!shown) return false;
  toast(shown.text, shown.kind, ms, shown.action, key);
  return true;
}
