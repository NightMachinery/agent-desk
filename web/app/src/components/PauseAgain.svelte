<script>
  // On the notice that a message ended an agent's pause (meta pause_ended,
  // cli/pausenotice.go): pause it again with the same end, or with another.
  import { off } from '../lib/why.js';
  import { tip } from '../lib/shortcuts.js';
  import { openPause, pauseAgain, pauseOf } from '../lib/pauses.svelte.js';
  import { dueAt, untilText } from '../lib/pausetree.js';

  let { ended } = $props();
  const now = $derived(pauseOf(ended.paseo));
  const over = $derived(dueAt(ended.until) > 0 && dueAt(ended.until) <= Date.now());
  let busy = $state(false);

  async function again() {
    busy = true;
    await pauseAgain(ended);
    busy = false;
  }
</script>

<div class="again">
  {#if now}
    <span class="faint">Paused {untilText(now.until)}.</span>
  {:else}
    <button data-cmd="pause-again" class="btn primary" {...off(tip(`Pause it ${untilText(ended.until)}, as before. If it is at work, that interrupts it`, 'pause-again'), [busy, 'Wait: pausing'], [over, 'That time has passed: pick another'])} onclick={again}>{busy ? 'Pausing…' : 'Pause again'}</button>
  {/if}
  <button data-keys="none" class="btn" title="Pick when the pause ends, and which subagents it covers" onclick={() => openPause(ended)}>{now ? 'Change…' : 'Pause until…'}</button>
</div>

<style>
  .again {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin: 10px 0;
  }
</style>
