// The active role: the project, run or agent the list is about, the path in
// the address (#/p/<path>), '' for Everything. Only choosing a role by its
// name changes it. An item link carries none (#/i/<id>): the item opens
// beside the list you have (route.svelte.js), and n and N keep it too.

const PATH = /^#\/p\/([^?]*)/;

/** The role a hash names, '' for Everything; null for an item link. */
export function roleOf(hash) {
  if (/^#\/i\//.test(hash)) return null;
  return (PATH.exec(hash)?.[1] ?? '').split('/').filter(Boolean).map(decodeURIComponent).join('/');
}

/** The hash's base for a role. */
export const roleBase = (path) => (path ? '#/p/' + path.split('/').map(encodeURIComponent).join('/') : '#/');

/** The hash showing the same in another role. */
export function inRole(hash, path) {
  const at = hash.indexOf('?');
  return roleBase(path) + (at < 0 ? '' : hash.slice(at));
}

/** Where a step of n or N along a followed link goes (steps.js), in the role
 * shown now. Only a link that entered a role is undone, or followed again,
 * with its role: that is the step itself.
 * @param {import('./steps.js').Place} step */
export function stepURL(step, path) {
  const link = step.from ?? step;
  const to = link.href ? roleOf(link.href) : null;
  return to === null || to === roleOf(link.url) ? inRole(step.url, path) : step.url;
}
