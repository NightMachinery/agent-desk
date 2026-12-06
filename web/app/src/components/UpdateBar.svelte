<script>
  // The "dashboard updated" bar: fixed to the bottom of the screen, under
  // everything else, so it is seen from any page and Reload is one tap away.
  // Its height goes into --updatebar-h, which the page, the toasts and the
  // keys popup subtract, so it never covers Previous / Next or the docked box.
  import { build } from '../lib/build.svelte.js';
  import { tip } from '../lib/shortcuts.js';

  let h = $state(0);
  $effect(() => {
    const root = document.documentElement.style;
    if (build.stale && h) root.setProperty('--updatebar-h', `${h}px`);
    else root.removeProperty('--updatebar-h');
    return () => root.removeProperty('--updatebar-h');
  });
</script>

{#if build.stale}
  <div class="updatebar" role="status" bind:offsetHeight={h}>
    <span>A new version of the dashboard is ready.</span>
    <button class="btn small primary" data-cmd="reload-page" onclick={() => location.reload()} title={tip('Reload the page; drafts are kept', 'reload-page')}>Reload</button>
  </div>
{/if}

<style>
  .updatebar {
    position: fixed;
    left: 0;
    right: 0;
    bottom: var(--modeline-h);
    z-index: 60;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 8px 12px calc(8px + env(safe-area-inset-bottom));
    border-top: 1px solid var(--line-strong);
    background: var(--accent-soft);
    font-size: 13px;
  }
  .updatebar span {
    min-width: 0;
  }
  .updatebar .btn {
    flex: none;
  }
</style>
