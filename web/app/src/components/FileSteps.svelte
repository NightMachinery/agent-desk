<script>
  // What the desk's own steps on a filed file say ([[on_file]] in its
  // config), such as a scan of an Android package: one line for each.
  let { steps = [], name = '' } = $props();
  const mark = { waiting: '…', running: '…', ok: '✓', busy: '–', failed: '!' };
</script>

{#each steps ?? [] as s (s.name)}
  <p class="step {s.state}" role="status" title={`${s.name}, on ${s.host}`}>
    <span class="mark" aria-hidden="true">{mark[s.state] ?? ''}</span>
    <span>{#if name}{name}: {/if}{s.text}</span>
  </p>
{/each}

<style>
  .step {
    display: flex;
    gap: 6px;
    margin: 6px 0 0;
    font-size: 13px;
    color: var(--muted);
  }
  .mark {
    flex: none;
    width: 1em;
    font-weight: 700;
    text-align: center;
  }
  .ok .mark {
    color: var(--ok);
  }
  .failed .mark {
    color: var(--blocked);
  }
</style>
