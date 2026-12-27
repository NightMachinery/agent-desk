<script>
  // A question's multiple-choice part. Each question has options and one
  // text field: with a pick it is a note on the pick, with none it is your
  // own answer. Clicking a picked option again unpicks it. `lines` is the
  // answer so far, one line per question ("1. B: label. Note: ...", or
  // "(no answer)"); the answer box below sends it with any general message.
  // ⌘/Ctrl+Enter in a question moves to the next one still open (wrapping
  // past the last), and sends the answer once no other is open. "In a
  // question" is where the focus is, or with nothing focused the question
  // touched last: Safari does not focus a radio button you click.
  import Markdown from './Markdown.svelte';
  import { tip } from '../lib/shortcuts.js';
  import { onDestroy } from 'svelte';
  import { loadDraft, onDraftChange, saveDraft, watchDraft } from '../lib/drafts.js';
  import VoiceArea from './VoiceArea.svelte';
  import { splitChoices } from '../lib/choicemarks.js';
  import { answerLine, answered as answeredAt } from '../lib/answerlines.js';
  import { copy } from '../lib/format.js';
  import { toast } from '../lib/toast.svelte.js';

  // draft names the question ("choices:q-7f3a"): picks and notes are saved
  // until sent, and another question starts from its own.
  // onsubmit sends the answer (the answer box's Answer). Each text field
  // takes voice (VoiceArea), recorded for voiceNode; waiting (bindable)
  // says one still waits on a transcript, so the answer must wait too.
  // body, when given, is the question's message: a line [[choice N]] in it
  // places question N there (lib/choicemarks.js), and the others follow it.
  // inView (bindable) says whether any question shows on screen, for the
  // answer box's "Back to the options".
  // frozen shows the picks and notes of a question a newer one replaced:
  // nothing can change and nothing is saved, and a note copies on a tap.
  let { choices, frozen = false, body = null, media = null, draft = '', voiceNode = '', lines = $bindable(''), count = $bindable(0), waiting = $bindable(false), inView = $bindable(true), onsubmit = null, onfiles = null } = $props();
  // Files pasted or dropped into a note join the answer's own attachments
  // (onfiles: the answer box's), so the answer carries them all.
  function noteFiles(e, list) {
    if (!onfiles || !list?.length) return;
    e.preventDefault();
    onfiles([...list]);
  }
  let waits = $state(/** @type {boolean[]} */ ([]));
  $effect(() => {
    waiting = waits.some(Boolean);
  });
  /** @type {HTMLElement[]} */
  let boxes = $state([]);
  let last = -1; // the question picked in or typed in last

  const uid = $props.id();
  const qs = $derived(choices?.questions ?? []);
  // Per question: the picked keys and the text field.
  let ans = $state([]);
  let ansOf = null; // the question whose picks are in ans
  let stopWatch = () => {};
  onDestroy(() => stopWatch());
  // The picks were discarded or put back from outside (the answer box's
  // Discard and its Undo).
  $effect(() =>
    onDraftChange((key) => {
      if (key !== draft) return;
      const now = JSON.stringify($state.snapshot(ans));
      const v = fresh(loadDraft(draft));
      if (JSON.stringify(v) !== now) ans = v;
    }),
  );
  const fresh = (d) => (Array.isArray(d) && d.length === qs.length ? d : qs.map(() => ({ picked: [], text: '' })));
  $effect(() => {
    const k = draft + '#' + qs.length;
    const now = $state.snapshot(ans);
    if (k !== ansOf) {
      ansOf = k;
      ans = fresh(loadDraft(draft));
      stopWatch();
      // Picks and notes made on another device, newer than these.
      stopWatch = watchDraft(draft, (v) => {
        if (ansOf === k) ans = fresh(v);
      });
      return;
    }
    if (frozen) return;
    saveDraft(draft, now, now.every((a) => !a.picked.length && !a.text.trim()));
  });

  function pick(i, key) {
    if (frozen) return;
    last = i;
    const s = ans[i];
    if (s.picked.includes(key)) s.picked = s.picked.filter((k) => k !== key);
    else s.picked = qs[i].multi ? [...s.picked, key] : [key];
  }
  const answered = (i) => answeredAt(ans[i]);
  const line = (i) => answerLine(qs[i], ans[i], i);
  $effect(() => {
    count = qs.filter((_, i) => answered(i)).length;
    lines = qs.map((_, i) => line(i)).join('\n');
  });
  $effect(() => {
    if (frozen) return;
    // Capture, so the dashboard's own keys never see it.
    const onkey = (e) => {
      if (e.key !== 'Enter' || !(e.metaKey || e.ctrlKey) || e.isComposing || e.defaultPrevented) return;
      const a = document.activeElement;
      let i = boxes.findIndex((b) => b?.contains(a));
      if (i < 0 && (!a || a === document.body)) i = last;
      if (i < 0 || i >= qs.length) return;
      e.preventDefault();
      e.stopPropagation();
      for (let k = 1; k < qs.length; k++) {
        const j = (i + k) % qs.length;
        if (!answered(j)) return openQuestion(j);
      }
      onsubmit?.();
    };
    window.addEventListener('keydown', onkey, true);
    return () => window.removeEventListener('keydown', onkey, true);
  });
  // Brings question j into view with the cursor in its text field, where you
  // can type your own answer or a note; clicking an option works from there.
  function openQuestion(j) {
    const box = boxes[j];
    if (!box) return;
    box.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    box.querySelector('textarea')?.focus({ preventScroll: true });
  }
  async function copyNote(text) {
    toast((await copy(text)) ? 'Note copied.' : 'Could not copy: select the text instead.', 'ok');
  }
  function takeAll() {
    qs.forEach((q, i) => q.recommended && (ans[i].picked = [q.recommended]));
  }
  const anyRec = $derived(qs.some((q) => q.recommended));
  const split = $derived(body == null ? null : splitChoices(body, qs.length));
  const rest = $derived(qs.map((_, i) => i).filter((i) => !split?.placed.has(i)));

  /** Back to the options: the first question still open, else the first. */
  export function showOpen() {
    const j = qs.findIndex((_, i) => !answered(i));
    openQuestion(j < 0 ? 0 : j);
  }
  $effect(() => {
    if (typeof IntersectionObserver !== 'function') return;
    const shown = new Set();
    const io = new IntersectionObserver((list) => {
      for (const x of list) x.isIntersecting ? shown.add(x.target) : shown.delete(x.target);
      inView = shown.size > 0;
    });
    for (const b of boxes) if (b) io.observe(b);
    return () => io.disconnect();
  });
</script>

{#snippet question(i)}
  {@const q = qs[i]}
  {@const s = ans[i]}
  {#if s}
    <fieldset class="cq" class:done={answered(i)} bind:this={boxes[i]}>
      <legend><span class="num">{i + 1}</span><Markdown text={q.text} {media} /></legend>
      {#each q.options as o, j (o.key)}
        <label class="opt" class:on={s.picked.includes(o.key)}>
          <input
            type={q.multi ? 'checkbox' : 'radio'}
            name={'cq' + i}
            checked={s.picked.includes(o.key)}
            disabled={frozen}
            aria-labelledby={`${uid}-k${i}-${j} ${uid}-l${i}-${j}`}
            aria-describedby={o.detail ? `${uid}-d${i}-${j}` : undefined}
            onclick={() => pick(i, o.key)}
          />
          <span class="key" id={`${uid}-k${i}-${j}`}>{o.key}</span>
          <span class="lbl" class:edits={q.markdown}>
            <span id={`${uid}-l${i}-${j}`}>
              <Markdown text={o.label} literalText={!q.markdown} mode={q.markdown ? 'edits-inline' : ''} {media} />
              {#if o.key === q.recommended}<span class="chip ok rec">recommended</span>{/if}
            </span>
            {#if o.detail}
              <span class="more" id={`${uid}-d${i}-${j}`}><Markdown text={o.detail} literalText={!q.markdown} mode={q.markdown ? 'edits' : ''} {media} class="detail" /></span>
            {/if}
          </span>
        </label>
      {/each}
      {#if frozen}
        {#if s.text.trim()}
          <button data-keys="none" class="frozen-note" data-copy title="Copy this note" onclick={() => copyNote(s.text.trim())}>{s.text.trim()}</button>
        {/if}
      {:else}
      <VoiceArea
        inline
        node={voiceNode}
        class="input"
        rows="1"
        bind:value={s.text}
        bind:pending={waits[i]}
        onfocus={() => (last = i)}
        onpaste={(e) => noteFiles(e, e.clipboardData?.files)}
        ondrop={(e) => noteFiles(e, e.dataTransfer?.files)}
        placeholder={s.picked.length ? 'A note on your pick (optional; paste a file to attach it)' : 'Or your own answer, with nothing picked'}
      />
      {/if}
    </fieldset>
  {/if}
{/snippet}

<div class="choices" class:inline={!!split}>
  {#if split}
    {#each split.parts as part, k (k)}
      {#if 'q' in part}{@render question(part.q)}{:else}<Markdown class="body" text={part.text} {media} />{/if}
    {/each}
  {/if}
  {#each rest as i (i)}{@render question(i)}{/each}
  {#if frozen}
    <div class="bar"><span class="faint">{count ? `Frozen: ${count} of ${qs.length} answered here, never sent. Tap a note to copy it.` : 'This question no longer takes answers.'}</span></div>
  {:else}
  <div class="bar">
    {#if anyRec}<button class="btn small" data-cmd="quick" title={tip('Pick every recommendation; you can still change them', 'quick')} onclick={takeAll}>Pick the recommendations</button>{/if}
    <span class="faint">{count} of {qs.length} answered; unanswered ones are sent as "(no answer)"<span class="kbd-hint">. ⌘/Ctrl+Enter goes to the next open question, then answers.</span></span>
  </div>
  {/if}
</div>

<style>
  .choices {
    display: flex;
    flex-direction: column;
    gap: 12px;
    margin: 6px 0 14px;
  }
  .cq {
    border: 1px solid var(--line);
    border-radius: var(--radius);
    padding: 10px 12px 12px;
    margin: 0;
    background: var(--panel);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .cq.done {
    border-color: var(--line-strong);
  }
  legend {
    display: flex;
    gap: 8px;
    align-items: baseline;
    padding: 0 4px;
    font-weight: 600;
  }
  legend :global(p) {
    margin: 0;
  }
  .num {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .opt {
    display: grid;
    grid-template-columns: auto minmax(22px, max-content) 1fr;
    gap: 8px;
    align-items: baseline;
    padding: 6px 8px;
    border-radius: 8px;
    cursor: pointer;
  }
  .opt:hover:not(:disabled) {
    background: var(--hover, rgba(127, 127, 127, 0.08));
  }
  .opt.on {
    background: var(--accent-soft);
  }
  .key {
    font-family: var(--mono);
    color: var(--muted);
  }
  .lbl {
    min-width: 0;
  }
  /* An attachment in a question's text or an option is a thumbnail; it
     opens in the viewer at full size. */
  legend :global(.md a.att-inline img),
  legend :global(.md video.att-inline) {
    max-height: 200px;
    max-width: min(100%, 320px);
  }
  .lbl :global(.detail) {
    display: block;
    color: var(--muted);
    font-size: 13px;
    margin-top: 2px;
  }
  .more {
    display: block;
  }
  /* Markdown options (lib/md.js's edits): the detail is text to read, not an
     aside, so it has the body's size and colour. A cut is struck and muted;
     an addition is bold. */
  .edits :global(.detail) {
    color: var(--text);
    font-size: inherit;
    margin-top: 4px;
  }
  .edits :global(del) {
    color: var(--muted);
    text-decoration: line-through;
    text-decoration-thickness: 1px;
  }
  .edits :global(strong) {
    font-weight: 700;
  }
  /* Few screen readers announce <del>. */
  .edits :global(del::before),
  .edits :global(del::after) {
    content: ' [cut: ';
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .edits :global(del::after) {
    content: '] ';
  }
  .rec {
    margin-left: 6px;
    font-size: 11px;
  }
  .cq :global(textarea) {
    margin: 4px 0 0;
    min-height: 0;
    field-sizing: content;
  }
  .opt:has(input:disabled) {
    cursor: default;
  }
  .frozen-note {
    margin-top: 4px;
    padding: 7px 9px;
    border: 1px dashed var(--line-strong);
    border-radius: 8px;
    background: var(--sunken);
    text-align: left;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    cursor: copy;
    font: inherit;
    color: inherit;
  }
  .bar {
    display: flex;
    gap: 10px;
    align-items: center;
    justify-content: flex-end;
  }
  .bar .faint {
    margin-right: auto;
  }
  @media (hover: none) {
    .kbd-hint {
      display: none;
    }
  }
</style>
