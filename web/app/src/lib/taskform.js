// Where the keymap and the New task form (Tasks.svelte) meet: the keymap
// says which node a form it opens starts at, and the form, while it is
// open, lends the keymap its recipient picker.
export const taskForm = {
  /** The node the next form starts at, set by `c` on an open item (its
   * node); '' for the page's. The form clears it on opening. */
  at: '',
  /** Opens the open form's recipient picker; null while no form is open. */
  pick: /** @type {null | (() => void)} */ (null),
};
