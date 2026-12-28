// The view is the URL: #/p/<path>?session=&host=&all=1|show=hour&q=&sort=old|read&item=&settings=1&verbatim=1&tasks=1&sync=1&spend=1&secrets=1&bin=1&storage=1&codex=1.
// Hash routing keeps the page at the root of wherever it is mounted.
//
// #/i/<id> is a link to an item (ids in texts, notifications, copied links):
// the item opens beside the list as it is, so the active role (<path>)
// changes only when a role is chosen (role.js). A page just opened shows
// Everything; one reloaded for the link, as a notification may, the role it had.
//
// settings, verbatim and tasks are 'all' (=all) for the whole desk's, opened
// from a role: the role stays, and closing the page returns to it.
//
// The list shows the unread items (the default), with hour also those read
// in the last hour, or with all every one. sort is '' (newest first), 'old'
// (oldest first) or 'read' (most recently read first, the unread on top),
// which the unread-only list cannot use.

import { inRole, roleBase, roleOf } from './role.js';

/** @typedef {boolean | 'all'} Page */
export const route = $state({ path: '', item: '', q: '', session: '', host: '', all: false, hour: false, sort: '', settings: /** @type {Page} */ (false), verbatim: /** @type {Page} */ (false), tasks: /** @type {Page} */ (false), sync: false, spend: false, secrets: false, bin: false, storage: false, codex: false });

/** The list's show mode: 'unread', 'hour' or 'all'. */
export const showMode = () => (route.all ? 'all' : route.hour ? 'hour' : 'unread');
/** The sort in effect: read order needs read items listed. */
export const sortMode = () => (route.sort === 'read' && showMode() === 'unread' ? '' : route.sort);
/** The route parts that switch the show mode, dropping a read sort the
 * unread-only list cannot use. */
export const showOver = (mode) => ({ all: mode === 'all', hour: mode === 'hour', ...(mode === 'unread' && route.sort === 'read' ? { sort: '' } : {}) });

const LAST = 'desk-role'; // this tab's role, for a reload by an item link
const page = (/** @type {string | null} */ v) => (v === 'all' ? 'all' : v === '1');
let loaded = false;

function parse() {
  const link = /^#\/i\/([^?]+)/.exec(location.hash);
  if (link) {
    if (!loaded) route.path = sessionStorage.getItem(LAST) ?? '';
    history.replaceState(history.state, '', href({ item: decodeURIComponent(link[1]) }));
  }
  loaded = true;
  const raw = location.hash.replace(/^#/, '') || '/';
  const [p, qs = ''] = raw.split('?');
  const params = new URLSearchParams(qs);
  route.path = roleOf('#' + p) ?? '';
  sessionStorage.setItem(LAST, route.path);
  route.item = params.get('item') || '';
  route.q = params.get('q') || '';
  route.session = params.get('session') || '';
  route.host = params.get('host') || '';
  route.all = params.get('all') === '1' || params.get('show') === 'all';
  route.hour = !route.all && params.get('show') === 'hour';
  route.sort = ['old', 'read'].includes(params.get('sort') ?? '') ? /** @type {string} */ (params.get('sort')) : '';
  route.settings = page(params.get('settings'));
  route.verbatim = page(params.get('verbatim'));
  route.tasks = page(params.get('tasks'));
  route.sync = params.get('sync') === '1';
  route.spend = params.get('spend') === '1';
  route.secrets = params.get('secrets') === '1';
  route.bin = params.get('bin') === '1';
  route.storage = params.get('storage') === '1';
  route.codex = params.get('codex') === '1' || params.get('gate') === '1'; // gate=1: links from before the page held everything about Codex
}

parse();
window.addEventListener('hashchange', parse);

/** A page (settings, the verbatim log, tasks, sync, spend, secrets, the bin, storage, Codex) fills the detail pane. */
export const pageOpen = () => route.settings || route.verbatim || route.tasks || route.sync || route.spend || route.secrets || route.bin || route.storage || route.codex;

/** The URL of the current view with some parts replaced. A page (settings,
 * the verbatim log) is left by any link that does not ask for it. */
export function href(over = {}) {
  const r = { ...route, settings: false, verbatim: false, tasks: false, sync: false, spend: false, secrets: false, bin: false, storage: false, codex: false, ...over };
  const params = new URLSearchParams();
  if (r.session) params.set('session', r.session);
  if (r.host) params.set('host', r.host);
  if (r.all) params.set('all', '1');
  else if (r.hour) params.set('show', 'hour');
  if (r.q) params.set('q', r.q);
  if (r.sort) params.set('sort', r.sort);
  if (r.item) params.set('item', r.item);
  if (r.settings) params.set('settings', r.settings === 'all' ? 'all' : '1');
  if (r.verbatim) params.set('verbatim', r.verbatim === 'all' ? 'all' : '1');
  if (r.tasks) params.set('tasks', r.tasks === 'all' ? 'all' : '1');
  if (r.sync) params.set('sync', '1');
  if (r.spend) params.set('spend', '1');
  if (r.secrets) params.set('secrets', '1');
  if (r.bin) params.set('bin', '1');
  if (r.storage) params.set('storage', '1');
  if (r.codex) params.set('codex', '1');
  const base = roleBase(r.path);
  const qs = params.toString();
  return base + (qs ? '?' + qs : '');
}

/** Go to the current view with some parts replaced. */
export function go(over = {}, { replace = false } = {}) {
  const url = href(over);
  if (url === location.hash) return;
  if (replace) {
    history.replaceState(null, '', url);
    parse();
  } else {
    location.hash = url;
  }
}

/** What a page (settings, the Verbatim log, tasks) covers: the role shown,
 * or the whole desk. */
export const pagePath = (/** @type {Page} */ shown) => (shown === 'all' ? '' : route.path);

/** A link to an item to share or keep: it names no role. */
export const itemLink = (id) => location.href.replace(/#.*$/, '') + '#/i/' + encodeURIComponent(id);

/** Back to Everything, with what is open left open. */
export const leaveRole = () => (location.hash = inRole(location.hash, ''));

/** Go to a hash as it was, in place of the current history entry. */
export function goURL(hash) {
  if (hash === location.hash) return;
  history.replaceState(null, '', hash);
  parse();
}
