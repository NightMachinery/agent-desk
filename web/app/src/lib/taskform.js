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

/** The nodes the New task picker offers, in tree order: every node of the
 * tree (each {path, children}), except the desk's own (_desk) and a parent
 * whose subtree ends in a single leaf: that leaf's path names it well
 * enough. keep (the form's current node) is offered even so. */
export function pickable(tree, keep = '') {
  const leaves = (n) => (n.children?.length ? n.children.reduce((s, c) => s + leaves(c), 0) : 1);
  const out = [];
  const walk = (ns) => {
    for (const n of ns ?? []) {
      const lone = !!n.children?.length && leaves(n) === 1;
      if (!n.path.startsWith('_desk') && (!lone || n.path === keep)) out.push(n);
      walk(n.children);
    }
  };
  walk(tree);
  return out;
}
