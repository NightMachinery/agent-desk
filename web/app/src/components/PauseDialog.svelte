<script>
  // Pause an agent until its account's window resets, or until a time
  // (lib/pauses.svelte.js opens it; mounted once, in App). agent-quotas
  // interrupts its turn, leaves it alone, and tells it to carry on then.
  // Its subagents are offered too, each with its own box: those with work in
  // hand are ticked, and idle ones, which a pause would only wake later, are
  // folded away. For a paused agent, it changes when the pause ends.
  import { SvelteSet } from 'svelte/reactivity';
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { off } from '../lib/why.js';
  import { short } from '../lib/format.js';
  import { accountName } from '../lib/quotatime.js';
  import { pauseDialog, pauses, pausesChanged } from '../lib/pauses.svelte.js';
  import { branch, clockText, lacking, localInput, resetOf, stateText, subsAtFirst, tickedAtFirst, untilOf, untilText, whenText, windowOf } from '../lib/pausetree.js';
  import Sheet from './Sheet.svelte';

  const agent = /** @type {{paseo: string, title?: string, host?: string}} */ (pauseDialog.agent);

  let tree = $state(/** @type {any[]} */ ([]));
  let loading = $state(true);
  let failed = $state('');
  let pausing = $state(false);
  const picked = new SvelteSet();
  let showIdle = $state(false);
  let kind = $state('weekly');
  let hours = $state(/** @type {number | null} */ (5));
  let at = $state(localInput(new Date(new Date().setHours(33, 0, 0, 0)).getTime())); // tomorrow, 9:00
  let now = $state(Date.now());
  let box = $state(/** @type {any} */ (null));

  const root = $derived(tree[0]);
  const name = $derived(root?.title || agent.title || short(agent.paseo));
  const subs = $derived(tree.slice(1));
  const first = $derived(subsAtFirst(tree));
  const changing = $derived(root?.state === 'paused');
  const idle = $derived(subs.filter((c) => c.state === 'idle' && !picked.has(c.paseo)));
  const shown = $derived(subs.filter((c) => showIdle || !idle.includes(c)));
  const pickedSubs = $derived(subs.filter((c) => picked.has(c.paseo)).length);
  const allSubs = $derived(first.length > 0 && first.every((id) => picked.has(id)));
  const isWindow = $derived(kind === 'weekly' || kind === '5h');
  const without = $derived(isWindow ? lacking(tree, picked, kind) : []);
  const leftRunning = $derived(picked.has(root?.paseo) ? subs.filter((c) => c.state === 'running' && !picked.has(c.paseo)).length : 0);
  const end = $derived(untilOf({ kind, hours, at }, now));
  const names = (list) => list.map((c) => c.title || short(c.paseo)).join(', ');

  async function load() {
    try {
      const res = await post('pauses', { action: 'tree', id: agent.paseo, host: agent.host ?? '' });
      tree = res.agents ?? [];
      picked.clear();
      for (const c of tree) if (tickedAtFirst(tree, c)) picked.add(c.paseo);
      if (root?.seat?.windows?.length && !windowOf(root.seat, 'weekly')) kind = windowOf(root.seat, '5h') ? '5h' : 'hours';
    } catch (err) {
      failed = err.message;
    } finally {
      loading = false;
    }
  }
  load();

  // A subagent's box takes its own subagents along; each can be changed after.
  function toggle(c) {
    const on = !picked.has(c.paseo);
    const ids = c.depth ? [c.paseo, ...branch(tree, c.paseo).filter((id) => !on || first.includes(id))] : [c.paseo];
    for (const id of ids) on ? picked.add(id) : picked.delete(id);
  }
  function toggleSubs() {
    if (allSubs) for (const c of subs) picked.delete(c.paseo);
    else for (const id of first) picked.add(id);
  }
  $effect(() => {
    if (box) box.indeterminate = pickedSubs > 0 && !allSubs;
  });

  const close = () => (pauseDialog.agent = null);

  async function pause(e) {
    e?.preventDefault();
    const sent = untilOf({ kind, hours, at });
    if (pausing || loading || !picked.size || without.length || !sent.until) return;
    pausing = true;
    failed = '';
    try {
      const res = await post('pauses', { action: 'pause', targets: tree.filter((c) => picked.has(c.paseo)).map((c) => c.paseo), host: agent.host ?? '', until: sent.until });
      toast(res.note, 'ok', 6000);
      pausesChanged();
      close();
    } catch (err) {
      failed = err.message;
      pausesChanged();
    } finally {
      pausing = false;
    }
  }

  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 30000);
    return () => clearInterval(t);
  });

  /** What a row says of its agent: its state, account and reset. */
  function about(c) {
    const out = [c.state === 'paused' ? `paused ${untilText(c.until, now)}` : stateText[c.state] ?? c.state, accountName(c)];
    const reset = isWindow ? resetOf(c.seat, kind) : 0;
    if (reset && reset !== resetOf(root?.seat, kind)) out.push(`resets ${clockText(reset, now)}`);
    return out.filter(Boolean);
  }
</script>

{#snippet row(c)}
  <label class="agent" class:off={!picked.has(c.paseo)} style:--depth={Math.max(0, c.depth - 1)}>
    <input type="checkbox" checked={picked.has(c.paseo)} onchange={() => toggle(c)} />
    <span class="name" title={c.title}>{c.title || short(c.paseo)}</span>
    <span class="meta faint">{#each about(c) as t, i (i)}<span>{t}</span>{/each}</span>
  </label>
{/snippet}

<Sheet title={changing ? `Change the pause of ${name}` : `Pause ${name}`} done="" width={540}
  bind:open={() => true, (v) => { if (!v) close(); }}>
  <form onsubmit={pause}>
    <p class="lead">{changing ? 'It stays paused, and is told to carry on at the new time.' : 'Its turn is interrupted now, and it is told to carry on at the time below.'} Until then nothing resumes it by itself. A message from you wakes it and ends the pause.</p>

    <fieldset disabled={pausing}>
      <legend>Until</legend>
      {#each [['weekly', 'Next weekly reset'], ['5h', 'Next 5-hour reset']] as [k, label] (k)}
        <label class="choice">
          <input type="radio" name="until" value={k} bind:group={kind} disabled={!!root?.seat?.windows?.length && !windowOf(root.seat, k)} />
          <span>{label}</span>
          <span class="faint when">{resetOf(root?.seat, k) ? whenText(resetOf(root?.seat, k), now) : root?.seat?.windows?.length && !windowOf(root.seat, k) ? 'its account has none' : ''}</span>
        </label>
      {/each}
      <label class="choice">
        <input type="radio" name="until" value="hours" bind:group={kind} />
        <span>For <input class="input hours" type="number" min="0.5" step="any" bind:value={hours} onfocus={() => (kind = 'hours')} aria-label="Hours" /> hours</span>
        <span class="faint when">{kind === 'hours' && end.until?.at ? clockText(new Date(end.until.at).getTime(), now) : ''}</span>
      </label>
      <label class="choice">
        <input type="radio" name="until" value="at" bind:group={kind} />
        <span>Until <input class="input" type="datetime-local" bind:value={at} onfocus={() => (kind = 'at')} aria-label="Date and time" /></span>
      </label>
      {#if isWindow}<p class="faint note">If the limit resets sooner than scheduled, the pause ends then. Each agent waits for its own account’s reset.</p>{/if}
    </fieldset>

    <fieldset disabled={pausing}>
      <legend>Agents</legend>
      {#if loading}<p class="faint note">Looking for its subagents…</p>{/if}
      {#if root}
        {@render row(root)}
        {#if subs.length}
          {#if first.length}
            <label class="agent all">
              <input type="checkbox" bind:this={box} checked={allSubs} onchange={toggleSubs} />
              <span class="name">Its subagents too</span>
              <span class="meta faint"><span>{pickedSubs} of {first.length} at work</span></span>
            </label>
          {:else}
            <p class="faint note">None of its {subs.length} subagent{subs.length === 1 ? '' : 's'} is at work.</p>
          {/if}
          <div class="tree">{#each shown as c (c.paseo)}{@render row(c)}{/each}</div>
          {#if idle.length || showIdle}
            <button type="button" class="more faint" data-keys="none" onclick={() => (showIdle = !showIdle)}>
              {showIdle ? 'Hide the idle ones' : `Show ${idle.length} idle one${idle.length === 1 ? '' : 's'}: nothing to pause, and a pause would wake them later`}
            </button>
          {/if}
        {/if}
      {/if}
    </fieldset>

    {#if leftRunning}<p class="faint note">{leftRunning === 1 ? 'The subagent left running wakes' : `The ${leftRunning} subagents left running wake`} this agent on finishing; it is then stopped again within about two minutes.</p>{/if}
    {#if without.length}<p class="err">{names(without)}: no {kind === '5h' ? '5-hour' : 'weekly'} limit on {without.length === 1 ? 'its account' : 'their accounts'}. Untick {without.length === 1 ? 'it' : 'them'}, or pick a time.</p>{/if}
    {#if failed}<p class="err">{failed}</p>{/if}

    <footer>
      <button data-cmd="sheet-close" type="button" class="btn" onclick={close}>Cancel</button>
      <button type="submit" class="btn primary" data-keys="none" {...off(undefined, [pausing, 'Wait: pausing'], [loading, 'Wait: looking for its subagents'], [!picked.size, 'Tick at least one agent'], [!!without.length, 'An agent has no such limit'], [!end.until, end.why ?? ''])}>
        {pausing ? 'Pausing…' : changing ? 'Change' : picked.size > 1 ? `Pause ${picked.size} agents` : 'Pause'}
      </button>
    </footer>
  </form>
</Sheet>

<style>
  form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .lead,
  .note {
    margin: 0;
    font-size: 13px;
    line-height: 1.45;
  }
  .lead {
    color: var(--muted);
  }
  .note {
    padding: 4px 10px;
    font-size: 12.5px;
  }
  fieldset {
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
  }
  legend {
    font-size: 11.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--muted);
    margin-bottom: 6px;
    padding: 0;
  }
  .choice,
  .agent {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 10px;
    padding: 6px 10px;
    border-radius: 8px;
    cursor: pointer;
    font-size: 14px;
  }
  .choice:hover,
  .agent:hover {
    background: var(--sunken);
  }
  .choice input[type='radio'],
  .agent input {
    margin: 0;
    accent-color: var(--accent);
  }
  .choice:has(input[type='radio']:disabled) {
    opacity: 0.55;
    cursor: default;
  }
  .choice .input {
    font: inherit;
    font-size: 14px;
    padding: 3px 7px;
    border: 1px solid var(--line-strong);
    border-radius: 7px;
    background: var(--panel);
    color: var(--text);
    width: auto;
    max-width: 100%;
  }
  .choice .hours {
    width: 4.5em;
  }
  .when {
    font-size: 12.5px;
  }
  .tree {
    max-height: 32vh;
    overflow-y: auto;
    padding-left: 22px;
  }
  .tree .agent {
    padding-left: calc(10px + var(--depth) * 18px);
  }
  .agent.off .name {
    color: var(--muted);
  }
  .all .name {
    font-weight: 600;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0 6px;
    font-size: 12px;
  }
  .meta span + span::before {
    content: '·';
    margin-right: 6px;
  }
  .more {
    border: 0;
    background: transparent;
    font: inherit;
    font-size: 12.5px;
    text-align: left;
    text-decoration: underline;
    cursor: pointer;
    padding: 4px 10px 4px 32px;
  }
  .err {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 13px;
    background: var(--blocked-soft);
    color: var(--blocked);
  }
  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  @media (max-width: 480px) {
    .agent {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .agent .meta {
      grid-column: 2;
      justify-content: flex-start;
    }
    .tree {
      padding-left: 8px;
    }
  }
</style>
