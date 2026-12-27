<script>
  // Everything about Codex across machines, on one page: the accounts and
  // who keeps their logins (CodexAccounts), what stays free of each and the
  // programs on another machine (Gate), and the settings the other machines
  // copy (ShareState).
  import { go } from '../lib/route.svelte.js';
  import { showCodexPart } from '../lib/codex.svelte.js';
  import CodexAccounts from './CodexAccounts.svelte';
  import CodexShare from './CodexShare.svelte';
  import Gate from './Gate.svelte';

  let { stamp = '' } = $props();
  const parts = /** @type {const} */ ([
    ['accounts', 'Accounts'],
    ['free', 'Kept free'],
    ['gate', 'Programs elsewhere'],
    ['settings', 'Settings'],
  ]);
</script>

<section class="codex-page" id="codex-top">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ codex: false })}>← Back</button>
  </div>
  <h1>Codex</h1>
  <nav class="bar" aria-label="Parts of this page">
    {#each parts as [id, name] (id)}<button type="button" class="btn small" data-keys="none" onclick={() => showCodexPart(id)}>{name}</button>{/each}
  </nav>
  <CodexAccounts />
  <Gate {stamp} />
  <CodexShare {stamp} />
</section>

<style>
  .codex-page {
    padding: max(16px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 20px 40px;
    max-width: 760px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  h1 {
    margin: 4px 0 0;
  }
  .codex-page :global(h2) {
    margin: 16px 0 0;
    padding-top: 4px;
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--muted);
  }
</style>
