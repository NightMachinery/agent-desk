<script>
  // The clip button and the attached files' chips for a text box other than
  // the message box (lib/uploads.svelte.js). An image's chip shows a
  // thumbnail; clicking it opens the image larger.
  import { MAX_FILES } from '../lib/uploads.svelte.js';
  import { openImage } from '../lib/viewer.svelte.js';
  import { off } from '../lib/why.js';

  /** @type {{ uploads: import('../lib/uploads.svelte.js').Uploads, disabled?: boolean, label?: string }} */
  let { uploads, disabled = false, label = 'Attach' } = $props();
  /** @type {HTMLInputElement | undefined} */
  let picker = $state();
  const thumb = (f) => f.view || f.blob || '';
</script>

<div class="attach-row">
  <input bind:this={picker} type="file" multiple hidden onchange={(e) => (uploads.add([...(e.currentTarget.files ?? [])]), (e.currentTarget.value = ''))} />
  <button data-keys="none" type="button" class="btn ghost small clip" onclick={() => picker?.click()}
    {...off('Attach files: images, audio, video or anything else (you can also paste or drop them on the box)', [disabled, 'Busy'], [uploads.full, `At most ${MAX_FILES} files`])} aria-label="Attach files">
    <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true"><path d="M10.5 4.5 5.8 9.2a1.3 1.3 0 0 0 1.9 1.9l5-5a2.7 2.7 0 0 0-3.8-3.8l-5 5a4 4 0 0 0 5.7 5.7l4.2-4.2" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
    {label}
  </button>
  {#each uploads.files as f (f.key)}
    <span class="file" class:err={f.status === 'error'} class:has-thumb={!!thumb(f)}>
      {#if thumb(f)}<button data-keys="none" type="button" class="thumb" title={`${f.name}: click to view it larger`} onclick={() => openImage([{ url: thumb(f), name: f.name }], 0)}><img src={thumb(f)} alt="" /></button>{/if}
      <span class="mono">{f.name}</span>
      {#if f.status !== 'ready'}<span class="faint">{f.status === 'uploading' ? 'uploading…' : f.error}</span>{/if}
      <button data-keys="none" type="button" class="btn ghost small x" aria-label={`Remove ${f.name}`} onclick={() => uploads.remove(f.key)}>✕</button>
    </span>
  {/each}
</div>

<style>
  .attach-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .clip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .file {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 100%;
    padding: 1px 2px 1px 9px;
    border: 1px solid var(--line);
    border-radius: 999px;
    font-size: 12px;
  }
  .file .mono {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .file.has-thumb {
    padding-left: 2px;
  }
  .file.err {
    border-color: var(--blocked);
  }
  .thumb {
    flex: none;
    width: 26px;
    height: 26px;
    padding: 0;
    border: 0;
    border-radius: 999px;
    overflow: hidden;
    cursor: zoom-in;
  }
  .thumb img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .file .x {
    padding: 0 6px;
  }
</style>
