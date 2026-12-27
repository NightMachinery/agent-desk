<script>
  import { off } from '../lib/why.js';
  import { Uploads } from '../lib/uploads.svelte.js';
  import AgentMention from './AgentMention.svelte';
  import AttachChips from './AttachChips.svelte';
  // Reopen a finished task, with an optional note on what is still wrong
  // and files (a screenshot of it, pasted, dropped or attached): both stay
  // on the task and go to the agent working on it (taskchanges.go). Enter
  // reopens, with or without a note; Escape cancels.
  const files = new Uploads();
  let { id = '', onreopen, oncancel } = $props();
  let note = $state('');
  let busy = $state(false);
  /** @type {HTMLInputElement | undefined} */
  let input = $state();
  $effect(() => input?.focus());
  async function submit(e) {
    e?.preventDefault();
    if (busy || files.uploading) return;
    busy = true;
    try {
      await onreopen(note.trim(), files.refs);
    } finally {
      busy = false;
    }
  }
</script>

<form class="reopen" onsubmit={submit} ondrop={files.drop} ondragover={(e) => e.preventDefault()}>
  <input bind:this={input} class="input" bind:value={note} placeholder="What is still wrong? (optional)" aria-label={`Why reopen ${id}`} autocomplete="off"
    onpaste={files.paste} onkeydown={(e) => e.key === 'Escape' && (e.preventDefault(), oncancel())} />
  <AgentMention el={input} />
  <button data-keys="none" class="btn small primary" type="submit" {...off(undefined, [busy, 'Wait: reopening'], [files.uploading, 'Wait: a file is uploading'])}>Reopen</button>
  <button data-keys="none" class="btn small ghost" type="button" onclick={oncancel}>Cancel</button>
  <AttachChips uploads={files} disabled={busy} />
</form>

<style>
  .reopen {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .input {
    flex: 1 1 220px;
    min-width: 0;
  }
  .reopen :global(.attach-row) {
    flex-basis: 100%;
  }
</style>
