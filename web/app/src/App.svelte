<script>
  import LazyPanel from './components/LazyPanel.svelte';
  import { route, go, pageOpen, pagePath } from './lib/route.svelte.js';
  import { get, watch } from './lib/api.js';
  import { preloader } from './lib/preload.js';
  import { autoRead, countOpen, nav, navNext } from './lib/nav.svelte.js';
  import { back, peekNext, idOf } from './lib/steps.js';
  import { noteLink } from './lib/linkback.js';
  import { sawBuild } from './lib/build.svelte.js';
  import { ui, loadSharedUI } from './lib/ui.svelte.js';
  import { hasDraft, onDraftChange, onItemDraftDropped } from './lib/drafts.js';
  import { act, change, onTaken, patched, patchedPage, shown, ticket } from './lib/pending.svelte.js';
  import { startOutbox } from './lib/outbox.svelte.js';
  import { toasts, press, close } from './lib/toast.svelte.js';
  import { floorRects, toastBottom } from './lib/toastfloor.js';
  import { desk } from './lib/desk.svelte.js';
  import { untrack } from 'svelte';
  import { hold, lingerIds, moved, onLingerEnd } from './lib/linger.svelte.js';
  import { arrivalHooks, cancelArrival, opened, pageHas, readsOnOpen, routeMoved } from './lib/arrival.js';
  import { post } from './lib/api.js';
  import { keys, ctx, pane, onkeydown, loadUserKeys, keyFor } from './lib/keys.svelte.js';
  import './lib/keymap.js';
  import Keys from './components/Keys.svelte';
  import ImageViewer from './components/ImageViewer.svelte';
  import Tooltip from './components/Tooltip.svelte';
  import PaneIcon from './components/PaneIcon.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import ListPane from './components/ListPane.svelte';
  import ColdCacheDialog from './components/ColdCacheDialog.svelte';
  import { loadPauses, pauseDialog } from './lib/pauses.svelte.js';
  import ErrorSheet from './components/ErrorSheet.svelte';
  import { watchCache } from './lib/cache.svelte.js';
  import Settings from './components/Settings.svelte';
  import SetEditor from './components/SetEditor.svelte';
  import { setsUi } from './lib/sets.svelte.js';
  import { layout, screen, shows, columns, setHidden, setSide, setListWidth, saveLayout, SIDE_MIN, SIDE_MAX, SIDE_DEFAULT, LIST_MIN, DETAIL_MIN, SPLIT_DEFAULT, RAIL } from './lib/layout.svelte.js';
  import { snapPane } from './lib/panesnap.js';
  import { selecting } from './lib/select.svelte.js';
  import { loader } from './lib/loader.js';
  import { titleOf } from './lib/format.js';
  import { tip } from './lib/shortcuts.js';
  import UpdateBar from './components/UpdateBar.svelte';

  let showRecordings = $state(false);

  // On a wide screen, toasts float at the bottom left and rise above the controls
  // there (Previous / Next, the docked message box, the list's selection
  // bar: toastfloor.js) instead of covering them. Placed again every 120 ms
  // while one is up, since the page under it changes (an answer moves on to
  // the next item). On a phone, if Settings say so (ui.toastsAt), they dock
  // at the top instead, as a strip that pushes the page down
  // (--toastbar-h), so they cover nothing.
  let toastsEl = $state(/** @type {HTMLElement | undefined} */ (undefined));
  let toastLift = $state('');
  let toastsH = $state(0);
  const docked = $derived(!screen.wide && ui.toastsAt === 'top');
  $effect(() => {
    const root = document.documentElement.style;
    if (docked && toasts.length && toastsH) root.setProperty('--toastbar-h', `${toastsH}px`);
    else root.removeProperty('--toastbar-h');
  });
  function placeToasts() {
    if (!toastsEl || docked) return void (toastLift = '');
    const css = getComputedStyle(document.documentElement);
    const below = (parseFloat(css.getPropertyValue('--modeline-h')) || 0) + (parseFloat(css.getPropertyValue('--updatebar-h')) || 0);
    const base = window.innerHeight - below;
    const { left, right } = toastsEl.getBoundingClientRect();
    const floor = toastBottom(floorRects(), base, toastsEl.offsetHeight + 16, left, right, window.innerHeight * 0.4);
    toastLift = floor < base ? `${window.innerHeight - floor + 8}px` : '';
  }
  $effect(() => {
    if (!toasts.length) return void (toastLift = '');
    placeToasts();
    const timer = setInterval(placeToasts, 120);
    return () => clearInterval(timer);
  });
  // API responses are replaced as a unit, so rows can read plain objects.
  let view = $state.raw(null);
  let globalView = $state.raw(null);
  let error = $state('');
  let item = $state.raw(null);
  // The item page shows the user's changes the desk has not shown yet.
  const shownItem = $derived(patchedPage(item));
  let itemError = $state('');
  let live = $state('connecting');
  let drawer = $state(false);

  // The list and the open item load through loader.js: an answer for what
  // is on screen is always shown (a refresh asked meanwhile becomes one
  // follow-up), and leaving a route or an item aborts its request. viewKey
  // and itemKey say what the shown answers belong to; while they differ
  // from the route, the panes say they are loading instead of passing old
  // content off as the new.
  const viewParams = () => ({ path: route.path, session: route.session, host: route.host, all: route.all ? '1' : '', show: route.hour ? 'hour' : '', q: route.q, deliverables: ui.deliverablesShow });
  const keyOf = (p) => JSON.stringify([p.path, p.session, p.host, p.all, p.show, p.q, p.deliverables]);
  const routeKey = $derived(keyOf(viewParams()));
  let viewKey = $state('');
  const viewStale = $derived(!!view && viewKey !== routeKey);
  // Only the sidebar needs the unfiltered view; a filtered route asks for it
  // on its own (part=tree: the tree, sets and hosts, without the lists), so
  // switching routes never waits for it. Rows held after reading (linger)
  // change only the lists, so Everything stays one fetch.
  const filtered = (p) => !!(p.path || p.session || p.all || p.q);
  const views = loader({
    // same: the hash of the view shown; the desk answers {same} while it is
    // still the answer, so a change elsewhere costs no transfer or redraw.
    fetch: (/** @type {any} */ a, signal) => get('view', { ...a.params, same: view?.hash ?? '' }, signal),
    done: (key, v, a) => {
      if (v.same) {
        if (view?.hash !== v.hash) return false; // another answer landed meanwhile
        v = { ...view, stamp: v.stamp };
      }
      // A row held after this was asked for may be read already and left
      // out: ask again rather than drop it from the list for a moment.
      if (untrack(lingerIds).some((id) => !a.asked.includes(id))) return false;
      shown('view', a.t);
      view = v;
      viewKey = key;
      if (!filtered(a.params)) {
        globalView = v;
        globalHost = a.params.host;
      }
      desk.host = v.host;
      desk.telegram = !!v.telegram;
      error = '';
    },
    fail: (key, e) => {
      if (e?.name !== 'AbortError') error = e.message;
    },
  });
  let globalHost = '';
  const globals = loader({
    fetch: (/** @type {any} */ a, signal) => get('view', { host: a.host, part: 'tree', same: globalView?.hash ?? '' }, signal),
    done: (_, g, a) => {
      if (g.same) {
        if (globalView?.hash !== g.hash) return false;
        g = { ...globalView, stamp: g.stamp };
      }
      globalView = g;
      globalHost = a.host;
    },
  });

  /** global: also refresh the sidebar's view (a refresh does; a route
   * change only when the host changed or none is loaded). */
  function loadView(global = true) {
    const params = { ...viewParams(), linger: '' };
    // Rows just read stay listed for a while; reading the list of them must
    // not make every hold refetch the view.
    const asked = untrack(lingerIds);
    params.linger = asked.join(',');
    views.ask(keyOf(params), { params, asked, t: ticket() });
    if (filtered(params) && (global || !globalView || globalHost !== params.host)) globals.ask(params.host, { host: params.host });
  }

  let itemKey = $state('');
  const itemStale = $derived(!!route.item && itemKey !== route.item);
  const items = loader({
    fetch: (/** @type {any} */ a, signal) => get('item', { id: a.id, same: (itemKey === a.id && item?.hash) || '' }, signal),
    done: (id, it, a) => {
      if (it.same) {
        if (itemKey !== id || item?.hash !== it.hash) return false;
        it = item;
      }
      shown('item', a.t);
      item = it;
      itemKey = id;
      itemError = '';
      if (loadingRow?.display_id === id) loadingRow = null;
    },
    fail: (id, e) => {
      if (e?.name === 'AbortError') return;
      pageHas(id); // not shown, so leaving it reads nothing
      item = null;
      itemKey = id;
      itemError = e.message;
    },
  });
  function loadItem() {
    const id = route.item;
    if (!id) {
      items.cancel();
      item = null;
      itemKey = '';
      return;
    }
    // Preloaded (Next or Previous): shown at once, and the load below
    // revalidates it. Not shown() as an answer: the user's changes stay
    // laid over it until the fresh one shows them.
    const hit = preloads.take(id);
    if (hit && itemKey !== id) {
      item = hit;
      itemKey = id;
      itemError = '';
    }
    items.ask(id, { id, t: ticket() });
  }

  // Once an item is shown, the items Next and Previous would open are
  // fetched ahead (lib/preload.js): Next's is the step Previous left, else
  // auto-navigation's target; Previous's the last step back, else the item before in the list. A new
  // view means the desk changed: they are fetched again.
  const preloads = preloader((id, signal, had) => get('item', { id, same: had?.hash ?? '' }, signal));
  let preloadedFor = null;
  $effect(() => {
    const here = route.item;
    const v = view;
    if (!here || itemKey !== here) return;
    const next = idOf(peekNext(here, (id) => nav.order.includes(id), navNext));
    const i = nav.order.indexOf(here);
    const last = back.findLast((x) => x && idOf(x) !== here);
    const prev = last ? idOf(last) : (i > 0 ? nav.order[i - 1] : '');
    untrack(() => {
      preloads.want([next, prev], preloadedFor !== null && preloadedFor !== v);
      preloadedFor = v;
    });
  });
  /** The list's row for id: the view's sections hold rows (Pinned) or
   * groups of them. */
  function rowOf(v, id) {
    for (const pool of Object.values(v?.view ?? {})) {
      if (!Array.isArray(pool)) continue;
      for (const x of pool) {
        const hit = x?.display_id === id ? x : Array.isArray(x?.items) && x.items.find((y) => y?.display_id === id);
        if (hit?.event) return hit;
      }
    }
    return null;
  }
  // The clicked row's title, for the item pane while the item loads.
  function rowTitle(v, id) {
    const row = rowOf(v, id);
    return row ? titleOf(row) : '';
  }
  const itemLoading = $derived(itemStale ? { id: route.item, title: rowTitle(view, route.item) } : null);

  function refresh() {
    loadView();
    loadItem();
  }

  $effect(() => {
    route.path, route.session, route.host, route.all, route.hour, route.q, ui.deliverablesShow;
    untrack(() => loadView(false));
  });
  let prefetchScheduled = false;
  $effect(() => {
    if (prefetchScheduled || !view || route.item || pageOpen()) return;
    prefetchScheduled = true;
    const prefetchPanels = () => {
      Promise.all([
        import('./components/Detail.svelte'),
        import('./components/NodePanel.svelte'),
      ]).catch(() => {});
    };
    // Leave a frame for the populated inbox to paint before scheduling any downloads.
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (window.requestIdleCallback) window.requestIdleCallback(prefetchPanels);
      else window.setTimeout(prefetchPanels, 0);
    }));
  });
  $effect(() => {
    route.item;
    loadItem();
  });
  $effect(() => {
    const cur = route.item;
    untrack(() => moved(cur));
  });
  // Leaving an item the page moved to by itself reads it (arrival.js).
  // Its refresh joins the one the desk's change event asks for (soon).
  arrivalHooks({ poster: (id) => act([id], { unread: false }, [], () => post('read', { target: id })), onRead: () => soon(), kept: hasDraft, hold });
  // A box emptied here (sent, discarded, cleared): its row stops saying
  // Draft at once, and stays so until the desk's answers agree.
  onItemDraftDropped((display, taken) => {
    const c = change([display], { draft: false });
    taken.then((ok) => (ok ? c.done() : c.failed()));
  });
  // A draft started or dropped changes what the list keeps (an item with a
  // draft stays listed): look again once it has reached the desk.
  $effect(() => onDraftChange(() => setTimeout(() => loadView(), 1600)));
  let lastItem = route.item;
  // The open item's row until its page loads. The page counts the open
  // (Detail); an item left sooner is counted here, or n pressed fast would
  // go back and forth between the two items opened least.
  let loadingRow = /** @type {any} */ (null);
  $effect(() => {
    const cur = route.item;
    untrack(() => {
      // Moving in visual mode selects; it is not moving on, so it reads nothing.
      if (keys.anchor) cancelArrival(lastItem);
      else routeMoved(lastItem, cur);
      if (cur !== lastItem) {
        if (loadingRow && loadingRow.display_id === lastItem) countOpen(loadingRow.event.id, lastItem);
        loadingRow = cur && itemKey !== cur ? rowOf(view, cur) : null;
        // Its row says whether leaving it before it loads reads it.
        const row = loadingRow && !keys.anchor ? patched(loadingRow) : null;
        opened(cur, row && readsOnOpen(row) && !autoRead.has(row.event.id) ? row.event.id : '');
      }
      lastItem = cur;
    });
  });
  onLingerEnd(() => loadView());

  $effect(() => untrack(() => startOutbox(refresh)));
  $effect(() => watchCache());

  let timer;
  /** Refreshes in a moment: the changes of one action (a read, the desk's
   * event for it, the change taken) make one refresh, not three. */
  function soon() {
    clearTimeout(timer);
    timer = setTimeout(refresh, 120);
  }
  // The desk took a change: look again soon, so the page stops laying it
  // over what the desk says (pending.svelte.js).
  onTaken(soon);
  $effect(() =>
    watch(
      soon,
      (s) => {
        if (live === 'reconnecting' && s === 'live') refresh();
        live = s;
      },
      sawBuild,
      // The user's keys file: read on connecting, and again when it changes
      // (announced, so a saved edit is seen to apply).
      (stamp) => {
        if (stamp === keysStamp) return;
        loadUserKeys(keysStamp !== undefined);
        keysStamp = stamp;
      },
    ),
  );
  let keysStamp;

  $effect(() => untrack(() => void loadSharedUI()));
  $effect(() => {
    const onVisible = () => document.visibilityState === 'visible' && (refresh(), loadSharedUI());
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  });

  // The paused agents, for every part of the page that marks them.
  $effect(() => {
    void view?.stamp;
    untrack(loadPauses);
    const t = setInterval(loadPauses, 60_000);
    return () => clearInterval(t);
  });

  // Close the drawer whenever the view changes, the Sync page opens (the
  // machine name in the drawer opens it), or the set editor opens over it.
  $effect(() => {
    route.path, route.session, route.host, route.sync, route.spend, route.secrets, route.bin, route.storage, route.codex, setsUi.open;
    drawer = false;
  });

  ctx.refresh = refresh;
  // Keys act on the item shown, never on the one being left.
  ctx.item = () => (itemStale ? null : shownItem);
  ctx.view = () => view;
  ctx.runs = () => globalView?.view?.runs ?? [];
  // Pane focus shows once the keyboard has driven the page.
  const focused = $derived.by(() => {
    route.item;
    route.settings;
    route.verbatim;
    route.tasks;
    route.sync;
    route.spend;
    route.secrets;
    route.bin;
    route.storage;
    route.codex;
    keys.pane;
    keys.mode;
    keys.tick;
    return keys.used ? pane() : '';
  });

  // Wide screens: the panes' layout (layout.svelte.js).
  const full = $derived(screen.wide && layout.full);
  // Dragging a grip: which one.
  let dragging = $state('');
  /** Drags the grip right of the sidebar (which = 'side') or of the list
   * ('list'). The pane snaps as it is dragged (panesnap.js): shut near its
   * left edge, open again on the way back or from its rail, and onto its
   * default width. Esc puts everything back as it was. */
  function drag(e, which) {
    if (e.button !== 0 || dragging) return;
    e.preventDefault();
    const grip = e.currentTarget;
    const shell = grip.parentElement;
    grip.setPointerCapture(e.pointerId);
    const edge = shell.getBoundingClientRect();
    const boxOf = (p) => shell.querySelector(layout.hidden[p] ? `.rail-${p}` : `.${p}`).getBoundingClientRect();
    const box = boxOf(which);
    const total = edge.right - box.left;
    // Where on the grip it was taken, so the line does not jump to the pointer.
    const held = e.clientX - box.right;
    const before = { side: layout.side, split: layout.split, hidden: layout.hidden[which], pane: keys.pane };
    const limits =
      which === 'side'
        ? { min: SIDE_MIN, max: Math.min(SIDE_MAX, edge.width - (layout.hidden.list ? RAIL : LIST_MIN) - DETAIL_MIN), def: SIDE_DEFAULT }
        : { min: LIST_MIN, max: total - DETAIL_MIN, def: total * SPLIT_DEFAULT };
    const width = () => Object.assign(layout, { side: before.side, split: before.split });
    dragging = which;
    const move = (ev) => {
      const to = snapPane(ev.clientX - held - box.left, { ...limits, shut: layout.hidden[which] });
      if (to.hide !== layout.hidden[which]) {
        setHidden(which, to.hide);
        // Out and back in one drag leaves the keys where they were.
        if (!to.hide) keys.pane = before.pane;
      }
      // Shut, a pane keeps the width it had, to come back at.
      if (to.hide) width();
      else if (which === 'side') setSide(to.width);
      else setListWidth(to.width, total);
    };
    const up = (ev) => {
      // A plain click on the line beside a rail opens it, as on the rail.
      if (before.hidden && Math.abs(ev.clientX - e.clientX) < 3) setHidden(which, false);
      end();
    };
    const end = () => {
      grip.removeEventListener('pointermove', move);
      grip.removeEventListener('pointerup', up);
      grip.removeEventListener('pointercancel', undo);
      window.removeEventListener('keydown', esc, true);
      saveLayout();
      dragging = '';
    };
    const undo = () => {
      width();
      setHidden(which, before.hidden);
      keys.pane = before.pane;
      if (grip.hasPointerCapture(e.pointerId)) grip.releasePointerCapture(e.pointerId);
      end();
    };
    const esc = (ev) => {
      if (ev.key !== 'Escape') return;
      ev.preventDefault();
      ev.stopPropagation();
      undo();
    };
    grip.addEventListener('pointermove', move);
    grip.addEventListener('pointerup', up);
    grip.addEventListener('pointercancel', undo);
    window.addEventListener('keydown', esc, true);
  }
  function resetWidth(which) {
    if (which === 'side') setSide(SIDE_DEFAULT);
    else layout.split = SPLIT_DEFAULT;
    setHidden(which, false);
  }
  // In fullscreen a click that opens something shows the pane it opens in,
  // as on a phone: from the sidebar or the list, an item or a page opens in
  // the detail, a place in the list.
  $effect(() => {
    const follow = (e) => {
      if (!full || e.button !== 0 || e.shiftKey || e.metaKey || e.ctrlKey || e.altKey || selecting()) return;
      const t = e.target instanceof Element ? e.target : null;
      const from = t?.closest('[data-pane]')?.getAttribute('data-pane');
      const a = t?.closest('a[href^="#"]');
      if (!a || (from !== 'side' && from !== 'list')) return;
      const q = new URLSearchParams(a.getAttribute('href').split('?')[1] ?? '');
      keys.pane = ['item', 'settings', 'verbatim', 'tasks', 'sync', 'spend', 'secrets', 'bin', 'storage', 'codex', 'gate'].some((k) => q.has(k)) ? 'detail' : 'list';
    };
    document.addEventListener('click', follow);
    return () => document.removeEventListener('click', follow);
  });
  // A link followed is a step N goes back along (linkback.js).
  $effect(() => {
    document.addEventListener('click', noteLink);
    return () => document.removeEventListener('click', noteLink);
  });
</script>

<ColdCacheDialog />
{#if pauseDialog.agent}{#key pauseDialog.agent}<LazyPanel view={import('./components/PauseDialog.svelte')} />{/key}{/if}
<ErrorSheet />

<svelte:window {onkeydown} />

<div class="shell" class:has-item={!!route.item || pageOpen()} class:full class:dragging={!!dragging} style:--cols={columns()}>
  {#if layout.hidden.side}
    <button class="rail rail-side" data-cmd="toggle-sidebar" aria-label="Show the sidebar" title={tip('Show the sidebar', 'toggle-sidebar')} onclick={() => setHidden('side', false)}><PaneIcon pane="side" /><span>Sidebar</span></button>
  {/if}
  <div class="side" class:open={drawer} class:gone={!shows('side')} data-pane="side" class:focused={focused === 'side'}>
    <Sidebar view={globalView} {live} onchange={refresh} />
  </div>
  <!-- The grip stays when its pane is hidden: it drags the pane out of its
       rail, and a drag that shuts the pane still holds it. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="grip grip-side" class:active={dragging === 'side'} class:shut={layout.hidden.side} aria-hidden="true"
    title={dragging ? undefined : layout.hidden.side ? 'Drag out to show the sidebar' : 'Drag to resize the sidebar, to the edge to hide it; double-click for its default width'}
    onpointerdown={(e) => drag(e, 'side')} ondblclick={() => resetWidth('side')}></div>
  {#if drawer}
    <button class="scrim" aria-label="Close menu" onclick={() => (drawer = false)}></button>
  {/if}

  {#if layout.hidden.list}
    <button class="rail rail-list" data-cmd="toggle-list" aria-label="Show the list" title={tip('Show the list', 'toggle-list')} onclick={() => setHidden('list', false)}><PaneIcon pane="list" /><span>List</span></button>
  {/if}
  <main class="list" class:gone={!shows('list')} data-pane="list" class:focused={focused === 'list'}>
    <ListPane {view} {error} stale={viewStale} onmenu={() => (drawer = true)} onchange={refresh} />
  </main>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="grip grip-list" class:active={dragging === 'list'} class:shut={layout.hidden.list} aria-hidden="true"
    title={dragging ? undefined : layout.hidden.list ? 'Drag out to show the list' : 'Drag to resize the list and the detail, to the edge to hide the list; double-click for the default split'}
    onpointerdown={(e) => drag(e, 'list')} ondblclick={() => resetWidth('list')}></div>

  <aside class="detail" class:gone={!shows('detail')} data-pane="detail" class:focused={focused === 'detail'}>
    {#if route.item}
      <LazyPanel view={import('./components/Detail.svelte')} item={itemStale ? null : shownItem} loading={itemLoading} error={itemStale ? '' : itemError} onchange={refresh} />
    {:else if route.settings}
      <section class="settings-page">
        <div class="settings-bar">
          <button class="btn ghost small" onclick={() => go({ settings: false })}>← Back</button>
        </div>
        <h1>Settings</h1>
        <p class="faint lede">How a message reaches a busy agent, and where you are notified. An override set here applies to everything under it, unless something nearer says otherwise.</p>
        <Settings path={pagePath(route.settings)} stamp={view?.stamp} onchange={refresh} />
        <details id="recordings" ontoggle={(event) => (showRecordings = event.currentTarget.open)}>
          <summary>Recordings</summary>
          {#if showRecordings}<LazyPanel view={import('./components/Recordings.svelte')} />{/if}
        </details>
      </section>
    {:else if route.verbatim}
      <LazyPanel view={import('./components/Verbatim.svelte')} path={pagePath(route.verbatim)} stamp={view?.stamp} />
    {:else if route.tasks}
      <LazyPanel view={import('./components/Tasks.svelte')} path={pagePath(route.tasks)} stamp={view?.stamp} runs={globalView?.view?.runs ?? []} />
    {:else if route.sync}
      <LazyPanel view={import('./components/Sync.svelte')} stamp={view?.stamp} />
    {:else if route.spend}
      <LazyPanel view={import('./components/Spend.svelte')} />
    {:else if route.secrets}
      <LazyPanel view={import('./components/Secrets.svelte')} stamp={view?.stamp} />
    {:else if route.bin}
      <LazyPanel view={import('./components/Bin.svelte')} stamp={view?.stamp} />
    {:else if route.storage}
      <LazyPanel view={import('./components/Storage.svelte')} stamp={view?.stamp} />
    {:else if route.codex}
      <LazyPanel view={import('./components/Codex.svelte')} stamp={view?.stamp} />
    {:else if view?.node}
      <LazyPanel view={import('./components/NodePanel.svelte')} node={view.node} target={view.target} conversations={view.conversations ?? []} stamp={view.stamp} onchange={refresh} />
    {:else}
      <div class="placeholder">
        <svg viewBox="0 0 32 32" width="40" height="40" aria-hidden="true"
          ><path
            d="M7 17.5 9.6 9.4A2 2 0 0 1 11.5 8h9a2 2 0 0 1 1.9 1.4l2.6 8.1V22a2 2 0 0 1-2 2H9a2 2 0 0 1-2-2z M7.5 17.5h5l1.2 2.5h4.6l1.2-2.5h5"
            fill="none"
            stroke="currentColor"
            stroke-width="1.6"
            stroke-linejoin="round"
          /></svg
        >
        <p>Pick a question or a notice to read it, answer it, or message its agent.</p>
        <p class="faint keys"><kbd>j</kbd> <kbd>k</kbd> move · <kbd>/</kbd> search · <kbd>a</kbd> answer · <kbd>r</kbd> message · <kbd>f</kbd> click anything · <kbd>SPC</kbd> leader · <kbd>?</kbd> every key</p>
      </div>
    {/if}
  </aside>
</div>

<Keys />
<UpdateBar />
<ImageViewer />
<Tooltip />

<SetEditor sets={globalView?.sets ?? []} paths={globalView?.paths ?? []} onchange={refresh} />

<div class="toasts" class:docked class:corner={screen.wide} class:shown={toasts.length > 0} aria-live="polite" bind:this={toastsEl} bind:offsetHeight={toastsH} style:bottom={toastLift || null}>
  {#each toasts as t (t.id)}
    <!-- A repeat of a keyed toast pulses it (bump) instead of stacking a copy.
         A tap on the toast, outside its button, closes it. -->
    {#key t.bump}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="toast {t.kind}" class:bumped={t.bump > 0 && ui.animate} onclick={(ev) => { if (!(ev.target instanceof Element && ev.target.closest('button'))) close(t); }}>
        <span>{t.text}</span>
        {#if t.action}
          <!-- action.cmd: the command whose key does the same, named on the button. -->
          {@const key = t.action.cmd ? keyFor(t.action.cmd) : ''}
          <button class="toast-act" onclick={() => press(t)}>{t.action.label}{#if key}<kbd>{key}</kbd>{/if}</button>
        {/if}
      </div>
    {/key}
  {/each}
</div>

<style>
  .shell {
    display: grid;
    grid-template-columns: var(--cols);
    position: relative; /* a margin would collapse through body and overflow it */
    top: var(--toastbar-h, 0px);
    height: calc(100dvh - var(--modeline-h) - var(--updatebar-h, 0px) - var(--toastbar-h, 0px));
  }
  /* The wide layout: sidebar, grip, list, grip, detail (layout.svelte.js's
     columns()); a hidden pane leaves a rail, and fullscreen shows only the
     focused pane. */
  @media (min-width: 901px) {
    .shell > * {
      grid-row: 1;
    }
    .side,
    .rail-side {
      grid-column: 1;
    }
    .grip-side {
      grid-column: 2;
    }
    .list,
    .rail-list {
      grid-column: 3;
    }
    .grip-list {
      grid-column: 4;
    }
    .detail {
      grid-column: 5;
    }
    .shell.full > * {
      grid-column: 1;
    }
    .gone,
    .shell.full :is(.rail, .grip) {
      display: none;
    }
    .shell.full .detail {
      border-left: 0;
    }
  }
  .grip {
    position: relative;
    z-index: 6;
    width: 9px;
    margin-left: -4px;
    cursor: col-resize;
    touch-action: none;
  }
  .grip::after {
    content: '';
    position: absolute;
    inset: 0 3px;
    background: var(--accent);
    opacity: 0;
    transition: opacity 0.12s;
  }
  .grip:hover::after,
  .grip.active::after {
    opacity: 0.55;
  }
  .grip.shut {
    cursor: e-resize;
  }
  .shell.dragging {
    cursor: col-resize;
    user-select: none;
  }
  .rail {
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 18px 0 12px;
    border: 0;
    border-right: 1px solid var(--line);
    background: var(--panel);
    color: var(--faint);
    font: inherit;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    cursor: pointer;
  }
  .rail span {
    margin: auto 0;
    writing-mode: vertical-rl;
  }
  .rail:hover {
    background: var(--sunken);
    color: var(--text);
  }
  /* The pane keys act on, once the keyboard is in use. */
  .focused {
    box-shadow: inset 0 2px 0 var(--accent);
  }
  .side {
    border-right: 1px solid var(--line);
    background: var(--panel);
    overflow: auto;
  }
  .list {
    overflow: auto;
    min-width: 0;
  }
  .detail {
    border-left: 1px solid var(--line);
    background: var(--panel);
    overflow: auto;
    min-width: 0;
  }
  .scrim {
    display: none;
  }
  .settings-page {
    padding: max(12px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 24px 40px;
    max-width: 640px;
  }
  .settings-page h1 {
    margin: 8px 0 4px;
    font-size: 21px;
    letter-spacing: -0.015em;
  }
  .lede {
    margin: 0 0 16px;
    font-size: 13px;
  }
  .placeholder {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 4px;
    padding: 40px;
    color: var(--muted);
    text-align: center;
  }
  .placeholder p {
    margin: 6px 0 0;
    max-width: 420px;
  }
  .keys {
    font-size: 12px;
  }
  kbd {
    font-family: var(--mono);
    font-size: 11px;
    padding: 1px 5px;
    border-radius: 4px;
    border: 1px solid var(--line-strong);
    background: var(--sunken);
  }
  .toasts {
    position: fixed;
    bottom: calc(max(16px, env(safe-area-inset-bottom)) + var(--modeline-h) + var(--updatebar-h, 0px));
    left: 50%;
    transform: translateX(-50%);
    display: flex;
    flex-direction: column;
    gap: 8px;
    z-index: 50;
    width: min(520px, calc(100vw - 24px));
    transition: bottom 0.15s ease-out;
    pointer-events: none; /* the gaps between toasts pass taps through */
  }
  /* A wide screen: the bottom-left corner, over the sidebar's quiet foot,
     not the middle of the window, where they would sit over what you read
     and climb high above a tall message box. */
  .toasts.corner {
    left: 16px;
    transform: none;
    width: min(400px, calc(100vw - 32px));
  }
  /* A phone: a strip across the top that the page makes room for. */
  .toasts.docked {
    top: 0;
    bottom: auto;
    left: 0;
    transform: none;
    width: 100%;
    gap: 0;
    transition: none;
  }
  .toasts.docked.shown {
    padding-top: env(safe-area-inset-top);
    background: var(--text);
  }
  .toasts.docked .toast {
    border-radius: 0;
    box-shadow: none;
    animation: none;
  }
  .toasts.docked .toast + .toast {
    border-top: 1px solid rgb(255 255 255 / 0.2);
  }
  .toasts > :global(*) {
    pointer-events: auto;
    cursor: default;
  }
  .toast {
    padding: 10px 14px;
    border-radius: 10px;
    background: var(--text);
    color: var(--panel);
    box-shadow: var(--shadow);
    font-size: 13px;
    white-space: pre-wrap;
    animation: rise 0.18s ease-out;
  }
  .toast {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .toast > span {
    flex: 1;
  }
  .toast-act {
    flex: none;
    border: 1px solid currentColor;
    border-radius: 7px;
    background: transparent;
    color: inherit;
    font: inherit;
    font-weight: 600;
    padding: 3px 10px;
    cursor: pointer;
  }
  /* On the toast's own colour, not the page's: the page's kbd background
     would sit under white text. */
  .toast-act kbd {
    margin-left: 7px;
    padding: 0 5px;
    border: 1px solid currentColor;
    border-radius: 4px;
    background: rgb(255 255 255 / 0.18);
    color: inherit;
    font: 600 11px/16px var(--mono);
  }
  .toast.error {
    background: var(--blocked);
    color: #fff;
  }
  .toast.ok {
    background: var(--ok);
    color: #fff;
  }
  .toast.bumped {
    animation: bump 0.35s ease-out;
  }
  @keyframes bump {
    40% {
      transform: scale(1.06);
    }
  }
  @keyframes rise {
    from {
      transform: translateY(6px);
      opacity: 0;
    }
  }

  /* Phone and narrow windows: one column; the item opens over the list. */
  @media (max-width: 900px) {
    .shell {
      grid-template-columns: 1fr;
    }
    .rail,
    .grip {
      display: none;
    }
    .side {
      position: fixed;
      inset: 0 auto 0 0;
      width: min(300px, 84vw);
      z-index: 30;
      transform: translateX(-100%);
      transition: transform 0.2s ease;
      box-shadow: var(--shadow);
    }
    .side.open {
      transform: none;
    }
    .scrim {
      display: block;
      position: fixed;
      inset: 0;
      z-index: 25;
      border: 0;
      background: #00000055;
    }
    .detail {
      display: none;
    }
    .shell.has-item .detail {
      display: block;
      position: fixed;
      /* Clear of the docked toasts above and the bars below. */
      inset: var(--toastbar-h, 0px) 0 calc(var(--modeline-h) + var(--updatebar-h, 0px)) 0;
      z-index: 20;
      border: 0;
      animation: slide 0.18s ease-out;
    }
    .placeholder {
      display: none;
    }
  }
  @keyframes slide {
    from {
      transform: translateX(32px);
    }
  }
</style>
