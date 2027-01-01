<script>
  // Paused agents, on every machine (api/pauses): those the user paused and
  // those agent-quotas paused for the quota reserve. A paused agent's paused
  // subagents are listed in its card. Each can be resumed now, given another
  // end, or let go without a message. Under a node, only those working there.
  import { endPauses, openPause, pauses } from '../lib/pauses.svelte.js';
  import { dueAt, families, spanText, untilText } from '../lib/pausetree.js';
  import { accountName } from '../lib/quotatime.js';
  import { href } from '../lib/route.svelte.js';
  import { short } from '../lib/format.js';
  import { off, BUSY } from '../lib/why.js';

  let { path = '', collapsed = false, count = $bindable(0) } = $props();
  let now = $state(Date.now());

  const inScope = (p) => !p.outside && (!path || (p.scopes ?? []).some((sc) => sc === path || sc.startsWith(path + '/')));
  const list = $derived(pauses.list.filter(inScope));
  const cards = $derived(families(list));
  $effect(() => {
    count = list.length;
  });
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 30_000);
    return () => clearInterval(t);
  });

  const home = (p) => p.nodes?.[0] ?? p.scopes?.[0] ?? '';
  const remote = (p) => !!p.host && !!pauses.host && p.host !== pauses.host;
  const name = (p) => p.title || short(p.paseo);
  const busy = $derived(!!pauses.busy);
  const capital = (s) => s.charAt(0).toUpperCase() + s.slice(1);
  function ends(p) {
    if (p.waiting) return 'Its limit is clear again, but its auto-continue is off: it waits for you';
    const left = spanText(dueAt(p.until) - now);
    return capital(untilText(p.until, now)) + (left ? ` (in ${left})` : '');
  }
</script>

{#snippet act(p, subs)}
  <div class="btns">
    <button class="btn small" data-cmd={subs ? 'paused-release' : undefined} data-keys={subs ? undefined : 'none'} {...off('End its pause without a message: it stays idle until something else wakes it', [busy, BUSY])}
      onclick={() => endPauses([p], false)}>Unpause silently</button>
    <button class="btn small" data-cmd={subs ? 'paused-change' : undefined} data-keys={subs ? undefined : 'none'} {...off('Change when its pause ends', [busy, BUSY])}
      onclick={() => openPause(p)}>Change…</button>
    {#if subs?.length}
      <button class="btn small" data-cmd="paused-resume-all" {...off('End the pauses of this agent and of its subagents here, and tell each to carry on, parents first', [busy, BUSY])}
        onclick={() => endPauses([p, ...subs], true)}>Resume all {subs.length + 1}</button>
    {/if}
    <button class="btn small primary" data-cmd={subs ? 'paused-resume' : undefined} data-keys={subs ? undefined : 'none'} {...off('End its pause now and tell it to carry on', [busy, BUSY])}
      onclick={() => endPauses([p], true)}>{pauses.busy === p.paseo ? 'Resuming…' : 'Resume now'}</button>
  </div>
{/snippet}

<div class="rows" class:hidden={collapsed} data-context="paused">
  {#each cards as { top: p, subs } (p.paseo)}
    <div class="p" data-scope>
      {#if home(p)}
        <a class="title" data-cmd="paused-open-node" href={href({ path: home(p), item: '' })} title={`${name(p)}: open its node ${home(p)}`}>{name(p)}</a>
      {:else}
        <strong class="title" title={p.title}>{name(p)}</strong>
      {/if}
      <div class="meta faint">
        {#if remote(p)}<span class="host" title={`It runs on ${p.host}: its buttons run there, through the desk sync`}>on {p.host}</span>{/if}
        <span>{accountName(p)}</span>
        <span>paused {now - new Date(p.at).getTime() >= 60000 ? spanText(now - new Date(p.at).getTime()) + ' ago' : 'just now'} by {p.why === 'reserve' ? 'the quota reserve' : 'you'}</span>
        {#if p.parent}<span>parent {p.parent.title || short(p.parent.paseo)}</span>{/if}
      </div>
      <div class="ends">{ends(p)}</div>
      {#if p.detail}<div class="meta faint">{p.detail}</div>{/if}
      {@render act(p, subs)}
      {#if subs.length}
        <div class="subs">
          {#each subs as c (c.paseo)}
            <details class="sub" style:--depth={c.depth - 1}>
              <summary><span class="name" title={c.title}>{name(c)}</span><span class="faint until">{c.waiting ? 'waits for you' : untilText(c.until, now)}</span></summary>
              {@render act(c, null)}
            </details>
          {/each}
        </div>
      {/if}
    </div>
  {/each}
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
  .p {
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-left: 3px solid var(--default);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 14px;
    font-weight: 700;
    color: inherit;
    text-decoration: none;
  }
  a.title:hover {
    color: var(--accent);
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 12px;
    font-size: 12.5px;
  }
  .host {
    color: var(--accent);
    font-weight: 600;
  }
  .ends {
    font-size: 13px;
    font-weight: 600;
  }
  .btns {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
  }
  .subs {
    border-top: 1px solid var(--line);
    padding-top: 6px;
  }
  .sub {
    padding-left: calc(var(--depth) * 16px);
    font-size: 13px;
  }
  .sub summary {
    cursor: pointer;
    padding: 4px 0;
  }
  .until {
    margin-left: 10px;
    font-size: 12.5px;
  }
  .sub .btns {
    padding: 4px 0 8px;
  }
</style>
