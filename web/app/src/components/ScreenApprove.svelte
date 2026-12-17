<script>
  // Approve, Approve at… and Deny for a request for the screen. Detail
  // shows the row above the request and again at its end. Approve at…
  // gives the agent the screen at a later time: one tap on a quick time,
  // or a time typed, taken as its next occurrence (09:30 typed at 22:00 is
  // tomorrow's). Until then the request is never granted unasked, even if
  // you are away; the desk hands it the screen at that time. lastAt, the
  // time the user last approved a request for (on any device), comes back
  // as a one-tap button and fills the time field, so a run of requests is
  // quick to send to the same evening.
  import { tick } from 'svelte';
  import { nextAt, whenLabel } from '../lib/screenat.js';

  /** @type {{ act: (action: string, at?: string) => void, lastAt?: string }} */
  let { act, lastAt = '' } = $props();
  let open = $state(false);
  let hhmm = $state('');
  let now = $state(new Date());
  /** @type {HTMLInputElement | undefined} */
  let field = $state();
  const hm = (/** @type {Date} */ t) => `${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`;
  // The last time approved: that very time while it is still ahead (a
  // later day's included), else its next occurrence.
  const last = $derived.by(() => {
    if (!lastAt) return null;
    const t = new Date(lastAt);
    if (isNaN(t.getTime())) return null;
    return t > now ? t : nextAt(hm(t), now);
  });
  const at = $derived(last && hhmm === hm(last) ? last : hhmm ? nextAt(hhmm, now) : null);
  const quick = $derived.by(() => {
    const plus = (min) => new Date(now.getTime() + min * 60_000);
    return [
      { label: 'In 30 min', at: plus(30) },
      { label: 'In 1 h', at: plus(60) },
      { label: 'In 2 h', at: plus(120) },
    ];
  });
  // Keep "now" current while the page stays open.
  $effect(() => {
    const t = setInterval(() => (now = new Date()), 30_000);
    return () => clearInterval(t);
  });

  async function toggle() {
    open = !open;
    if (!open) return;
    now = new Date();
    const next = new Date(now);
    next.setHours(now.getHours() + 1, 0, 0, 0);
    hhmm = hm(last ?? next);
    await tick();
    field?.focus();
  }
  function approveAt(/** @type {Date | null} */ t) {
    if (!t) return;
    open = false;
    act('grant', t.toISOString());
  }
</script>

<span class="acts">
  <button data-cmd="screen-grant" class="btn small primary" title="Hand it the screen now, or next if another agent holds it; a banner shows while it holds it" onclick={() => act('grant')}>Approve</button>
  {#if last}
    <button data-cmd="screen-grant-last" class="btn small" title={`Approve it for ${whenLabel(last, now)}, the time you approved last`} onclick={() => approveAt(last)}>At {whenLabel(last, now)}</button>
  {/if}
  <button data-cmd="screen-grant-at" class="btn small" class:on={open} aria-expanded={open} title="Give it the screen at a later time, such as 23:00" onclick={toggle}>Approve at…</button>
  <button data-cmd="screen-deny" class="btn small" onclick={() => act('deny')}>Deny</button>
</span>
{#if open}
  <div class="at" role="group" aria-label="Approve at a later time">
    <span class="faint">Give it the screen</span>
    {#each quick as q (q.label)}
      <button data-keys="none" type="button" class="btn small ghost chip-btn" title={`Approve it for ${whenLabel(q.at, now)}`} onclick={() => approveAt(q.at)}>{q.label}</button>
    {/each}
    <span class="typed">
      <span class="faint">or at</span>
      <input bind:this={field} type="time" bind:value={hhmm} aria-label="Time to give it the screen"
        onkeydown={(e) => {
          if (e.key === 'Enter') (e.preventDefault(), approveAt(at));
          else if (e.key === 'Escape') (e.preventDefault(), e.stopPropagation(), (open = false));
        }} />
      <button data-keys="none" type="button" class="btn small primary" disabled={!at} onclick={() => approveAt(at)}>Approve for {at ? whenLabel(at, now) : '…'}</button>
    </span>
  </div>
{/if}

<style>
  .acts {
    display: inline-flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  .btn.on {
    background: var(--sunken);
  }
  .at {
    flex-basis: 100%;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 10px;
  }
  .typed {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .typed input {
    font: inherit;
    padding: 3px 6px;
    border: 1px solid var(--line-strong);
    border-radius: 6px;
    background: transparent;
    color: inherit;
  }
</style>
