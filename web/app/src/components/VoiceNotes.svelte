<script>
  // Under a text box: the voice error, and for each recording whose token is
  // in text, the words heard so far or why its transcription failed.
  let { voice, text } = $props();
  const preview = $derived(voice.preview(text));
</script>

{#if voice.error}<div class="voice-error" role="alert">{voice.error}</div>{/if}
{#each preview as rec (rec.id)}
  {#if rec.partial}<div class="voice-preview" aria-live="polite">{rec.partial}</div>{/if}
  {#if rec.error}
    <div class="voice-error">{rec.error} <button type="button" data-cmd="voice-recordings" class="btn small" onclick={() => (voice.bin = true)}>Recordings</button></div>
  {/if}
{/each}

<style>
  .voice-preview,
  .voice-error {
    font-size: 13px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .voice-preview {
    color: var(--muted);
  }
  .voice-error {
    color: var(--blocked);
  }
</style>
