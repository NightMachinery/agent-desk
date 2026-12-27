<script module>
  // The agents as last read, for the next "@@" to show at once.
  let last = /** @type {import('../lib/mention.js').Agent[] | null} */ (null);
  let lastHost = '';
</script>

<script>
  // The list "@@" opens in a text box (lib/mention.js): the agents on every
  // machine, the most recently active first. Words after it narrow the
  // list; ↑ and ↓ (or Ivy's C-n and C-p) move, Enter or Tab puts the
  // agent's id in place of the "@@…", Escape closes the list. A tap picks
  // without moving the focus, which would shift a docked box on a phone.
  //
  // el: the text box (a textarea or a one-line input); node and paseo: whom
  // the box writes to, who is listed but never first.
  import { tick } from 'svelte';
  import { get } from '../lib/api.js';
  import { ageText } from '../lib/format.js';
  import { agentLabel, findMention, insertion, nodesShown, pickAgents, projectShown } from '../lib/mention.js';

  let { el, node = '', paseo = '' } = $props();
  const uid = $props.id();
  const SHOWN = 60; // rows drawn; typing narrows the rest

  let mention = $state.raw(/** @type {import('../lib/mention.js').Mention | null} */ (null));
  let closed = $state(-1); // where the "@@" is that Escape closed the list of
  let agents = $state.raw(/** @type {import('../lib/mention.js').Agent[] | null} */ (null));
  let host = $state('');
  let error = $state('');
  let reading = $state(false);
  let now = $state(0);
  let chosen = $state(''); // the id of the selected row; '' for the first
  let listEl = $state();
  let place = $state({ left: 0, top: 0, width: 0, max: 0, above: true });

  const active = $derived(!!mention && mention.start !== closed);
  const query = $derived(mention?.query ?? '');
  const mine = (a) => (paseo ? a.id === paseo : !!node && !!a.nodes?.includes(node));
  const found = $derived(active && agents ? pickAgents(agents, query, mine) : []);
  const rows = $derived(found.slice(0, SHOWN));
  // Several words that match nothing are a sentence, not a search.
  const open = $derived(active && (rows.length > 0 || !/\s/.test(query)));
  const index = $derived(Math.max(0, rows.findIndex((a) => a.id === chosen)));

  // Read once for each "@@": what was read last shows at once, then the
  // fresh list, and the rows hold still from there on.
  $effect(() => {
    if (!active) return;
    let stopped = false;
    agents = last;
    host = lastHost;
    error = '';
    reading = true;
    now = Date.now();
    const take = (r) => {
      if (stopped) return;
      agents = last = r.agents;
      host = lastHost = r.host;
      error = (r.errors ?? []).map((e) => `${e.host}: ${e.message}`).join('; ');
      now = Date.now();
    };
    void (async () => {
      try {
        const first = last ? { loading: true } : await get('agents');
        if (first.agents) take(first);
        if (first.loading && !stopped) take(await get('agents', { wait: 1 }));
      } catch (err) {
        if (!stopped) error = err.message;
      } finally {
        if (!stopped) reading = false;
      }
    })();
    return () => (stopped = true);
  });

  // The text or the caret moved: is it in a "@@…"?
  function look() {
    const at = el && document.activeElement === el && el.selectionStart === el.selectionEnd ? findMention(el.value, el.selectionStart) : null;
    if (!at) closed = -1;
    if (at?.start !== mention?.start || at?.query !== mention?.query) chosen = '';
    // The same mention keeps its object, so nothing is worked out again.
    if (at?.start !== mention?.start || at?.end !== mention?.end || at?.query !== mention?.query) mention = at;
  }

  function pick(a) {
    look(); // a key can land before the list has caught up with the text
    if (!a || !mention) return;
    const { start, end } = mention;
    const id = insertion(el.value, mention, a.id);
    // The browser's own editing path, so undo works and the box's binding
    // sees an input.
    el.focus({ preventScroll: true });
    el.setSelectionRange(start, end);
    if (!document.execCommand('insertText', false, id)) {
      el.setRangeText(id, start, end, 'end');
      el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText' }));
    }
    mention = null;
  }

  function keydown(e) {
    // ⌘/Ctrl+Enter still sends.
    if (!open || e.isComposing || e.metaKey || e.altKey || (e.key === 'Enter' && (e.ctrlKey || e.shiftKey))) return;
    const k = (e.ctrlKey ? 'C-' : '') + e.key;
    const n = rows.length;
    const to = (i) => n && (chosen = rows[(i + n) % n].id);
    if (['Escape', 'C-g', 'C-['].includes(k)) closed = mention?.start ?? -1;
    else if (!n) return; // nothing to pick: the box keeps its keys
    else if (['ArrowDown', 'C-n', 'C-j'].includes(k)) to(index + 1);
    else if (['ArrowUp', 'C-p', 'C-k'].includes(k)) to(index - 1);
    else if (k === 'Enter' || (k === 'Tab' && !e.shiftKey)) pick(rows[index]);
    else return;
    e.preventDefault();
    e.stopImmediatePropagation();
  }

  $effect(() => {
    const box = el;
    if (!box) return;
    // A box taken off the page loses the focus in the middle of the update
    // that removes it, when nothing may change yet.
    const blur = () => queueMicrotask(() => box.isConnected && look());
    const opts = { capture: true };
    box.dataset.mention = ''; // for the command that types "@@" (keymap.js)
    box.addEventListener('keydown', keydown, opts);
    box.addEventListener('input', look);
    box.addEventListener('focus', look);
    box.addEventListener('blur', blur);
    document.addEventListener('selectionchange', look);
    box.addEventListener('selectionchange', look); // where only the box gets it
    return () => {
      box.removeEventListener('keydown', keydown, opts);
      box.removeEventListener('input', look);
      box.removeEventListener('focus', look);
      box.removeEventListener('blur', blur);
      document.removeEventListener('selectionchange', look);
      box.removeEventListener('selectionchange', look);
    };
  });

  // Over the box, or under it where there is more room, within what a
  // phone's keyboard leaves of the page.
  function put() {
    if (!el) return;
    const r = el.getBoundingClientRect();
    const v = window.visualViewport;
    const top = v?.offsetTop ?? 0;
    const bottom = top + (v?.height ?? window.innerHeight);
    const over = r.top - top - 10;
    const under = bottom - r.bottom - 10;
    const above = over >= Math.min(260, under) || over >= under;
    const width = Math.min(Math.max(r.width, 300), 560, window.innerWidth - 16);
    place = {
      left: Math.max(8, Math.min(r.left, window.innerWidth - width - 8)),
      top: above ? r.top - 4 : r.bottom + 4,
      width,
      max: Math.max(80, Math.min(340, above ? over : under)),
      above,
    };
  }
  $effect(() => {
    if (!open) return;
    put();
    const watch = new ResizeObserver(put);
    watch.observe(el);
    const v = window.visualViewport;
    window.addEventListener('scroll', put, true);
    window.addEventListener('resize', put);
    v?.addEventListener('resize', put);
    v?.addEventListener('scroll', put);
    el.setAttribute('aria-controls', `${uid}-list`);
    return () => {
      watch.disconnect();
      window.removeEventListener('scroll', put, true);
      window.removeEventListener('resize', put);
      v?.removeEventListener('resize', put);
      v?.removeEventListener('scroll', put);
      el?.removeAttribute('aria-controls');
      el?.removeAttribute('aria-activedescendant');
    };
  });
  $effect(() => {
    if (!open || !rows.length) return;
    el.setAttribute('aria-activedescendant', `${uid}-${index}`);
    void tick().then(() => listEl?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }));
  });

  // Under <body>, as a Sheet: a docked box would trap its z-index.
  function portal(el) {
    document.body.append(el);
    return () => el.remove();
  }

  const about = (a) => [mine(a) && 'this agent', ageText(a.at, now), projectShown(a), a.host !== host && a.host, a.id.slice(0, 8)].filter(Boolean).join(' · ');
</script>

{#if open}
  <!-- A press keeps the focus in the text box. -->
  <div class="mention" class:above={place.above} style:left="{place.left}px" style:top="{place.top}px" style:width="{place.width}px" style:max-height="{place.max}px"
    role="presentation" onmousedown={(e) => e.preventDefault()} {@attach portal}>
    <div class="rows" id="{uid}-list" role="listbox" aria-label="Agents: pick one to insert its id" bind:this={listEl}>
      {#each rows as a, i (a.id)}
        {@const label = agentLabel(a)}
        {@const nodes = nodesShown(a, query)}
        <button data-keys="none" type="button" role="option" tabindex="-1" id="{uid}-{i}" class="agent" aria-selected={i === index} onclick={() => pick(a)}>
          <span class="top"><span class="name">{label}</span>{#if a.status}<span class="status" class:warn={a.status === 'waiting on you'} class:err={a.status === 'failed'} class:run={a.status === 'running'}>{a.status}</span>{/if}</span>
          <span class="about">{about(a)}</span>
          {#if a.workspace && a.workspace !== label}<span class="more"><span class="what">workspace</span> {a.workspace}</span>{/if}
          {#if nodes.length}<span class="more"><span class="what">desk</span> {nodes.join(', ')}</span>{/if}
        </button>
      {/each}
      {#if !rows.length}<div class="none">{reading && !agents ? 'Reading the agents…' : error && !agents?.length ? error : 'No matching agent'}</div>{/if}
      {#if found.length > rows.length}<div class="none">{found.length - rows.length} more: type to narrow</div>{/if}
      {#if error && rows.length}<div class="none">{error}</div>{/if}
    </div>
  </div>
{/if}

<style>
  .mention {
    position: fixed;
    z-index: 70; /* over a sheet (50) and the update bar (60) */
    display: flex;
    background: var(--panel);
    border: 1px solid var(--line-strong);
    border-radius: 10px;
    box-shadow: var(--shadow);
    overflow: hidden;
  }
  .mention.above {
    transform: translateY(-100%);
  }
  .rows {
    flex: 1;
    min-width: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px;
  }
  .agent {
    display: flex;
    flex-direction: column;
    gap: 1px;
    width: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: 7px;
    background: none;
    text-align: left;
    font-size: 13px;
    scroll-margin: 4px;
  }
  .agent:hover {
    background: var(--sunken);
  }
  .agent[aria-selected='true'] {
    background: var(--sunken);
    box-shadow: inset 3px 0 0 var(--accent);
  }
  .top {
    display: flex;
    gap: 8px;
    align-items: baseline;
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 550;
  }
  .status {
    font-size: 11.5px;
    color: var(--muted);
    white-space: nowrap;
  }
  .run {
    color: var(--ok);
  }
  .warn,
  .err {
    color: var(--blocked);
  }
  .about,
  .more,
  .none {
    font-size: 12px;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .what {
    color: var(--faint);
  }
  .none {
    padding: 6px 8px;
  }
  @media (pointer: coarse) {
    .agent {
      padding: 9px 10px;
    }
  }
</style>
