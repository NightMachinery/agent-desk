<script>
  // Stopped agents (api/quota), one section per why: Out of quota, the
  // Paseo agents stopped at a usage limit ([quota] stopped_command), and
  // Stopped by an error (why "error"), those whose last turn failed, with
  // the error (a login error marked: only the user can log the account in).
  // What can be done about each: let it resume when its quota returns, tell
  // it to carry on now (an error), ask its parent to hand its role to
  // another agent, or start a new agent to take over from it. Under a node,
  // only the agents working there (any of their own nodes, else an
  // ancestor's) are listed.
  // Several can be selected (checkboxes in the list's Select mode, or
  // ⌘/Ctrl-click a card) to copy their Paseo ids, one per line.
  // Every machine's stopped agents are listed: another machine's (a.host is
  // not data.host) say where they run, and their buttons run there, relayed
  // over the desk sync; what each machine can do is data.machines[host].
  // Out of quota only: a care-taker (CaretakerDialog) can cover the picked
  // agents, or one, until their quota returns; a card under care names it.
  import { accountName, seatState, retryText } from '../lib/quotatime.js';
  import { SvelteSet } from 'svelte/reactivity';
  import CopyIds from './CopyIds.svelte';
  import CacheControl from './CacheControl.svelte';
  import ReplaceDialog from './ReplaceDialog.svelte';
  import CaretakerDialog from './CaretakerDialog.svelte';
  import LoginDialog from './LoginDialog.svelte';
  import { canCare, caretakerName, quotaBack } from '../lib/caretaker.js';
  import { archiveAgent } from '../lib/agents.js';
  import { sel } from '../lib/select.svelte.js';
  import { get, post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { copy, short } from '../lib/format.js';
  import { off, BUSY } from '../lib/why.js';
  import { failed } from '../lib/errors.svelte.js';
  import { href } from '../lib/route.svelte.js';
  import { openCodex } from '../lib/codex.svelte.js';
  import { openPause, pauseOf, pauses } from '../lib/pauses.svelte.js';

  let { why = 'quota', stamp = '', path = '', collapsed = false, count = $bindable(0), hiddenCount = $bindable(0) } = $props();
  const failedHere = $derived(why === 'error');
  let data = $state(/** @type {any} */ ({ agents: [], profiles: [], host: '', machines: {} }));
  let busy = $state('');
  let replacing = $state(null); // the agent the Replace dialog is open for
  let loggingIn = $state(null); // the agent the Log in dialog is open for
  let caring = $state(/** @type {any[] | null} */ (null)); // the agents the Care-taker dialog is open for
  let showDismissed = $state(false);
  let revision = 0;
  let loadSeq = 0;

  const remote = (a) => !!a.host && !!data.host && a.host !== data.host;
  /** What the agent's machine offers: auto_continue, launch_ready, profiles. */
  const machine = (a) => data.machines?.[a.host] ?? data;
  const inScope = (a) => !path || (a.scopes ?? []).some((sc) => sc === path || sc.startsWith(path + '/'));
  // The card names its desk nodes, each a link to its page, leaving out
  // this page's node; its title links to the first.
  const nodes = (a) => a.nodes ?? [];
  // Where its role is: its own first node, else the nearest ancestor's it
  // works under. The title and the parent link there.
  const home = (a) => nodes(a)[0] ?? (a.scopes ?? [])[0] ?? '';
  const nodeHref = (p) => href({ path: p, item: '' });
  const scoped = $derived((data.agents ?? []).filter((a) => (a.why || 'quota') === why && inScope(a) && !pauseOf(a.paseo)));
  const dismissed = $derived(scoped.filter((a) => a.dismissed).length);
  const shown = $derived(scoped.filter((a) => !!a.dismissed === (showDismissed && dismissed > 0)));
  $effect(() => {
    count = scoped.length - dismissed;
    hiddenCount = dismissed;
  });

  const picked = new SvelteSet(); // Paseo ids
  let anchor = '';
  const picking = $derived(sel.mode || picked.size > 0);
  const shownIds = $derived(shown.map((a) => a.paseo));
  const allPicked = $derived(shownIds.length > 0 && shownIds.every((x) => picked.has(x)));
  // Leaving the list's Select mode clears these too; agents that leave the
  // list leave the selection.
  let wasMode = false;
  $effect(() => {
    if (wasMode && !sel.mode) picked.clear();
    wasMode = sel.mode;
  });
  $effect(() => {
    for (const x of [...picked]) if (!shownIds.includes(x)) picked.delete(x);
  });
  function pick(id, shift = false) {
    const a = shownIds.indexOf(anchor);
    const b = shownIds.indexOf(id);
    if (shift && a >= 0 && b >= 0) {
      const on = !picked.has(id) || picked.has(anchor);
      for (const x of shownIds.slice(Math.min(a, b), Math.max(a, b) + 1)) on ? picked.add(x) : picked.delete(x);
    } else if (picked.has(id)) picked.delete(id);
    else picked.add(id);
    anchor = id;
  }
  function pickAll() {
    if (allPicked) picked.clear();
    else shownIds.forEach((x) => picked.add(x));
  }
  async function copyPicked() {
    const ids = shownIds.filter((x) => picked.has(x));
    if (await copy(ids.join('\n'))) toast(`Copied ${ids.length} Paseo id${ids.length === 1 ? '' : 's'}, one per line.`, 'ok');
    else toast('Could not copy: the browser refused the clipboard.', 'error');
  }
  // The picked agents a care-taker can cover; the card's button opens for
  // them when its own agent is among them, else for its agent alone.
  const pickedCare = $derived(shown.filter((a) => picked.has(a.paseo) && canCare(a, machine(a))));
  function openCare(a = null) {
    caring = !a || (picked.has(a.paseo) && pickedCare.some((x) => x.paseo === a.paseo)) ? pickedCare : [a];
  }
  // Each ward's machine has its own presets; the dialog offers them all.
  const carePresets = (wards) => [...new Set(wards.flatMap((a) => machine(a).profiles ?? []))];
  async function release(a) {
    if (busy) return;
    const name = a.title || short(a.paseo);
    if (!window.confirm(`End the care of ${name}?\n\nIts care-taker (“${caretakerName(a.care)}”) stops covering it. Its care log waits for it and reaches it when it wakes.`)) return;
    await act(a, 'caretaker-release', 'Ended its care.');
  }
  const localTime = (iso) => (iso ? new Date(iso).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }) : '');

  function cardClick(e, a) {
    if (!(e.metaKey || e.ctrlKey || (picking && e.shiftKey))) return;
    if (e.target.closest('button, a, input, label, select, .menu')) return;
    e.preventDefault();
    pick(a.paseo, e.shiftKey);
  }

  async function load(fresh = false) {
    const seq = ++loadSeq;
    const started = revision;
    try {
      const result = await get('quota', { fresh: fresh ? 1 : '' });
      if (seq === loadSeq && started === revision && !busy.startsWith('dismiss:')) data = result;
    } catch {
      // Keep the last list available while the connection recovers.
    }
  }

  function setHidden(ids, hidden) {
    data.agents = data.agents.map((agent) => ids.has(agent.paseo) ? { ...agent, dismissed: hidden } : agent);
  }

  async function dismiss(ids, hidden) {
    if (!ids.length || busy) return;
    const targets = new Set(ids);
    const activity = Object.fromEntries(data.agents.filter((a) => targets.has(a.paseo)).map((a) => [a.paseo, a.last_active || '']));
    busy = 'dismiss:' + ids[0];
    revision++;
    setHidden(targets, hidden);
    try {
      await post('quota', { action: hidden ? 'dismiss' : 'undismiss', targets: ids, quota_activity: activity });
      const suffix = ids.length === 1 ? '.' : ` ${ids.length} agents.`;
      toast((hidden ? 'Dismissed' : 'Restored') + suffix, 'ok', 6000);
      if (!dismissed) showDismissed = false;
    } catch (err) {
      setHidden(targets, !hidden);
      failed(err);
    } finally {
      revision++;
      busy = '';
    }
  }
  $effect(() => {
    stamp; // reload when the desk changes, every minute, and as pauses start and end
    pauses.list.length;
    load();
    const t = setInterval(load, 60_000);
    return () => clearInterval(t);
  });

  // The row leaves at once; the list the server serves next leaves the
  // archived agent out too, without making the list again.
  async function archive(a) {
    if (busy) return;
    busy = a.paseo + 'archive';
    try {
      if (!(await archiveAgent(a.paseo, a.title, a.host))) return;
      revision++;
      data.agents = data.agents.filter((x) => x.paseo !== a.paseo);
    } finally {
      busy = '';
    }
    load();
  }

  async function act(a, action, label, profile = '') {
    busy = a.paseo + action;
    try {
      const res = await post('quota', { action, id: a.paseo, profile, host: a.host });
      toast(res.note || label, 'ok', 6000);
      await load(true);
    } catch (err) {
      failed(err);
    } finally {
      busy = '';
    }
  }
  // Re-render the reset countdown every half minute.
  let now = $state(Date.now());
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 30000);
    return () => clearInterval(t);
  });
  const ago = (iso) => {
    if (!iso) return '';
    const m = Math.round((Date.now() - new Date(iso)) / 60000);
    return m < 60 ? `${m}m ago` : m < 1440 ? `${Math.round(m / 60)}h ago` : `${Math.round(m / 1440)}d ago`;
  };
</script>

<div class="rows" class:hidden={collapsed} data-context="quota">
  {#if picking && shown.length}
    <div class="selbar">
      <button data-keys="none" class="btn small ghost" onclick={pickAll}>{allPicked ? 'Deselect all' : 'Select all'}</button>
      <span class="faint">{picked.size} selected</span>
      <button class="btn small" data-copy data-cmd="quota-copy-ids" onclick={copyPicked}
        {...off("Copy the selected agents' Paseo ids, one per line", [!picked.size, 'Select agents first'])}>Copy Paseo IDs</button>
      <button data-keys="none" class="btn small" {...off(undefined, [!picked.size, 'Select agents first'], [busy, BUSY])} onclick={() => dismiss(shownIds.filter((id) => picked.has(id)), !showDismissed)}>
        {showDismissed ? 'Undismiss selected' : 'Dismiss selected'}
      </button>
      {#if !failedHere}
        <button class="btn small" data-cmd="quota-caretaker" onclick={() => openCare()}
          {...off('Start one care-taker for the selected agents: it covers their urgent and routine work until their quota returns (prompt: caretaker.md)',
            [!picked.size, 'Select agents first'],
            [!pickedCare.length, 'None of the selected agents can get a care-taker: each is covered already, has its quota back, or its machine cannot start agents'],
            [busy, BUSY])}>Care-taker…</button>
      {/if}
      {#if picked.size && !sel.mode}
        <button data-keys="none" class="icon" title="Clear the selection" aria-label="Clear the selection" onclick={() => picked.clear()}>
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" /></svg>
        </button>
      {/if}
    </div>
  {/if}
  {#each shown as a (a.paseo)}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="q" data-scope class:failed={failedHere} class:faded={a.dismissed} class:picked={picked.has(a.paseo)} onclick={(e) => cardClick(e, a)}>
      <div class="top">
        {#if picking}
          <input type="checkbox" class="pickbox" checked={picked.has(a.paseo)} aria-label={`Select ${a.title || short(a.paseo)}`}
            onclick={(e) => pick(a.paseo, e.shiftKey)} />
        {/if}
        {#if home(a)}
          <a class="title" data-cmd="quota-open-node" href={nodeHref(home(a))} title={`${a.title || a.paseo}: open its node ${home(a)}`}>{a.title || short(a.paseo)}</a>
        {:else}
          <strong class="title" title={a.title}>{a.title || short(a.paseo)}</strong>
        {/if}
        <div class="tools">
          <CopyIds paseo={a.paseo} keys={false} />
          {#if a.dismissed}
            <button data-keys="none" class="icon" {...off('Show it again', [busy, BUSY])} onclick={() => dismiss([a.paseo], false)}>
              <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8a5 5 0 1 0 1.5-3.5M3 2.5V5h2.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /></svg>
            </button>
          {:else}
            <button class="icon" data-cmd="quota-dismiss" {...off('Dismiss: hide it until it runs and stops again', [busy, BUSY])} onclick={() => dismiss([a.paseo], true)}>
              <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" /></svg>
            </button>
          {/if}
        </div>
      </div>
      <div class="meta faint">
        {#if remote(a)}<span class="host" title={`It runs on ${a.host}: its buttons run there, through the desk sync`}>on {a.host}</span>{/if}
        <span title={`Paseo provider ${a.provider}${a.seat?.account ? `, account ${a.seat.account}` : ''}${a.seat?.label ? ` (${a.seat.label})` : ''}`}>{accountName(a)}</span>
        {#if a.last_active}<span>stopped {ago(a.last_active)}</span>{/if}
        {#if retryText(a.retry, now)}<span class="seat" class:ok={!a.retry.stopped} title={`agent-quotas resumes it from this error by itself${a.retry.message ? `: ${a.retry.message}` : ''}`}>{retryText(a.retry, now)}</span>{/if}
        {#if a.parent}<span>parent {#if !nodes(a).length && home(a)}<a href={nodeHref(home(a))} title={`Open the node it works under: ${home(a)}`}>{a.parent.title || short(a.parent.paseo)}</a>{:else}{a.parent.title || short(a.parent.paseo)}{/if}{#if a.parent.stopped}&nbsp;(out of quota too){/if}</span>{/if}
        {#if a.children.length}<span>{a.children.length} subagent{a.children.length > 1 ? 's' : ''}{#if a.children.some((c) => c.stopped)}, {a.children.filter((c) => c.stopped).length} out of quota{/if}</span>{/if}
        {#if !failedHere && a.care?.state === 'covering'}<span class="care" title={`Its care-taker has covered it since ${localTime(a.care.since)}: it does this agent's urgent and routine work until its quota returns`}>covered by {caretakerName(a.care)}</span>
        {:else if !failedHere && a.care?.state === 'released'}<span class="care ended" title="Its care ended before its quota returned: its care log reaches it when it wakes">care ended, log waits</span>{/if}
        {#each nodes(a).filter((n) => n !== path) as n (n)}<a class="mono path" href={nodeHref(n)} title={`Open its node ${n}`}>{n}</a>{/each}
      </div>
      {#if !failedHere && seatState(a.seat, now).text}
        {@const st = seatState(a.seat, now)}
        <div class="back" class:ok={st.ok} title={`Account ${a.seat.account}${(a.seat.windows ?? []).length ? ': ' + a.seat.windows.map((w) => `${w.window} ${Math.round(w.used)}% used`).join(', ') : ''}`}>
          <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.2" fill="none" stroke="currentColor" stroke-width="1.6" /><path d="M8 4.8V8l2.2 1.6" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
          <span>{st.text.charAt(0).toUpperCase() + st.text.slice(1)}{#if st.detail}<span class="why">{st.detail}</span>{/if}</span>
        </div>
      {/if}
      {#if a.error}
        <div class="err">{#if a.login}<span class="login" title="The account is logged out, or its login expired: press Log in…, then Resume">logged out</span>{/if}<span class="mono">{a.error}</span></div>
      {/if}
      <div class="acts">
        {#if !failedHere && machine(a).auto_continue}
          <label class="toggle" title="Send it Continue. when its own quota returns (the auto-continue watcher)">
            <input type="checkbox" checked={a.auto_continue} {...off(undefined, [busy, BUSY])}
              onchange={() => act(a, a.auto_continue ? 'auto-continue-off' : 'auto-continue-on', a.auto_continue ? 'Auto-continue off.' : 'Auto-continue on.')} />
            Auto-continue
          </label>
        {/if}
        {#if !remote(a)}<CacheControl paseo={a.paseo} />{/if}
        <div class="btns">
        {#if failedHere && a.login}
          <button data-cmd="quota-login" class="btn small primary" {...off(`Log ${accountName(a)} in again${remote(a) ? ` on ${a.host}` : ''}: open its sign-in page and paste back the code it gives`, [busy, BUSY])}
            onclick={() => (loggingIn = a)}>Log in…</button>
        {/if}
        {#if failedHere}
          <button data-cmd="quota-resume" class="btn small" class:primary={!a.login} {...off(`Tell it to carry on with the turn that failed${a.login ? ', once its account is logged in again' : ''} (prompt: resume-agent.md)`, [busy, BUSY])}
            onclick={() => act(a, 'resume', 'Told it to carry on.')}>Resume</button>
        {/if}
        {#if String(a.provider ?? '').startsWith('codex')}
          <button data-cmd="codex-accounts" class="btn small" title="The ChatGPT accounts Codex is signed in to on each machine: sign more in, switch the one in use, or turn rotation on" onclick={() => openCodex('accounts')}>Codex accounts…</button>
        {/if}
        <button class="btn small" data-cmd="quota-pause" {...off('Leave it alone until its usage limit resets or a time you pick, with its subagents if you like, then tell it to carry on', [busy, BUSY])}
          onclick={() => openPause(a)}>Pause until reset…</button>
        {#if a.parent && !a.parent.stopped}
          <button data-cmd="quota-ask-parent" class="btn small" {...off(`Message its parent: archive it and give its role to a new subagent${failedHere ? '' : ' on an account with quota left'}, recovering its partial work and minding its own subagents (prompt: reassign-role.md)`, [busy, BUSY])}
            onclick={() => act(a, 'ask-parent', 'Asked its parent.')}>Ask parent to reassign</button>
        {/if}
        <button class="btn small" data-cmd="quota-archive" {...off('Archive it in Paseo: it leaves this list (messaging it from the desk revives it)', [busy, BUSY])}
          onclick={() => archive(a)}>Archive</button>
        {#if machine(a).launch_ready}
          <button class="btn small" data-cmd="quota-replace"
            {...off('Start a new agent on a provider you pick, that recovers its partial work, takes over its role and archives it (prompt: replace-agent.md)', [busy, BUSY])}
            onclick={() => (replacing = a)}>Replace…</button>
        {/if}
        {#if !failedHere && machine(a).launch_ready}
          {#if a.care?.state === 'covering'}
            <button class="btn small" data-cmd="quota-caretaker-release" {...off('End its care: its care-taker stops covering it, and its care log reaches it when it wakes', [busy, BUSY])}
              onclick={() => release(a)}>End care</button>
          {:else}
            <button class="btn small" data-cmd="quota-caretaker-card"
              {...off(`Start a care-taker that covers its urgent and routine work until its quota returns, and logs what it does for it${picked.has(a.paseo) && pickedCare.length > 1 ? ' (with the other selected agents)' : ''} (prompt: caretaker.md)`, [quotaBack(a), 'Its quota is back: it needs no care-taker'], [busy, BUSY])}
              onclick={() => openCare(a)}>Care-taker…</button>
          {/if}
        {/if}
        </div>
      </div>
    </div>
  {/each}
  {#if loggingIn}
    <LoginDialog agent={loggingIn} remote={remote(loggingIn)} onclose={() => { loggingIn = null; load(true); }}
      onresume={() => act(loggingIn, 'resume', 'Told it to carry on.')} />
  {/if}
  {#if replacing}
    <ReplaceDialog agent={replacing} presets={machine(replacing).profiles ?? []} remote={remote(replacing)} onclose={() => (replacing = null)} ondone={() => load(true)} />
  {/if}
  {#if caring}
    <CaretakerDialog wards={caring} host={data.host} presets={carePresets(caring)}
      onclose={() => { caring = null; load(true); }} />
  {/if}
  {#if dismissed}
    <button data-keys="none" class="more faint" onclick={() => (showDismissed = !showDismissed)}>
      {showDismissed ? 'Hide' : 'Show'} {dismissed} dismissed
    </button>
  {/if}
</div>

<style>
  .hidden {
    display: none !important;
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .q {
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-left: 3px solid var(--accent);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .q.failed {
    border-left-color: var(--blocked);
  }
  .err {
    display: flex;
    gap: 6px;
    align-items: baseline;
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .login {
    flex: none;
    padding: 0 6px;
    border-radius: 999px;
    background: var(--blocked-soft);
    color: var(--blocked);
    font-size: 11px;
    font-weight: 700;
  }
  .q.faded {
    opacity: 0.6;
  }
  .q.picked {
    background: var(--accent-soft);
  }
  .pickbox {
    flex: none;
    margin: 0;
    width: 15px;
    height: 15px;
    accent-color: var(--accent);
    cursor: pointer;
  }
  .selbar {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12.5px;
  }
  .selbar .btn:first-child {
    margin-left: -6px;
  }
  .selbar [data-cmd='quota-copy-ids'] {
    margin-left: auto;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 14px;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }
  .icon {
    display: inline-grid;
    place-items: center;
    width: 26px;
    height: 26px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  .icon:hover:not(:disabled) {
    background: var(--sunken);
    color: var(--text);
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 12px;
    font-size: 12.5px;
    min-width: 0;
  }
  .meta > span {
    white-space: nowrap;
  }
  .meta > a {
    white-space: nowrap;
    color: inherit;
  }
  .meta > a:hover,
  a.title:hover {
    color: var(--accent);
  }
  a.title {
    color: inherit;
    font-weight: 700;
    text-decoration: none;
  }
  .meta .path {
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .back {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 13px;
    font-weight: 600;
    color: var(--blocked);
  }
  .back svg {
    flex: none;
  }
  .back .why {
    margin-left: 8px;
    font-weight: normal;
    color: var(--muted);
    white-space: nowrap;
  }
  .back.ok {
    color: var(--ok);
  }
  .meta .host {
    color: var(--accent);
    font-weight: 600;
  }
  .meta .seat {
    color: var(--blocked);
  }
  .meta .seat.ok {
    color: var(--ok);
  }
  .meta .care {
    color: var(--accent);
    font-weight: 600;
  }
  .meta .care.ended {
    color: inherit;
    font-weight: normal;
    font-style: italic;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    margin-top: 2px;
  }
  .btns {
    /* the buttons go to the right of the toggles, and wrap among
       themselves when the card is too narrow for one line */
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
    align-items: center;
    margin-left: auto;
    min-width: 0;
    max-width: 100%;
  }
  .toggle {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    font-size: 13px;
    cursor: pointer;
  }
  .more {
    align-self: flex-start;
    border: 0;
    background: transparent;
    font: inherit;
    font-size: 12.5px;
    cursor: pointer;
    text-decoration: underline;
    padding: 2px 0;
  }
</style>
