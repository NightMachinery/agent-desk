<script>
  // Beside a started task: "paused" while the agent that started it is
  // paused (lib/pauses.svelte.js), else "stale?" when it may no longer be
  // worked on: its agent has finished (archived, or another agent holds its
  // node now), or nothing touched it for a day (task.stale, the reason).
  import { pauseOf } from '../lib/pauses.svelte.js';
  import { untilText } from '../lib/pausetree.js';

  let { task } = $props();
  const pause = $derived(task?.state === 'started' && task.agent ? pauseOf(task.agent.replace(/^paseo:/, '')) : null);
</script>

{#if pause}
  <span class="chip paused" title={`Its agent is paused ${pause.waiting ? 'until you resume it' : untilText(pause.until)}`}>paused</span>
{:else if task?.stale}
  <span class="chip stale" title={`Maybe stale: ${task.stale}. Ask where it stands, start it again, or finish it.`}>stale?</span>
{/if}

<style>
  .stale {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .paused {
    color: var(--default);
  }
</style>
