<script>
  // What the user had written for a question a newer one replaced (ask
  // --key): its picks and notes, its answer box and its message box. Nothing
  // goes to the old question's session any more, so they are kept but
  // frozen: each line copies on a tap, Copy all copies the answer as it
  // would have gone, and Discard drops them (with Undo), which lets the item
  // leave the list.
  import { onDestroy } from 'svelte';
  import { loadDraft, watchDraft, onDraftChange, discardDrafts, itemDraftKeys } from '../lib/drafts.js';
  import { answerLine, answered } from '../lib/answerlines.js';
  import { copy } from '../lib/format.js';
  import { toast } from '../lib/toast.svelte.js';
  import { tip } from '../lib/shortcuts.js';

  let { id, questions = null } = $props();

  const keys = $derived({ choices: 'choices:' + id, answer: 'answer:' + id, reply: 'reply:' + id });
  let picks = $state(/** @type {any} */ (null));
  let answer = $state('');
  let reply = $state('');
  let stops = [];
  const stopAll = () => (stops.forEach((s) => s()), (stops = []));
  onDestroy(stopAll);
  const asText = (v) => (typeof v === 'string' ? v : '');
  function reload() {
    picks = loadDraft(keys.choices);
    answer = asText(loadDraft(keys.answer));
    reply = asText(loadDraft(keys.reply));
  }
  $effect(() => {
    const k = keys;
    reload();
    stopAll();
    // Written on another device, or put back by Undo.
    stops = [
      watchDraft(k.choices, (v) => (picks = v)),
      watchDraft(k.answer, (v) => (answer = asText(v))),
      watchDraft(k.reply, (v) => (reply = asText(v))),
      onDraftChange((key) => Object.values(k).includes(key) && reload()),
    ];
  });

  // The questions answered, with their lines.
  const lines = $derived(
    Array.isArray(picks) && questions && picks.length === questions.length
      ? questions.flatMap((q, i) => (answered(picks[i]) ? [{ q, line: answerLine(q, picks[i], i) }] : []))
      : [],
  );
  const all = $derived(
    [lines.map((l) => l.line).join('\n'), answer.trim(), reply.trim() ? 'Message: ' + reply.trim() : ''].filter(Boolean).join('\n\n'),
  );

  async function copyOut(text, what) {
    toast((await copy(text)) ? `${what} copied.` : 'Could not copy: select the text instead.', 'ok');
  }
  function discard() {
    const restore = discardDrafts(itemDraftKeys(id));
    toast('Draft discarded.', 'ok', 8000, { label: 'Undo', run: restore });
  }
</script>

{#if all}
  <section class="frozen" aria-label="Your unsent answer">
    <div class="frozen-head">
      <strong>Your unsent answer</strong>
      <span class="faint">Frozen: tap a line to copy it.</span>
    </div>
    {#each lines as l (l.line)}
      <button data-keys="none" class="frozen-line" title="Copy this answer" onclick={() => copyOut(l.line, 'Answer')}>
        <span class="q faint">{l.q.text}</span>
        <span>{l.line}</span>
      </button>
    {/each}
    {#if answer.trim()}
      <button data-keys="none" class="frozen-line text" title="Copy this text" onclick={() => copyOut(answer.trim(), 'Text')}>
        {#if lines.length}<span class="q faint">With your answers</span>{/if}
        <span>{answer.trim()}</span>
      </button>
    {/if}
    {#if reply.trim()}
      <button data-keys="none" class="frozen-line text" title="Copy this message" onclick={() => copyOut(reply.trim(), 'Message')}>
        <span class="q faint">Message to the agent</span>
        <span>{reply.trim()}</span>
      </button>
    {/if}
    <div class="frozen-acts">
      <button data-cmd="frozen-copy" class="btn small" title={tip('Copy it all, as the answer would have gone', 'frozen-copy')} onclick={() => copyOut(all, 'Your answer')}>Copy all</button>
      <button data-cmd="frozen-discard" class="btn small ghost" title={tip('Discard it: the question can then leave the list', 'frozen-discard')} onclick={discard}>Discard</button>
    </div>
  </section>
{/if}

<style>
  .frozen {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 10px;
    padding: 10px 12px;
    border: 1px dashed var(--line-strong);
    border-radius: 10px;
    background: var(--sunken);
  }
  .frozen-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 8px;
    font-size: 12.5px;
  }
  .frozen-line {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 7px 9px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--panel);
    text-align: left;
    cursor: copy;
    overflow-wrap: anywhere;
  }
  .frozen-line:hover {
    border-color: var(--line-strong);
  }
  .frozen-line.text > span:last-child {
    white-space: pre-wrap;
  }
  .q {
    font-size: 12px;
  }
  .frozen-acts {
    display: flex;
    gap: 6px;
  }
</style>
