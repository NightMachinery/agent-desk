<script module>
  let renderFormula = $state(null);
  let loading;

  function loadMath() {
    loading ??= import('../lib/math-render.js').then((module) => {
      renderFormula = module.renderFormula;
    }, () => {
      // The source stays readable if the assets cannot load.
      loading = null;
    });
  }
</script>

<script>
  import { parseMarkdown } from '../lib/md.js';
  import { refs } from '../lib/refs.svelte.js';
  import { openImage } from '../lib/viewer.svelte.js';
  import { copy } from '../lib/format.js';
  import { codeToCopy, copyShown } from '../lib/copyable.js';
  import { toast } from '../lib/toast.svelte.js';

  // media: the item's attachments, which the text may show inline
  // (`![caption](att:2)`, lib/md.js). mode: how a Markdown choice option
  // reads, 'edits' or 'edits-inline' (parseMarkdown).
  let { text = '', links = true, literalText = false, mode = '', media = null, class: cls = '' } = $props();
  const parsed = $derived(parseMarkdown(text, { links, refs, literalText, mode, media }));
  // An inline image opens in the viewer, with the item's other images; a
  // modified click still opens a tab.
  function onclick(e) {
    const btn = e.target.closest?.('button.code-copy');
    if (btn) return copyCode(e, btn);
    const file = e.target.closest?.('[data-copy-path]');
    if (file) return copyPath(e, file.dataset.copyPath);
    // Inline code: a click copies it. A drag over it selects, as ever.
    const code = codeToCopy(e.target);
    if (code && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && getSelection()?.isCollapsed !== false) {
      e.stopPropagation();
      return void copyShown(code, code.textContent);
    }
    const img = e.target.closest?.('img[data-att]');
    if (!img || !media || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const images = media.filter((m) => m.kind === 'image' && m.url);
    openImage(images, Math.max(0, images.indexOf(media[Number(img.dataset.att)])));
  }
  // A code block's Copy button (lib/md.js): copies the block's text as
  // written, and says so on the button for a moment.
  async function copyCode(e, btn) {
    e.preventDefault();
    e.stopPropagation();
    const text = btn.parentElement?.querySelector('pre')?.textContent ?? '';
    const ok = await copy(text);
    if (!ok) return toast('Could not copy: select the text instead.', 'error');
    btn.textContent = 'Copied';
    btn.classList.add('done');
    setTimeout(() => (btn.textContent = 'Copy', btn.classList.remove('done')), 1500);
  }
  // A link to a file the browser cannot open (lib/md.js): copies its path.
  async function copyPath(e, path) {
    e.preventDefault();
    e.stopPropagation();
    if (await copy(path)) toast(`Copied ${path}`);
    else toast('Could not copy: select the text instead.', 'error');
  }
  const html = $derived(parsed.render(parsed.hasMath ? renderFormula : null));
  $effect(() => {
    if (parsed.hasMath) loadMath();
  });
</script>

<!-- Markdown escapes raw HTML. The only additional markup comes from KaTeX
     with trust-requiring commands blocked (the math rule escapes its source
     and errors), and from the item's own attachments shown inline. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<svelte:element this={literalText || mode === 'edits-inline' ? 'span' : 'div'} class="md {cls}" class:md-literal={literalText} {onclick}>{@html html}</svelte:element>

<style>
  .md :global(.att-inline:is(img, video)),
  .md :global(a.att-inline img) {
    display: block;
    max-width: 100%;
    max-height: 60vh;
    margin: 8px 0;
    border-radius: 8px;
    border: 1px solid var(--line);
  }
  .md :global(.att-caption) {
    display: block;
    margin: -2px 0 12px;
    font-size: 13px;
    color: var(--muted);
  }
  .md :global(audio.att-inline) {
    display: block;
    width: 100%;
    max-width: 420px;
    margin: 8px 0;
  }
  .md-literal :global(a.att-inline img) {
    display: inline-block;
    max-height: 120px;
    max-width: min(100%, 220px);
    margin: 4px 4px 0 0;
    vertical-align: middle;
  }
</style>
