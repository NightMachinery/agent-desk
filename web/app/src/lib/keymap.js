// The commands. Most press the same button a mouse would (tagged data-cmd in
// the components), so a key and a click do exactly the same. Each command is
// defined once with command(name, ...); keys.edn binds keys to its name, so
// M-x, SPC SPC and help list a command even when it has no key.
import { COPYABLE, copyElement } from './copyable.js';
import { flushSync } from 'svelte';
import { requestFocus } from './focus.js';
import { ALL_CLEAR, ALL_CLEAR_KEY, clearText } from './moveon.js';
import { stepURL } from './role.js';
import { arrival, isAutoArrival, stepArrival } from './arrival.js';
import { idOf, leave, movedOnFrom, nextStep, prevStep, stepped } from './steps.js';
import { restorePlace } from './linkback.js';
import { itemMarkdown } from './itemmd.js';
import { route, go, goURL, itemLink, leaveRole, pageOpen, showMode, showOver } from './route.svelte.js';
import { nav, navNext, step } from './nav.svelte.js';
import { sel, toggle, toggleAll, clear } from './select.svelte.js';
import { copy } from './format.js';
import { tipText } from './tooltip.js';
import { toast, bump, undo, canUndo } from './toast.svelte.js';
import { get, post } from './api.js';
import { exportHref, download } from './exports.js';
import { ui, saveUI, setNav, toggleSection, unfoldGroups, toggleLater, showDeliverables, deliverableModeLabel, showTasks, taskModeLabel, showFinished, finishedModeLabel } from './ui.svelte.js';
import {
  keys, ctx, command, pane, paneEl, cmdEl, say, dialog, moveFocus, focusables, startHints, openPalette, setKeymap,
  commands, commandItems, keysOf, keyFor, applies, describeKey, describeCommand, setVisual, syncMode, selectedField, selectField,
} from './keys.svelte.js';
import { failed } from './errors.svelte.js';
import { openCodex } from './codex.svelte.js';
import { killBackward } from './killbackward.js';
import { foldEntries } from './entryfold.svelte.js';
import { PLACES, load as loadRecent, use as useRecent, byRecent } from './recent.js';
import { taskForm } from './taskform.js';
import { layout, screen, reachable, setHidden, setFull, setSide, setListWidth, saveLayout, resetLayout, paneLabel } from './layout.svelte.js';

// --- helpers -----------------------------------------------------------------

const has = (name) => () => !!cmdEl(name);
function click(name, missing) {
  const el = cmdEl(name);
  if (!el) return say(missing);
  // A disabled button's tooltip says why (lib/why.js).
  if (el instanceof HTMLButtonElement && el.disabled) return say(tipText(el) || missing || 'Not available now');
  el.click();
}
const rowEl = (id) => /** @type {HTMLElement | null} */ (document.querySelector(`[data-item="${CSS.escape(id)}"]`));
const show = (id) => rowEl(id)?.scrollIntoView({ block: 'nearest' });
const open = () => !!route.item;
const picking = () => sel.ids.size > 0;

function openItem(id) {
  if (!id) return;
  const keep = document.activeElement instanceof HTMLElement && document.activeElement.matches('[data-item]');
  go({ item: id }, { replace: true });
  show(id);
  // Keyboard focus follows the cursor when it was on a row.
  if (keep) queueMicrotask(() => rowEl(id)?.focus({ preventScroll: true }));
  if (keys.anchor) {
    // Visual mode: the selection is every row from the anchor to here.
    const o = sel.order;
    const a = o.indexOf(keys.anchor);
    const b = o.indexOf(id);
    if (a >= 0 && b >= 0) {
      sel.ids.clear();
      for (const x of o.slice(Math.min(a, b), Math.max(a, b) + 1)) sel.ids.add(x);
    }
  }
}
function stepBy(n) {
  let id = route.item;
  for (let i = 0; i < Math.abs(n); i++) id = step(Math.sign(n), id) || id;
  if (id === route.item) return say(n > 0 ? 'End of the list' : 'Top of the list');
  openItem(id);
}
const edge = (last) => openItem(last ? nav.order[nav.order.length - 1] : nav.order[0]);
/** n and N (and the item page's Next and Previous) walk like forward and
 * back. n first retraces the steps N took back, read or not, so it returns
 * to where you were; with none, it goes to the next open item (where
 * moving on after an answer goes), never one already read. N retraces the steps taken,
 * read items included, because leaving an item for the next reads it; with
 * none to retrace, the item before in the list. The page's own move-on
 * after an answer is a step too, so N returns to the item answered, and
 * so is a link followed: N returns to where it was clicked (linkback.js,
 * steps.js). Pinned items are skipped going forward. What either opens is
 * an auto arrival (arrival.js): unread until n moves on from it or you act
 * on it. */
const listed = (id) => nav.order.includes(id);
function openOpen(dir) {
  const here = route.item;
  const to = dir > 0 ? nextStep(here, listed, navNext) : prevStep(here, listed, nav.order);
  if (!to) {
    if (dir < 0) return endOf('Top of the list');
    // n looks at every open item, so nothing found means nothing else is
    // open; it is a clear desk unless the item shown stays open once left.
    if (staysOpen(here)) return endOf('Nothing else open: this is the last one');
    return clearDesk();
  }
  leave(here, to, dir > 0);
  stepped(to);
  stepArrival(here, idOf(to), dir > 0);
  if (typeof to === 'string') return openItem(to);
  // A link's place, or where the link led: the view as it was, its list too.
  // The role changes only if the link itself had entered one (role.js).
  const url = stepURL(to, route.path);
  goURL(url);
  if (to.id) show(to.id);
  if (to.href) restorePlace({ ...to, url });
}

/** Whether id stays open after it is left: a question, an item a draft
 * keeps, a delivery not opened yet. One the page moved to by itself that
 * opening would have read does not: leaving reads it (arrival.js). */
const staysOpen = (id) => !!id && nav.open.has(id) && !nav.pinned.has(id) && !(isAutoArrival(id) && arrival.pending);

/** Where n and N stop: one toast, the all-clear's, so a repeat pulses it
 * instead of stacking another (or flashing the mode line). */
const endOf = (text) => toast(text, 'info', 4500, null, ALL_CLEAR_KEY);

/** n on a clear desk: the next thing is the work itself, so it opens the
 * Tasks page here, even an empty one (Back returns). In a role it says how
 * many items are open elsewhere, with a button to Everything; N returns to
 * the item left. A repeat pulses the toast. */
function clearDesk() {
  const elsewhere = ctx.view()?.elsewhere ?? 0;
  const text = clearText(route.path, elsewhere);
  const out = elsewhere ? { label: 'Everything', cmd: 'top', run: top } : null;
  if (route.tasks) return bump(ALL_CLEAR_KEY, 6000) || toast(text, elsewhere ? 'info' : 'ok', 4500, out, ALL_CLEAR_KEY);
  const from = { item: route.item, tasks: false };
  if (elsewhere) movedOnFrom(from.item);
  tasksHere();
  if (elsewhere) toast(text, 'info', 8000, out, ALL_CLEAR_KEY);
  else toast(`${ALL_CLEAR}: here are your tasks`, 'ok', 6000, { label: 'Back', run: () => go(from) }, ALL_CLEAR_KEY);
}

/** The first row of the section n sections away from the open item. */
function section(n) {
  const list = paneEl('list');
  if (!list) return;
  const heads = [...list.querySelectorAll('h2.section-title')];
  const firsts = heads
    .map((h) => {
      let el = h.nextElementSibling;
      while (el && !el.matches('h2.section-title')) {
        const row = el.querySelector('[data-item]');
        if (row) return row.getAttribute('data-item');
        el = el.nextElementSibling;
      }
      return null;
    })
    .filter(Boolean);
  if (!firsts.length) return;
  const cur = route.item ? nav.order.indexOf(route.item) : -1;
  let at = -1;
  firsts.forEach((id, i) => nav.order.indexOf(id) <= cur && (at = i));
  openItem(firsts[Math.max(0, Math.min(firsts.length - 1, at + n))]);
}

/** The list section the open item is in, else the first one. */
function sectionHere() {
  let el = route.item ? rowEl(route.item) : null;
  while (el && !el.matches?.('h2.section-title')) el = el.previousElementSibling || el.parentElement;
  return el?.dataset.section || paneEl('list')?.querySelector('h2.section-title')?.getAttribute('data-section') || 'needs';
}
const sections = ['needs', 'stopped', 'quota', 'paused', 'deliverables', 'pinned', 'responses', 'tasks', 'new', 'runs', 'deferred'];
function foldAll(open) {
  for (const s of sections) toggleSection(s, open);
  if (open) unfoldGroups();
}
/** The run heading over the open item, else the list's first one. */
function groupHere() {
  const list = paneEl('list');
  const all = /** @type {HTMLElement[]} */ ([...(list?.querySelectorAll('.group-line[data-fold]') ?? [])]);
  return (route.item && all.find((el) => el.dataset.items?.split(' ').includes(route.item))) || all[0] || null;
}
function foldGroup() {
  const el = groupHere();
  if (!el) return say('No run headings here');
  toggleSection(el.dataset.fold);
}

function scroll(p, by) {
  const el = paneEl(p);
  if (!el) return;
  const page = el.clientHeight;
  const dy = by === 'top' ? -el.scrollHeight : by === 'bottom' ? el.scrollHeight : by * (Math.abs(by) < 1 ? page : 1);
  el.scrollBy({ top: dy });
}

function focusPane(p) {
  if (!screen.wide) {
    if (p === 'list' && (route.item || pageOpen())) return escape();
    return say('One pane at a time on a narrow screen');
  }
  // Going to a hidden pane by name shows it again; moving left or right
  // passes it by (reachable()).
  if (!layout.full && layout.hidden[p]) {
    setHidden(p, false);
    say(`${paneLabel[p]} shown again`);
  }
  keys.pane = p;
  // In fullscreen or after showing it again, the pane is drawn first, so
  // there is something to focus in it.
  flushSync();
  keys.used = true;
  const el = paneEl(p);
  if (p === 'side') {
    const cur = el?.querySelector('a.on') ?? focusables(el)[0];
    if (cur instanceof HTMLElement) cur.focus();
  } else if (p === 'list') {
    if (route.item) rowEl(route.item)?.focus({ preventScroll: true });
    else /** @type {HTMLElement} */ (document.activeElement)?.blur?.();
  } else {
    /** @type {HTMLElement} */ (document.activeElement)?.blur?.();
    if (!route.item && !pageOpen() && nav.order.length && !ctx.view()?.node) openItem(nav.order[0]);
  }
}
function nextPane(d) {
  const ps = reachable();
  focusPane(ps[(Math.max(0, ps.indexOf(pane())) + d + ps.length) % ps.length]);
}

// The wide screen's layout (layout.svelte.js). A narrow screen shows one
// pane at a time, so these only say so there.
const wideOnly = (f) => (n) => (screen.wide ? f(n) : say('One pane at a time on a narrow screen'));
const hint = (cmd) => (keyFor(cmd) ? ` (${keyFor(cmd)})` : '');
function fullscreen() {
  setFull(!layout.full);
  if (!layout.full) return say('Every pane again');
  const sw = ['pane-left', 'pane-right'].map(keyFor).filter(Boolean).join(' / ');
  say(`Fullscreen: ${paneLabel[keys.pane].toLowerCase()}. ${sw ? `${sw} switch panes, ` : ''}${keyFor('pane-fullscreen') || 'pane-fullscreen'} leaves`, 5000);
}
function hidePane() {
  if (layout.full) return say(`Fullscreen shows one pane anyway${hint('pane-fullscreen')}`);
  const p = pane();
  if (p === 'detail') return say(`The detail pane stays; fullscreen shows it alone${hint('pane-fullscreen')}`);
  const toggle = p === 'side' ? 'toggle-sidebar' : 'toggle-list';
  setHidden(p, true);
  say(`${paneLabel[p]} hidden${keyFor(toggle) ? `: ${keyFor(toggle)} shows it` : ''}`);
}
function toggleHidden(p) {
  if (layout.full) return say(`Fullscreen shows one pane${hint('pane-fullscreen')}`);
  setHidden(p, !layout.hidden[p]);
  say(`${paneLabel[p]} ${layout.hidden[p] ? 'hidden' : 'shown'}`);
}
// C-w < and >: the focused pane narrower or wider by STEP px a time. The
// detail has no width of its own: it gives to or takes from the list, or
// the sidebar when the list is hidden.
const STEP = 40;
function resize(n) {
  if (layout.full) return say('Fullscreen: one pane, nothing to resize');
  const p = pane();
  const by = n * STEP;
  const before = `${layout.side} ${layout.split}`;
  if (p === 'side' || (p === 'detail' && layout.hidden.list)) {
    if (layout.hidden.side) return say('Nothing beside the detail to resize');
    setSide(layout.side + (p === 'side' ? by : -by));
  } else {
    const l = paneEl('list')?.getBoundingClientRect();
    const d = paneEl('detail')?.getBoundingClientRect();
    if (!l || !d) return;
    setListWidth(l.width + (p === 'list' ? by : -by), d.right - l.left);
  }
  if (`${layout.side} ${layout.split}` === before) return say(`The ${paneLabel[p].toLowerCase()} is as ${n > 0 ? 'wide' : 'narrow'} as it goes`);
  saveLayout();
}

function focusBox(id, missing) {
  const el = document.getElementById(id);
  if (!el) return say(missing);
  el.focus({ preventScroll: true }); // a message box docks in view (Detail); anything else scrolls next
  el.scrollIntoView({ block: 'nearest' });
  syncMode();
}
/** The boxes `i` writes in: an item's message box, or the Tasks
 * page's new-task details. */
const COMPOSER_BOX = '.composer textarea, #task-details';
function focusComposer() {
  const el = paneEl('detail')?.querySelector(COMPOSER_BOX) ?? document.querySelector(COMPOSER_BOX);
  if (el instanceof HTMLElement && el.getClientRects().length) {
    el.focus({ preventScroll: true });
    syncMode();
    el.scrollIntoView({ block: 'nearest' });
  } else if (cmdEl('message-node')) {
    click('message-node');
    setTimeout(focusComposer, 50);
  } else say('No message box here');
}
/** `i`: back into the field Escape left, else the first message box. */
function insert() {
  const el = selectedField();
  if (!el) return focusComposer();
  selectField(null);
  el.focus({ preventScroll: true });
  syncMode();
  el.scrollIntoView({ block: 'nearest' });
}
/** Types "@@" in the text box being written in, else in the one `i` goes
 * to: it opens the list of agents (components/AgentMention.svelte). */
function insertAgentId(retry = true) {
  const here = () => /** @type {HTMLTextAreaElement | null} */ (document.activeElement?.matches('[data-mention]') ? document.activeElement : null);
  if (!here() && retry) insert();
  const el = here();
  // A node's message box opens a moment later (focusComposer).
  if (!el) return retry ? void setTimeout(() => insertAgentId(false), 150) : undefined;
  const glued = /[\w@+]$/.test(el.value.slice(0, el.selectionStart ?? 0));
  document.execCommand('insertText', false, glued ? ' @@' : '@@');
}
function message() {
  if (document.getElementById('reply-box')) return focusBox('reply-box');
  focusComposer();
}

/** Marks the selection, or else the open item, read (dismissing a question).
 * Done with the item, the page moves on by itself (Detail's moveOn, as
 * Settings say), as after answering. An item already read moves on as n
 * does. A draft keeps the item unread, and its toast asks what to do, so d
 * stays there. */
const readToggle = () => cmdEl('read-toggle')?.getAttribute('aria-label');
function markRead() {
  if (picking()) return click('bulk-read');
  if (!open()) return say('Nothing open');
  if (cmdEl('screen-deny')) return click('screen-deny'); // a screen request is not set aside: d denies it
  if (cmdEl('dismiss')) return click('dismiss');
  if (!readToggle()) return say('Already read');
  if (readToggle() === 'Mark read') return cmdEl('read-toggle').click(); // it moves on (or stays, with a draft)
  openOpen(1);
}
function markUnread() {
  if (picking()) return click('bulk-unread');
  if (!open()) return say('Nothing open');
  if (cmdEl('undismiss')) return click('undismiss');
  const t = cmdEl('read-toggle');
  if (t?.getAttribute('aria-label') === 'Mark unread') return t.click();
  say(t ? 'Already unread' : 'An open question stays in Needs you');
}
function deferItem() {
  if (picking()) return click('bulk-defer');
  click('defer', open() ? 'Only questions, notices, deliverables and slots can be deferred' : 'Nothing open');
}
function pin() {
  if (picking()) return click('bulk-pin');
  click('pin', 'Nothing open');
}
const exitVisual = () => keys.anchor && setVisual('');
const after = (f) => () => {
  f();
  exitVisual();
};

async function yank(text, what) {
  if (!text) return say(`No ${what.toLowerCase()} here`);
  toast((await copy(text)) ? `${what} copied.` : text, 'ok');
}

// y f: hints on everything on screen that can be copied (copyable.js): code,
// links, what a Copy button copies, and every event (list rows, conversation
// entries, the open item). An event is copied as "id: text", so a paste
// carries its reference. The text comes from data the page already holds,
// else the item is fetched.
const yankAny = (el) => (el.dataset.item || el.dataset.event ? yankEvent(el) : copyElement(el));
function shownEvent(id) {
  const it = ctx.item();
  const v = ctx.view();
  const pools = [[it?.item], it?.thread, ...Object.values(v?.view ?? {}), ...(v?.conversations ?? []).map((c) => c.entries)];
  for (const pool of pools) {
    const hit = Array.isArray(pool) && pool.find((x) => x?.display_id === id);
    if (hit) return hit.event;
  }
  return null;
}
async function yankEvent(el) {
  const id = el.dataset.item || el.dataset.event || '';
  const e = shownEvent(id) ?? (await get('item', { id }).catch(() => null))?.item?.event;
  if (!e) return say(`Could not read ${id}`);
  const text = [e.title, e.body].filter(Boolean).join('\n\n');
  yank(`${id}: ${text}`, id);
}

// The selected box's outline goes with whatever Esc backs out of next: alone
// it only told `i` where to go, which is not worth a keypress of its own.
function escape() {
  selectField(null);
  if (keys.anchor) {
    setVisual('');
    clear();
  } else if (sel.ids.size || sel.mode) clear();
  else if (route.item) {
    go({ item: '' });
    keys.pane = layout.hidden.list && !layout.full ? 'detail' : 'list';
  } else if (pageOpen()) go({ settings: false, verbatim: false, tasks: false, sync: false, spend: false, secrets: false, bin: false });
  else if (route.q) go({ q: '' }, { replace: true });
  else /** @type {HTMLElement} */ (document.activeElement)?.blur?.();
}

function parent() {
  if (!route.path) return say('Already at the top');
  go({ path: route.path.split('/').slice(0, -1).join('/'), item: '' });
}

// --- pages ------------------------------------------------------------------------

const verbatimHere = () => go({ item: '', verbatim: true });
const verbatimAll = () => go({ item: '', verbatim: 'all' });
const tasksHere = () => go({ item: '', tasks: true });
const tasksAll = () => go({ item: '', tasks: 'all' });
/** The Sync page: one for the desk, so it keeps the place shown for Back. */
const syncPage = () => go({ item: '', sync: true });
/** The Spend page: OpenCode spend per day and model, and each seat's credit. */
const spendPage = () => go({ item: '', spend: true });
/** The open item's node, once the item has loaded ('' for none). */
function itemNode() {
  const r = ctx.item();
  if (!route.item || (r?.item?.display_id !== route.item && r?.item?.event?.id !== route.item)) return '';
  return r?.node ?? '';
}
/** Opens the Tasks page (here) with its New task form. From an open item,
 * the form starts at the item's node. */
function taskAdd() {
  if (!document.getElementById('task-details')) taskForm.at = itemNode();
  if (!route.tasks) go({ item: '', tasks: true });
  let tries = 0;
  const openIt = () => {
    const details = document.getElementById('task-details');
    if (details) return details.focus();
    const b = cmdEl('task-add');
    if (b) return b.click();
    if (++tries < 20) setTimeout(openIt, 50);
  };
  openIt();
}
function recordings() {
  if (!route.settings) go({ settings: true, item: '' });
  let tries = 0;
  const openIt = () => {
    const d = /** @type {HTMLDetailsElement | null} */ (document.getElementById('recordings'));
    if (!d) return ++tries < 20 ? setTimeout(openIt, 50) : say('No recordings here');
    d.open = true;
    d.scrollIntoView({ block: 'nearest' });
  };
  openIt();
}
/** `/`: the search box of the page in view. */
function search() {
  if (route.verbatim && document.getElementById('verbatim-search')) return focusBox('verbatim-search');
  if (route.tasks && document.getElementById('tasks-search')) return focusBox('tasks-search');
  focusBox('search', 'No search box');
}

// --- pickers -------------------------------------------------------------------

const mx = () => openPalette('M-x', commandItems(), { history: true });

/** Every place in tree order: everything, then each project, run and agent.
 * Going to one records it, after the place it was left from, in this
 * device's recent places (recent.js), which order SPC RET. */
function places() {
  const here = route.path;
  const to = (path) => () => {
    useRecent(PLACES, [here, path]);
    go({ path, item: '', session: '' });
  };
  const at = (path, state = '') => ['go to', state, path === here ? 'here' : ''].filter(Boolean).join(' · ');
  const out = [{ label: 'Everything', path: '', detail: at(''), run: to('') }];
  const walk = (ns) => {
    for (const n of ns ?? []) {
      out.push({ label: n.path, path: n.path, detail: at(n.path, n.state), run: to(n.path) });
      walk(n.children);
    }
  };
  walk(ctx.runs());
  return out;
}
/** SPC RET: the places, the ones gone to lately first (the one shown now
 * after them, so RET goes back to the last one, as alt-tab does), then the
 * rest in tree order; fzf --exact narrows them (exact.js). */
function nodes() {
  const ps = places();
  const byPath = new Map(ps.map((p) => [p.path, p]));
  const order = byRecent([...byPath.keys()], loadRecent(PLACES).filter((p) => p !== route.path));
  openPalette('Go to project, run or agent', order.map((p) => byPath.get(p)), { match: 'exact' });
}
/** SPC SPC: every command that applies here, then every place. */
const anything = () => openPalette('Command or place', [...commandItems(), ...places()], { history: true });

function items() {
  const rows = /** @type {HTMLElement[]} */ ([...(paneEl('list')?.querySelectorAll('[data-item]') ?? [])]);
  const seen = new Set();
  const out = [];
  for (const r of rows) {
    const id = r.getAttribute('data-item');
    if (seen.has(id)) continue;
    seen.add(id);
    out.push({ label: r.innerText.replace(/\s+/g, ' ').trim(), key: id, run: () => openItem(id) });
  }
  if (!out.length) return say('No items in this list');
  openPalette('Switch to item', out);
}

/** SPC h f: every command, here or not, to describe. */
function describeFn() {
  const out = [...commands.values()]
    .map((c) => ({
      label: c.desc,
      detail: applies(c) ? c.name : `${c.name} · not here`,
      key: keysOf(c.name, true).slice(0, 2).join(', '),
      run: () => describeCommand(c.name),
    }))
    .sort((a, b) => a.label.localeCompare(b.label));
  openPalette('Describe command', out);
}

// --- commands --------------------------------------------------------------------
// command(name, description, run, { pane, when, need, palette, anywhere })

const C = command;
const visual = () => {
  if (!route.item) edge(false);
  if (!route.item) return;
  setVisual(route.item);
  sel.ids.add(route.item);
};
const sideFocus = () => /** @type {HTMLElement} */ (document.activeElement)?.click?.();
const closeSheet = () => dialog()?.querySelector('[data-cmd="sheet-close"], .head button')?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
const tagged = (name, need) => ({ when: has(name), need });

// Help and pickers.
C('cheatsheet', 'The cheatsheet', () => (keys.help = 'sheet'), { anywhere: true });
C('bindings', 'Show every key binding here', () => (keys.help = 'all'));
C('describe-key', 'Describe a key: what it runs, without running it', describeKey);
C('describe-command', 'Describe a command: its keys and where it applies', describeFn);
C('m-x', 'Run a command by name (M-x)', mx, { palette: false, anywhere: true });
C('find', 'Find a command or a place', anything, { palette: false });
C('go-node', 'Go to a project, run or agent', nodes);
C('switch-item', 'Switch to an item in the list', items);
C('hints', 'Click something on screen (hints)', () => startHints(), { anywhere: true });
C('reply-entry', 'Reply to an entry of the conversation (hints on the reply buttons)', () => startHints('.reply-btn'), { when: () => !!document.querySelector('.reply-btn') });
C('focus-item', 'Scroll to the open item: in a conversation, its entry to the top', () => (open() ? requestFocus() : say('Nothing open')));
C('open-entry', 'Open a deliverable or done report of the conversation (hints on its Open buttons)', () => startHints('.open-entry-btn'), { when: () => !!document.querySelector('.open-entry-btn') });
C('dismiss-entry', 'Dismiss a deliverable in the conversation without opening it (hints on its Dismiss buttons)', () => startHints('.dismiss-entry-btn'), { when: () => !!document.querySelector('.dismiss-entry-btn') });
// The conversations on screen: every entry with a fold chevron.
function foldThread(open) {
  const ids = [...document.querySelectorAll('.thread [data-event]:has(> .head .entry-fold)')].map((el) => el.dataset.event);
  foldEntries(ids, open);
  say(open ? 'Unfolded every entry' : 'Folded every entry');
}
C('fold-entry', 'Fold an entry of the conversation to one line, or unfold it (hints on the fold chevrons)', () => startHints('.entry-fold'), { when: () => !!document.querySelector('.entry-fold') });
C('fold-entries', 'Fold every entry of the conversation to one line', () => foldThread(false), { when: () => !!document.querySelector('.entry-fold') });
C('unfold-entries', 'Unfold every entry of the conversation', () => foldThread(true), { when: () => !!document.querySelector('.entry-fold') });
C('next-open', 'Forward to where Previous (N) left, read or not; else the next open item: the open question or unread item opened least, by kind, then newest (Settings: Auto-navigation), never one already read', () => openOpen(1));
C('prev-open', 'Back along the items you visited, read or not, and to where you followed a link (else the item before in the list)', () => openOpen(-1));
C('search', 'Search', search);
C('search-clear', 'Clear the search', () => go({ q: '', item: '' }, { replace: true }), { when: () => !!route.q, need: 'a search' });
C('escape', 'Back out: selected field, visual mode, selection, item, page, search', escape, { palette: false });
C('undo', 'Undo: press Undo on the newest toast that offers it', undo, { when: canUndo, need: 'a toast offering Undo (it lasts while the toast is up)' });

// Going places.
C('next-item', 'Next item', (n) => stepBy(n));
C('prev-item', 'Previous item', (n) => stepBy(-n));
C('up', 'Up one level', parent);
const top = () => go({ path: '', item: '', session: '', q: '' });
C('top', 'Go to everything (the top)', top);
C('leave-role', 'Leave the role: back to Everything, with what is open left open', leaveRole, { when: () => !!route.path, need: 'a project, run or role' });
C('settings', 'Settings here', () => go({ settings: true, item: '' }));
C('settings-global', 'Global settings', () => go({ settings: 'all', item: '' }));
// An order card in global Settings (section order, auto-navigation), its
// first handle focused (arrow keys move that card).
function orderCard(cmd) {
  go({ settings: 'all', item: '' });
  let tries = 0;
  const focus = () => {
    // The one in Settings: the page being left may have a button for the same command.
    const el = [...document.querySelectorAll(`.settings-page [data-cmd="${cmd}"]`)].find((x) => x.getClientRects().length);
    if (el) {
      el.scrollIntoView({ block: 'center' });
      el.focus();
    } else if (++tries < 40) setTimeout(focus, 50);
  };
  focus();
}
C('section-order', "Order the list's sections (Settings; every device)", () => orderCard('section-order'));
C('nav-criteria', 'Auto-navigation: order the criteria n and moving on go by (fewer views, kind, nearness, age; Settings; every device)', () => orderCard('nav-criteria'));
C('nav-criteria-reset', 'Auto-navigation: put the criteria back in the default order', () => setNav({ order: null }));
C('nav-order', 'Auto-navigation: order the kinds n and moving on go to first (Settings; every device)', () => orderCard('nav-order'));
C('quota-reserve', 'Quota reserve: keep a share of chosen accounts (a Codex account, a Claude seat) for your own chats on the web or in the apps; Paseo agents stop short of it (Settings)', () => orderCard('quota-reserve'), { anywhere: true });
C('resource-slots', 'Resource slots: how many Android emulators (and other limited things) agents may run at once, and who has them now (Settings)', () => orderCard('resource-slots'), { anywhere: true });
C('settings-share', 'Settings the other machines copy from this one: Paseo, Claude Code (Settings; Codex has its own page)', () => orderCard('settings-share'));
C('reminders', 'Reminders to agents and the prompt templates the desk sends (Settings)', () => orderCard('reminders'));
C('nav-order-reset', 'Auto-navigation: put the kinds back in the default order', () => setNav({ kinds: null }));
C('nav-views', 'Auto-navigation: toggle fewer views first', () => {
  setNav({ views: !ui.nav.views });
  say(ui.nav.views ? 'Auto-navigation: fewer views first' : 'Auto-navigation: views ignored');
});
C('nav-kind', 'Auto-navigation: toggle the kind order', () => {
  setNav({ kind: !ui.nav.kind });
  say(ui.nav.kind ? 'Auto-navigation: by kind' : 'Auto-navigation: kinds ignored');
});
C('nav-near', 'Auto-navigation: toggle nearness to the item just left', () => {
  setNav({ near: !ui.nav.near });
  say(ui.nav.near ? 'Auto-navigation: nearest first' : 'Auto-navigation: nearness ignored');
});
C('nav-age', 'Auto-navigation: toggle oldest or newest first', () => {
  setNav({ age: ui.nav.age === 'old' ? 'new' : 'old' });
  say(`Auto-navigation: ${ui.nav.age === 'old' ? 'oldest' : 'newest'} first`);
});
C('org-render', 'Render the org files now (inbox, boards, ledger)', async () => {
  try {
    const r = await post('render', {});
    toast(`Org files rendered in ${r.took_ms} ms.`, 'ok');
  } catch (err) {
    failed(err);
  }
});
C('org-export', 'Export the whole desk as one .org file', () => download(exportHref()));
C('org-export-zip', 'Export the desk as org files in a zip (inbox, boards, ledger)', () => download(exportHref({ zip: '1' })));
C('org-export-node', 'Export this node (board, tasks, items, conversations) as one .org file', () => download(exportHref({ scope: 'node', path: route.path })), { when: () => !!route.path, need: 'a project, run or agent page' });
C('org-export-item', 'Export the open item with its conversation as one .org file', () => download(exportHref({ scope: 'item', id: route.item })), { when: open, need: 'an open item' });
C('org-export-inbox', 'Export the inbox (under this page) as one .org file', () => download(exportHref({ scope: 'inbox', path: route.path })));
C('section-order-reset', "Put the list's sections back in the default order", () => click('section-order-reset', `Open the section order first (${keyFor('section-order') || 'M-x section-order'})`));
C('verbatim', 'Verbatim log: your messages to agents, here', verbatimHere);
C('verbatim-all', 'Verbatim log: your messages to agents, everywhere', verbatimAll);
C('tasks', 'Tasks: the checklist here (tasks, bugs, ideas)', tasksHere);
C('tasks-all', 'Tasks: every project', tasksAll);
C('task-add', 'File a new task, bug or idea', taskAdd);
C('sync', 'Sync: how this desk syncs with your other machines (mode, peers, last exchange)', syncPage);
C('spend', "Spend: OpenCode's cost and tokens per day and model, and the OpenRouter and OpenAI credit left", spendPage);
C('toasts-at', 'Settings: toasts on a phone at the bottom or docked at the top', () => {
  ui.toastsAt = ui.toastsAt === 'top' ? 'bottom' : 'top';
  saveUI();
  say(ui.toastsAt === 'top' ? 'Toasts on a phone: docked at the top' : 'Toasts on a phone: at the bottom');
}, tagged('toasts-at', 'Settings'));
C('animations', 'Settings: animations on or off (rows folding away, toasts bumping)', () => {
  ui.animate = !ui.animate;
  saveUI();
  say(ui.animate ? 'Animations on' : 'Animations off');
}, tagged('animations', 'Settings'));
C('secrets', 'Secrets: what agents were given, who may use them, until when; revoke one', () => go({ item: '', secrets: true }));
/** Click the button cmd of the entry (matching sel) that has focus. */
function focusedClick(sel, cmd) {
  const b = /** @type {HTMLElement | null} */ (document.activeElement?.closest?.(sel)?.querySelector(`[data-cmd="${cmd}"]`) ?? null);
  if (b) b.click();
  else say('Focus an entry first (Tab)');
}
C('secret-revoke', 'Secrets page: revoke the secret in focus (asks to confirm)', () => {
  const b = /** @type {HTMLElement | null} */ (document.activeElement?.closest?.('[data-secret]')?.querySelector('[data-cmd="secret-revoke"]') ?? null);
  if (b) b.click();
  else say('Focus a secret first (Tab)');
}, tagged('secret-revoke', 'the Secrets page'));
C('bin', 'Bin: what was deleted from the desk; restore it, or delete it now', () => go({ item: '', bin: true }));
C('bin-restore', 'Bin page: restore the delete in focus', () => focusedClick('[data-bin]', 'bin-restore'), tagged('bin-restore', 'the Bin page'));
C('bin-purge', 'Bin page: delete the delete in focus now, on every machine (asks to confirm)', () => focusedClick('[data-bin]', 'bin-purge'), tagged('bin-purge', 'the Bin page'));
C('storage', 'Storage: what old sessions and builds take, and clean it up', () => go({ item: '', storage: true }));
C('storage-clean', 'Storage page: clean up now (asks to confirm)', () => click('storage-clean'), tagged('storage-clean', 'the Storage page'));
C('storage-daily', 'Storage page: clean up once a day, on or off', () => click('storage-daily'), tagged('storage-daily', 'the Storage page'));
C('storage-restore', 'Storage page: put the session in focus back', () => focusedClick('[data-swept]', 'storage-restore'), tagged('storage-restore', 'the Storage page'));
C('codex-gate', "Codex page, at the gate: which programs on another machine use these accounts, how much each leaves free, overrides, pause", () => openCodex('gate'), { anywhere: true });
C('gate-pause', 'Codex page: stop every program, or let them go on', () => click('gate-pause'), tagged('gate-pause', 'the Codex page'));
C('gate-program-add', 'Codex page: add a program', () => click('gate-program-add'), tagged('gate-program-add', 'the Codex page'));
C('gate-program-pause', 'Codex page: stop the program in focus, or let it go on', () => focusedClick('[data-program]', 'gate-program-pause'), tagged('gate-program-pause', 'the Codex page'));
C('gate-program-strict', 'Codex page: the program in focus: pass on only what the gate knows (strict), or everything but connected apps and locations', () => focusedClick('[data-program]', 'gate-program-strict'), tagged('gate-program-strict', 'the Codex page'));
C('gate-program-remove', 'Codex page: remove the program in focus (asks to confirm)', () => focusedClick('[data-program]', 'gate-program-remove'), tagged('gate-program-remove', 'the Codex page'));
C('node-delete', 'Delete this project, run or role, with everything under it, into the bin (shows what it takes, asks to confirm)', () => click('node-delete'), tagged('node-delete', 'a node page'));
C('spend-days-7', 'Spend: show the last 7 days', () => click('spend-days-7'), tagged('spend-days-7', 'the Spend page'));
C('spend-days-14', 'Spend: show the last 14 days', () => click('spend-days-14'), tagged('spend-days-14', 'the Spend page'));
C('spend-days-30', 'Spend: show the last 30 days', () => click('spend-days-30'), tagged('spend-days-30', 'the Spend page'));
C('spend-days-90', 'Spend: show the last 90 days', () => click('spend-days-90'), tagged('spend-days-90', 'the Spend page'));
C('spend-table', 'Spend: show or hide the table of every day and model', () => click('spend-table'), tagged('spend-table', 'the Spend page'));
C('connect-openrouter', 'Spend: connect (or replace) an OpenRouter management key, for whole-account history',
  () => click('connect-openrouter'), tagged('connect-openrouter', 'the Spend page, with an OpenRouter seat'));
C('connect-alibaba', "Spend: connect (or replace) an Alibaba AccessKey, for the Token Plan's exact Credits",
  () => click('connect-alibaba'), tagged('connect-alibaba', 'the Spend page, with a Token Plan seat'));
C('connect-openai', 'Spend: connect (or replace) an OpenAI admin key, for the API credit left',
  () => click('connect-openai'), tagged('connect-openai', 'the Spend page'));
C('openai-balance', "Spend: enter OpenAI's balance (once, and after a top-up)",
  () => click('openai-balance'), tagged('openai-balance', 'the Spend page, with an OpenAI admin key connected'));
C('sign-in-alibaba', "Spend: sign in Alibaba's CLI (bl), for the Token Plan's own usage",
  () => click('sign-in-alibaba'), tagged('sign-in-alibaba', "the Spend page, with Alibaba's CLI signed out"));
C('task-at', 'New task: pick where it goes (searchable, recent first)', () => taskForm.pick?.(), { when: () => !!taskForm.pick, need: 'the New task form' });
C('verbatim-more', 'Verbatim log: show older messages', () => click('verbatim-more'), tagged('verbatim-more', 'the Verbatim log with older messages'));
C('recordings', 'Recordings (voice messages)', recordings);
C('refresh', 'Refresh', () => (ctx.refresh(), say('Refreshed')));
C('open-node', "Open the item's node", () => click('open-node', 'Nothing open'), { when: open, need: 'an open item' });
C('session', 'Show everything its session wrote', () => click('session', 'No session'), tagged('session', 'an item from a session'));
C('thread-root', 'Go to the item this conversation is about', () => click('thread-root'), tagged('thread-root', 'a reply in a conversation'));
C('open-replacement', 'Open the newer item of the same key that replaced this one', () => click('open-replacement'), tagged('open-replacement', 'a superseded item'));
C('frozen-copy', 'Copy your unsent answer to a replaced question, as it would have gone', () => click('frozen-copy'), tagged('frozen-copy', 'a replaced question with your unsent answer'));
C('frozen-discard', 'Discard your unsent answer to a replaced question', () => click('frozen-discard'), tagged('frozen-discard', 'a replaced question with your unsent answer'));

// Toggles.
C('toggle-all', 'Toggle show all (read items, finished runs)', () => go({ ...showOver(route.all ? 'unread' : 'all'), item: '' }));
C('toggle-hour', 'Toggle listing what you read in the last hour, besides the unread', () => go({ ...showOver(route.hour ? 'unread' : 'hour'), item: '' }));
const showLabel = { unread: 'Unread', hour: 'Unread and read in the last hour', all: 'All' };
C('list-show', 'List: switch between unread, unread plus the last hour, and all', () => {
  const next = { unread: 'hour', hour: 'all', all: 'unread' }[showMode()];
  go({ ...showOver(next), item: '' });
  say(`Showing: ${showLabel[next]}`);
});
C('list-sort', 'List: switch between newest first, oldest first and last read', () => {
  const order = showMode() === 'unread' ? ['', 'old'] : ['', 'old', 'read'];
  const next = order[(order.indexOf(route.sort) + 1) % order.length];
  go({ sort: next }, { replace: true });
  say(`Sorted: ${{ '': 'newest first', old: 'oldest first', read: 'last read first' }[next]}`);
});
C('toggle-old', 'Toggle oldest first', () => go({ sort: route.sort === 'old' ? '' : 'old' }, { replace: true }));
C('toggle-read-sort', 'Toggle sorting by when you read each item', () => {
  if (route.sort === 'read') return go({ sort: '' }, { replace: true });
  // Read order needs read items listed: from Unread, take the last hour's in.
  const widen = showMode() === 'unread';
  go({ sort: 'read', ...(widen ? showOver('hour') : {}) }, { replace: true });
  if (widen) say("Sorted by read time, with the last hour's read items listed too");
});
const deliverablesShow = (mode) => () => say(`Deliverables: ${deliverableModeLabel[showDeliverables(mode)]}`);
C('deliverables-show', 'Deliverables: switch between unread latest, latest and all', deliverablesShow());
C('deliverables-unread', 'Deliverables: the newest of each, unread', deliverablesShow('unread'));
C('deliverables-latest', 'Deliverables: the newest of each, read or not', deliverablesShow('latest'));
C('deliverables-all', 'Deliverables: every one, replaced ones too', deliverablesShow('all'));
C('tasks-show', 'Tasks section: open only, or also those finished in the last 15 minutes to 30 days (cycle)', () => say(`Tasks: ${taskModeLabel[showTasks()]}`));
C('finished-show', "Node panel's Recently finished: tasks finished in the last hour to the last week (cycle)", () => say(`Recently finished: ${finishedModeLabel[showFinished()].toLowerCase()}`));
C('toggle-select', 'Toggle select mode', () => click('select-mode'));
C('toggle-auto-continue', 'Toggle auto-continue', () => click('auto-continue'), tagged('auto-continue', 'the settings page'));
C('auto-continue-default', "Let this agent's auto-continue follow its default again", () => click('auto-continue-default'), tagged('auto-continue-default', 'an agent with its own auto-continue choice'));
C('edit-sets', 'Edit focus sets', () => click('edit-sets'), tagged('edit-sets', 'the sidebar'));

// Panes.
C('pane-left', 'Focus the pane on the left', () => nextPane(-1));
C('pane-right', 'Focus the pane on the right', () => nextPane(1));
C('pane-next', 'Focus the next pane', () => nextPane(1));
C('pane-side', 'Focus the sidebar', () => focusPane('side'));
C('pane-list', 'Focus the list', () => focusPane('list'));
C('pane-detail', 'Focus the detail pane', () => focusPane('detail'));
C('pane-fullscreen', 'Fullscreen: show only the focused pane (the pane keys switch it), or every pane again', wideOnly(fullscreen));
C('pane-hide', 'Hide the focused pane (the sidebar or the list)', wideOnly(hidePane));
C('toggle-sidebar', 'Hide or show the sidebar', wideOnly(() => toggleHidden('side')));
C('toggle-list', 'Hide or show the list', wideOnly(() => toggleHidden('list')));
C('pane-wider', 'Make the focused pane wider', wideOnly((n) => resize(n)));
C('pane-narrower', 'Make the focused pane narrower', wideOnly((n) => resize(-n)));
C('panes-reset', 'Every pane back at its default width, out of fullscreen', wideOnly(() => (resetLayout(), say('Every pane back at its default width'))));

// The open item (or the selection).
C('answer', 'Answer the question', () => focusBox('answer-box', 'Not an open question'));
C('message', 'Message its agent', message);
C('reply-to-cancel', 'Message: stop replying to a thread entry (send about the open item)', () => click('reply-to-cancel'), tagged('reply-to-cancel', 'a reply started with an entry\'s reply button'));
C('compose', 'Write in the first message box', focusComposer);
C('insert', 'Back into the selected field (the one Esc left), else the first message box', insert);
C('insert-agent-id', "Insert an agent's id in the text box, picked from a list (or type @@)", () => insertAgentId());
C('kill-word-backward', 'In a text box: delete the blanks, the line break, or the word or punctuation before the cursor (as in Doom)', () => void killBackward(document.activeElement), { palette: false });
C('choices-back', 'Back to the options of the open question: the first one still unanswered', () => click('choices-back', 'No options off screen'), tagged('choices-back', 'an open question whose options are off screen'));
C('take', 'Take the recommendation or the default', () => click('quick', 'Not an open question'), tagged('quick', 'an open question with a recommendation or default'));
C('read', 'Mark read (a question: dismiss it) and move on, as after answering', after(markRead));
C('unread', 'Mark unread (a question: back to Needs you)', after(markUnread));
C('pin', 'Pin or unpin', after(pin));
C('defer', 'Defer or undefer: fold it under Deferred in its section, out of auto-navigation, until undeferred', after(deferItem));
C('deferred-fold', 'Show or fold the Deferred items of this section', () => toggleLater(sectionHere()), { pane: 'list' });
C('notify-menu', 'Notify me: where its response notifies you', () => click('notify-menu', 'No message box'), tagged('notify-menu', 'a message box'));
C('send-menu', 'Send how? (steer, queue, interrupt)', () => click('send-menu', 'Write the message first'), tagged('send-menu', 'a message being written'));
C('attach', 'Attach a file to the message', () => click('attach'), tagged('attach', 'a message box'));
C('screen-grant', 'Screen request: grant it', () => click('screen-grant'), tagged('screen-grant', 'an open screen request'));
C('screen-grant-at', 'Screen request: approve it for a later time (Approve at…)', () => click('screen-grant-at'), tagged('screen-grant-at', 'an open screen request'));
C('screen-grant-last', 'Screen request: approve it for the time you approved last', () => click('screen-grant-last', 'No time approved before'), tagged('screen-grant-last', 'an open screen request, once you have approved one for a later time'));
C('screen-deny', 'Screen request: deny it', () => click('screen-deny'), tagged('screen-deny', 'an open screen request'));
C('screen-ask', 'Screen request: send what the answer box holds to the agent as a question, without deciding', () => click('screen-ask'), tagged('screen-ask', 'an open screen request whose agent can be messaged'));
C('secret-give', 'Secret asked for: give the value typed in its field', () => click('secret-give'), tagged('secret-give', 'a question asking for a secret'));
C('secret-value', 'Secret asked for: go to its field', () => cmdEl('secret-value')?.focus(), tagged('secret-value', 'a question asking for a secret'));
C('secret-each', 'Secret asked for: approve each use, or not', () => click('secret-each'), tagged('secret-each', 'a question asking for a secret'));
C('secret-show', 'Secret asked for: show or hide what is typed', () => click('secret-show'), tagged('secret-show', 'a question asking for a secret'));
C('secret-life', 'Secret asked for: choose how long it lasts', () => cmdEl('secret-life')?.focus(), tagged('secret-life', 'a question asking for a secret'));
C('secret-approve', 'Request to use a secret: approve it', () => click('secret-approve'), tagged('secret-approve', 'an open request to use a secret'));
C('secret-deny', 'Request to use a secret: deny it', () => click('secret-deny'), tagged('secret-deny', 'an open request to use a secret'));
C('screen-release', 'Release the screen lock', () => click('screen-release'), tagged('screen-release', 'a screen lock held here'));
C('deliver-retry', 'Retry delivering the message', () => click('deliver-retry'), tagged('deliver-retry', 'a message that failed to deliver'));
C('yank-link', 'Copy a link to the item', () => yank(open() ? itemLink(ctx.item()?.item?.display_id ?? route.item) : '', 'Link'));
C('yank-id', "Copy the item's id", () => yank(route.item, 'Id'));
C('yank-resume', 'Copy the resume command', () => yank(ctx.item()?.resume ?? '', 'Resume command'));
C('yank-paseo', "Copy the agent's Paseo id", () => yank(ctx.item()?.from?.paseo || ctx.view()?.target?.paseo || '', 'Paseo id'));
C('yank-path', 'Copy the path shown', () => yank(ctx.item()?.node ?? route.path, 'Path'));
C('yank-hint', 'Copy anything on screen by hint: code, a link, an id, an event with its text', () => startHints(COPYABLE, { act: yankAny, none: 'Nothing to copy here' }), { anywhere: true });
C('yank-markdown', "Copy the open item's full text as Markdown (its title as a heading)", () => {
  const it = ctx.item();
  if (!it?.item?.event) return say('No item open');
  yank(itemMarkdown(it.item.event, it.default), 'Markdown');
}, { when: open, need: 'an open item' });

// The node page and the list.
C('node-message', 'Message the coordinator', message, { when: () => !!ctx.view()?.target, need: 'a node with a coordinator' });
C('node-velocity', 'Ask for a velocity report', () => click('velocity-report', 'No velocity slot here'), tagged('velocity-report', 'a node with a velocity slot'));
C('node-read-all', 'Mark everything under the node read', () => click('read-all'), tagged('read-all', 'a node page'));
C('agent-archive', "Archive the node's coordinator agent in Paseo", () => click('agent-archive'), tagged('agent-archive', 'a node whose coordinator is a Paseo agent here'));
C('node-settings', "The node's notify settings", () => click('node-settings'), tagged('node-settings', 'a node page'));
C('list-read-all', 'Mark every unread item in the list read', () => click('mark-all-read'), tagged('mark-all-read', 'unread items in the list'));
C('quota-copy-ids', 'Out of quota: copy the picked agent ids', () => click('quota-copy-ids'), tagged('quota-copy-ids', 'the Out of quota section'));
C('deliverable-open', 'Deliverable: open its link or HTML report', () => click('deliverable-open'), tagged('deliverable-open', 'a deliverable with a link or an HTML report'));
C('task-status', 'Task: ask whoever works on it where it stands', () => click('task-status'), tagged('task-status', 'an open task'));
C('reload-page', 'Reload the page (drafts are kept): how a page left open gets a newer dashboard', () => location.reload());
C('push-logs', "Push: copy this device's push logs", () => click('push-logs'), tagged('push-logs', 'Settings, Push to this device'));
C('push-brave-setting', "Push: copy the address of Brave's push setting", () => click('push-brave-setting'), tagged('push-brave-setting', 'Settings, Push to this device, in Brave'));
C('task-defer', 'Task: defer it (not now, for any reason)', () => click('task-defer'), tagged('task-defer', 'an open or started task'));
C('task-defer-quota', 'Task: defer it until there is quota to spare', () => click('task-defer-quota'), tagged('task-defer-quota', 'an open or deferred task'));
C('task-undefer', 'Task: undefer it (back to open)', () => click('task-undefer'), tagged('task-undefer', 'a deferred task'));
C('task-drop-why', 'Task: drop it with a reason (inconclusive, not worth it, or your own)', () => click('task-drop-why'), tagged('task-drop-why', 'an open task'));
C('task-reopen', 'Task: reopen it, saying what is still wrong', () => click('task-reopen'), tagged('task-reopen', 'a finished task'));
C('deliverable-download', 'Deliverable: download its first file', () => click('deliverable-download'), tagged('deliverable-download', 'a deliverable with a file'));
C('deliverable-telegram', 'Deliverable: send its files to your Telegram chat', () => click('deliverable-telegram'), tagged('deliverable-telegram', 'a deliverable with a file, on a machine with Telegram set up'));
// Discard the draft in the box (or New task form) that has focus, else the first one with one.
function discardDraft() {
  const mine = document.activeElement?.closest?.('.composer, form.add')?.querySelector('[data-cmd="draft-discard"]');
  const here = mine && getComputedStyle(mine).visibility !== 'hidden' ? mine : null; // hidden: this box has no draft
  const el = here || cmdEl('draft-discard');
  if (!el) return say('No draft here');
  if (el instanceof HTMLButtonElement && el.disabled) return say(tipText(el) || 'Not available now');
  el.click();
}
C('draft-discard', 'Discard the draft in this box or the New task form (Undo brings it back)', discardDraft);
C('deliverable-dismiss', 'Deliverable: dismiss it (mark it read without messaging the agent)', () => click('deliverable-dismiss'), tagged('deliverable-dismiss', 'an unread deliverable'));
C('deliverable-works', 'Deliverable: send with "This worked." in front', () => click('deliverable-works'), tagged('deliverable-works', 'a deliverable whose agent can be messaged'));
C('quota-open-node', "Out of quota: open the first agent's desk node (its role)", () => click('quota-open-node'), tagged('quota-open-node', 'an agent out of quota that holds a node'));
C('quota-archive', 'Out of quota: archive the first agent in Paseo', () => click('quota-archive'), tagged('quota-archive', 'an agent out of quota'));
C('quota-resume', 'Stopped by an error: tell the agent to carry on (once its account is logged in again, for a login error)', () => click('quota-resume'), tagged('quota-resume', 'an agent stopped by an error'));
C('quota-login', 'Stopped by an error: log the logged-out agent\'s provider in again (sign-in link, then paste the code)', () => click('quota-login'), tagged('quota-login', 'a logged-out agent'));
C('codex-accounts', 'Codex: the accounts on every machine, rotation, who keeps the logins, what stays free, the programs elsewhere, shared settings', () => openCodex());
C('codex-share-toggle', "Codex page: let the other machines copy the hub's Codex settings, or keep their own", () => click('codex-share-toggle'), tagged('codex-share-toggle', 'the Codex page'));
C('codex-login-all', 'Codex accounts: sign in every account on every machine that lacks it, one account at a time', () => click('codex-login-all'), tagged('codex-login-all', 'the Codex page'));
C('codex-login-open', "Codex accounts: open Codex's sign-in page, where the codes are entered", () => click('codex-login-open'), tagged('codex-login-open', 'a sign-in under way on the Codex page'));
C('codex-rotation-toggle', 'Codex accounts: turn rotation on or off (switch to another account when the one in use runs out)', () => click('codex-rotation-toggle'), tagged('codex-rotation-toggle', 'the Codex page'));
C('codex-push-toggle', "Codex accounts: let the hub keep the other machines' logins, or have each machine keep its own", () => click('codex-push-toggle'), tagged('codex-push-toggle', 'the Codex page, on machines that sync through a hub'));
C('login-open', 'Log in dialog: open the provider\'s sign-in page', () => click('login-open'), tagged('login-open', 'an open Log in dialog'));
C('quota-replace', 'Out of quota: replace the first agent (pick its provider, model and effort)', () => click('quota-replace'), tagged('quota-replace', 'an agent out of quota that can be replaced'));
C('agent-pause', "Pause the node's coordinator agent until its usage limit resets or a time, its subagents too if you like; or change when its pause ends", () => click('agent-pause'), tagged('agent-pause', 'a node whose coordinator is a Paseo agent'));
C('agent-resume', "End the pause of the node's coordinator agent now and tell it to carry on", () => click('agent-resume'), tagged('agent-resume', 'a node whose coordinator is paused'));
C('pause-again', 'Pause an agent again, whose pause a message ended, until the same time', () => click('pause-again'), tagged('pause-again', 'a notice that a message ended a pause'));
C('quota-pause', 'Out of quota: pause the agent until its usage limit resets or a time', () => click('quota-pause'), tagged('quota-pause', 'a stopped agent'));
C('paused-resume', 'Paused agents: end the pause now and tell the agent to carry on', () => click('paused-resume'), tagged('paused-resume', 'a paused agent'));
C('paused-resume-all', 'Paused agents: resume the agent and its paused subagents', () => click('paused-resume-all'), tagged('paused-resume-all', 'a paused agent with paused subagents'));
C('paused-change', 'Paused agents: change when the pause ends', () => click('paused-change'), tagged('paused-change', 'a paused agent'));
C('paused-release', 'Paused agents: end the pause without telling the agent', () => click('paused-release'), tagged('paused-release', 'a paused agent'));
C('paused-open-node', "Paused agents: open the agent's desk node (its role)", () => click('paused-open-node'), tagged('paused-open-node', 'a paused agent that holds a node'));
C('quota-dismiss', 'Out of quota: dismiss the agent (hidden until it runs and stops again)', () => click('quota-dismiss'), tagged('quota-dismiss', 'an agent out of quota'));
C('quota-ask-parent', 'Out of quota: ask its parent to reassign its role', () => click('quota-ask-parent'), tagged('quota-ask-parent', 'an out-of-quota agent whose parent has quota'));
// The selection bar's button when agents are picked that can get one, else a
// card's (the focused card's, else the first that can): with picks, the
// focused card's button would open for that card alone.
function caretaker() {
  const bar = cmdEl('quota-caretaker');
  if (bar instanceof HTMLButtonElement && !bar.disabled) return bar.click();
  click(cmdEl('quota-caretaker-card') ? 'quota-caretaker-card' : 'quota-caretaker', 'No agent out of quota here can get a care-taker');
}
C('quota-caretaker', 'Out of quota: start a care-taker for the picked agents, or this one', caretaker, {
  when: () => !!(cmdEl('quota-caretaker') || cmdEl('quota-caretaker-card')),
  need: 'an agent out of quota on a machine that can start agents',
});
C('quota-caretaker-release', "Out of quota: end the agent's care", () => click('quota-caretaker-release'), tagged('quota-caretaker-release', 'an agent out of quota under care'));
C('deferred-launch', 'Deferred tasks: start an agent on each picked one', () => click('deferred-launch'), tagged('deferred-launch', 'the Deferred for quota section'));
C('deferred-launch-top', 'Deferred tasks: start agents on the first ones by priority', () => click('deferred-launch-top'), tagged('deferred-launch-top', 'the Deferred for quota section'));
C('task-done', 'Task: mark it done', () => click('task-done'), tagged('task-done', 'an unfinished task'));
C('task-drop', 'Task: drop it (Reopen brings it back)', () => click('task-drop'), tagged('task-drop', 'an unfinished task'));
C('task-start', 'Task: start an agent on it (launch_command)', () => click('task-start'), tagged('task-start', 'an open or deferred task'));
C('voice-toggle', 'Voice: start or stop recording into this text box', () => click('voice-toggle'), tagged('voice-toggle', 'a text box (a message, a new task, a note)'));
C('voice-recordings', "Voice: pick a recording to insert its transcript in this text box", () => click('voice-recordings'), tagged('voice-recordings', 'a text box (a message, a new task, a note)'));
C('voice-as-text', 'Voice: send the text instead of the recording (or the recording again)', () => click('voice-as-text'), tagged('voice-as-text', 'a message with a recording, to an agent whose model hears'));
C('voice-retry', 'Voice message: retry its failed transcription', () => click('voice-retry'), tagged('voice-retry', 'a voice message whose transcription failed'));
C('voice-omit', 'Voice message: send it without the recording', () => click('voice-omit'), tagged('voice-omit', 'a voice message whose transcription failed'));
C('push-toggle', 'Push to this device: turn it on or off', () => click(cmdEl('push-off') ? 'push-off' : 'push-on'), { when: () => !!(cmdEl('push-on') || cmdEl('push-off')), need: 'Settings, Push to this device' });
C('push-test', 'Push: send this device a test', () => click('push-test'), tagged('push-test', 'Settings, with push on for this device'));

// The context map: what the localleader (, and SPC m) reaches, the keys only
// the open thing has. A zone tagged data-context (the Out of quota section)
// wins while focus is in it; then the page; then the open item's kind.
ctx.context = () => {
  const zone = /** @type {HTMLElement | null} */ (document.activeElement?.closest?.('[data-context]'));
  if (zone) return zone.dataset.context ?? '';
  if (route.settings) return 'settings';
  if (route.verbatim) return 'verbatim';
  if (route.spend) return 'spend';
  if (!route.item) return '';
  const r = ctx.item();
  const e = r?.item?.event;
  // The item still loading: the last one's kind is not this one's.
  if (r?.item?.display_id !== route.item && e?.id !== route.item) return '';
  if (r?.task) return 'task';
  if (e?.kind === 'deliverable') return 'deliverable';
  if (e?.kind === 'ask' && e.meta?.screen && !r.answered) return 'screen';
  if (e?.kind === 'ask' && (e.meta?.secret || e.meta?.secret_use) && !r.answered) return 'secret';
  if (paneEl('detail')?.querySelector('[data-cmd="deliver-retry"], [data-cmd="voice-retry"], [data-cmd="voice-omit"]')) return 'message';
  return '';
};

// Selecting.
C('select', 'Select or unselect the item', () => (route.item ? toggle(route.item) : say('Nothing open')));
C('visual', 'Visual mode: select from here as you move', visual);
C('select-all', 'Select every item in the list', () => toggleAll(sel.order));
C('select-clear', 'Clear the selection', () => (setVisual(''), clear()));

// The list.
C('first-item', 'First item', () => edge(false), { pane: 'list' });
C('last-item', 'Last item', () => edge(true), { pane: 'list' });
C('next-section', 'Next section', (n) => section(n), { pane: 'list' });
C('prev-section', 'Previous section', (n) => section(-n), { pane: 'list' });
C('fold', 'Fold or unfold this section', () => toggleSection(sectionHere()), { pane: 'list' });
C('fold-close', 'Fold this section', () => toggleSection(sectionHere(), false), { pane: 'list' });
C('fold-open', 'Unfold this section', () => toggleSection(sectionHere(), true), { pane: 'list' });
C('fold-all', 'Fold every section', () => foldAll(false), { pane: 'list' });
C('unfold-all', 'Unfold every section and run heading', () => foldAll(true), { pane: 'list' });
C('fold-group', 'Fold or unfold the run heading over this item, in its section', foldGroup, { pane: 'list' });
C('list-half-down', 'Scroll down half a page', () => scroll('list', 0.5), { pane: 'list' });
C('list-half-up', 'Scroll up half a page', () => scroll('list', -0.5), { pane: 'list' });
C('read-in-detail', 'Read the item in the detail pane', () => focusPane('detail'), { pane: 'list' });

// The detail pane.
C('scroll-down', 'Scroll down', (n) => scroll('detail', 60 * n), { pane: 'detail' });
C('scroll-up', 'Scroll up', (n) => scroll('detail', -60 * n), { pane: 'detail' });
C('half-down', 'Scroll down half a page', () => scroll('detail', 0.5), { pane: 'detail' });
C('half-up', 'Scroll up half a page', () => scroll('detail', -0.5), { pane: 'detail' });
C('page-down', 'Scroll down a page', () => scroll('detail', 0.9), { pane: 'detail' });
C('page-up', 'Scroll up a page', () => scroll('detail', -0.9), { pane: 'detail' });
C('scroll-top', 'Scroll to the top', () => scroll('detail', 'top'), { pane: 'detail' });
C('scroll-bottom', 'Scroll to the bottom', () => scroll('detail', 'bottom'), { pane: 'detail' });
C('back-to-list', 'Back to the list', () => focusPane('list'), { pane: 'detail' });
C('close', 'Close the item or page', escape, { pane: 'detail' });

// The sidebar.
C('side-next', 'Next entry', (n) => moveFocus(paneEl('side'), n), { pane: 'side' });
C('side-prev', 'Previous entry', (n) => moveFocus(paneEl('side'), -n), { pane: 'side' });
C('side-first', 'First entry', () => moveFocus(paneEl('side'), -Infinity), { pane: 'side' });
C('side-last', 'Last entry', () => moveFocus(paneEl('side'), Infinity), { pane: 'side' });
C('side-open', 'Open the entry', sideFocus, { pane: 'side' });

// A sheet.
C('sheet-next', 'Next control', (n) => moveFocus(dialog(), n), { pane: 'dialog' });
C('sheet-prev', 'Previous control', (n) => moveFocus(dialog(), -n), { pane: 'dialog' });
C('sheet-first', 'First control', () => moveFocus(dialog(), -Infinity), { pane: 'dialog' });
C('sheet-last', 'Last control', () => moveFocus(dialog(), Infinity), { pane: 'dialog' });
C('sheet-close', 'Close the sheet', closeSheet, { pane: 'dialog' });
C('image-prev', 'Image viewer: the previous image', () => click('image-prev'), { pane: 'dialog', ...tagged('image-prev', 'the image viewer, on an item with several images') });
C('image-next', 'Image viewer: the next image', () => click('image-next'), { pane: 'dialog', ...tagged('image-next', 'the image viewer, on an item with several images') });

// --- keys ------------------------------------------------------------------------
// Keys live in keys.edn (and the user's keys file over it); the commands
// above must all be defined before the keymap is built against them.
setKeymap();
