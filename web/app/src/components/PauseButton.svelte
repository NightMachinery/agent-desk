<script>
  // One agent's pause, beside its name: Pause until reset…, or, while it is
  // paused, what ends that, with Resume now and Change….
  import { off, BUSY } from '../lib/why.js';
  import { tip } from '../lib/shortcuts.js';
  import { endPauses, openPause, pauseOf, pauses } from '../lib/pauses.svelte.js';
  import { untilText } from '../lib/pausetree.js';

  let { paseo = '', title = '', host = '' } = $props();
  const p = $derived(pauseOf(paseo));
</script>

{#if p}
  <span class="paused">paused {p.waiting ? 'until you resume it' : untilText(p.until)}</span>
  <button data-cmd="agent-resume" class="btn small" {...off(tip('End its pause now and tell it to carry on', 'agent-resume'), [!!pauses.busy, BUSY])} onclick={() => endPauses([p], true)}>Resume now</button>
  <button data-cmd="agent-pause" class="btn small" title={tip('Change when its pause ends', 'agent-pause')} onclick={() => openPause({ paseo, title, host })}>Change…</button>
{:else}
  <button data-cmd="agent-pause" class="btn small" title={tip('Interrupt it now, with its subagents if you like, and tell it to carry on when its usage limit resets or at a time you pick', 'agent-pause')} onclick={() => openPause({ paseo, title, host })}>Pause until reset…</button>
{/if}

<style>
  .paused {
    color: var(--default);
    font-weight: 600;
  }
</style>
