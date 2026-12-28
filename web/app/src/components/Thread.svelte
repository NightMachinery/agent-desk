<script>
  // A conversation: the user's messages and answers with their delivery and
  // response state, and the agents' responses, oldest first. Each entry has
  // a reply button (onreply): the message box then sends about that entry,
  // so the message stays in this conversation and reaches who wrote it.
  import { tick, untrack } from 'svelte';
  import { focusItem } from '../lib/focus.js';
  import { href } from '../lib/route.svelte.js';
  import { dispositionText, deliveryTitle, desktopText, remoteText, deliverableURL, openTarget, copy as copyText } from '../lib/format.js';
  import Markdown from './Markdown.svelte';
  import { markersAsText, choiceTexts } from '../lib/choicemarks.js';
  import { inlineAttachments, placeImages } from '../lib/md.js';
  import Attachments from './Attachments.svelte';
  import Icon from './Icon.svelte';
  import { tip } from '../lib/shortcuts.js';
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { acknowledgeMessages, retryPost } from '../lib/outbox.svelte.js';
  import { off } from '../lib/why.js';
  import { failed } from '../lib/errors.svelte.js';
  import { isFolded, foldEntries, foldLine } from '../lib/entryfold.svelte.js';

  // onread(display) marks an entry read: a deliverable in the conversation
  // is read when its Open is used or it is dismissed, as on its own page.
  // currentBody, when given, draws the current entry's body instead (an open
  // question's options, under its own message). A question's markers
  // ([[choice N]]) otherwise read as the question they place.
  let { entries = [], pending = [], current = '', currentBody = null, remoteLabel = '', replyingTo = '', onreply = null, onread = null } = $props();
  /** A plain click on an entry's id copies it; a modified or middle click still opens its page. */
  async function copyId(/** @type {MouseEvent} */ ev, id) {
    if (ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    ev.preventDefault();
    toast((await copyText(id)) ? `${id} copied.` : id, 'ok');
  }
  /** Opening a deliverable entry (click or middle click on Open) reads it. */
  function openedEntry(/** @type {MouseEvent} */ ev, t) {
    if (!t.unread || t.deferred || !onread || (ev.type === 'auxclick' && ev.button !== 1)) return;
    onread(t.display_id);
  }

  $effect(() => {
    const currentEntries = entries;
    untrack(() => acknowledgeMessages(currentEntries));
  });

  // Opening an item of the conversation puts its entry at the top, once the
  // page has laid out: a smooth scroll started earlier stops short when the
  // entries above it grow.
  // A folded entry unfolds when its item is opened.
  $effect(() => {
    const id = current;
    if (!id) return;
    untrack(() => foldEntries([id], true));
    tick().then(() => requestAnimationFrame(() => focusItem(id, 'instant')));
  });

  // A response from the agent: a plain one, or a question (a question response).
  const fromAgent = (t) => t.kind === 'response' || t.kind === 'question';
  function label(t) {
    if (t.kind === 'question') return (t.by || 'Agent') + ' asks';
    if (t.kind === 'response') return t.by || 'Agent';
    return t.kind === 'answer' ? 'Your answer' : 'Your message';
  }
  function notifyNote(n) {
    if (!n) return '';
    const parts = [];
    if (n.desktop && n.desktop !== 'none') parts.push(desktopText(n.desktop));
    if (n.remote && n.remote !== 'off') parts.push(remoteText(n.remote, remoteLabel));
    if (!parts.length) return n.desktop || n.remote ? 'Its response sends no notification.' : '';
    return 'Its response notifies ' + parts.join(' and ') + '.';
  }
  let retrying = $state('');
  async function retry(id, force = false, failureID = '') {
    if (force && !window.confirm('The agent may already have this message and could get it twice. Send it again anyway?')) return;
    retrying = id;
    try {
      const res = await post('deliver', { id, force, failure_id: failureID });
      toast(res.status === 'delivered' ? 'Already delivered.' : 'Retry queued.', 'info');
    } catch (e) {
      failed(e);
    } finally {
      retrying = '';
    }
  }
  async function voiceAction(entry, action) {
    retrying = entry.event.id;
    try {
      if (action === 'retry') {
        await post(`recordings/${entry.voice_failure.recording}`, { action });
        toast('Transcribing the recording again.', 'info');
      } else {
        const res = await post('deliver', {
          id: entry.event.id,
          action: 'omit-recording',
          failure_id: entry.voice_failure.id,
        });
        toast(res.status === 'delivered' ? 'Already delivered.' : 'Queued without the recording.', 'info');
      }
    } catch (err) {
      failed(err);
    } finally {
      retrying = '';
    }
  }
  // A generated message (meta.auto: the message about a task you filed, a
  // task change, a prepared prompt) is how the desk reached the agent, not
  // your words: one line, its text folded, unless its delivery failed.
  const AUTO = {
    'task-filed': 'Told about the new task',
    'task-changes': 'Told about your task changes',
    'task-status': 'Asked where it stands',
    'velocity-report': 'Asked for a velocity report',
  };
  // An entry's text may show its own attachments inline (`![caption](att:2)`,
  // or where it speaks of its pictures); those leave the strip under it.
  const placedBody = (t) => placeImages(t.event.body, t.media, choiceTexts(t.event.meta?.choices));
  const restMedia = (t) => {
    const media = t.media ?? [];
    const inlined = inlineAttachments([placedBody(t)], media);
    return media.filter((_, i) => !inlined.has(i));
  };
  const compactAuto = (t) => !fromAgent(t) && t.auto && !t.failure && !t.voice_failure;
  function copy(text) {
    navigator.clipboard?.writeText(text).then(() => toast('Copied.', 'ok'), () => toast('Could not copy.', 'error'));
  }
</script>

<ol class="thread">
  {#each entries as t (t.event.id)}
    {#if compactAuto(t)}
    <li id={'e-' + t.display_id} data-event={t.display_id} class="entry auto" class:current={t.display_id === current}>
      <details>
        <summary class="head">
          <span>{AUTO[t.auto] ?? 'Generated message'}</span>
          {#if t.by}<span class="faint">{t.by}</span>{/if}
          <span class="faint">{t.age} ago</span>
          {#if t.delivery}<span class="chip ok" title={deliveryTitle(t.delivery)}>delivered</span>{:else if t.pending}<span class="chip waiting">{t.pending}</span>{/if}
          {#if t.status === 'responded'}<span class="chip response">responded</span>{:else if t.status === 'no_response'}<span class="chip blocked">no response yet</span>{/if}
          <a data-copy class="mono faint idlink" href={href({ item: t.display_id })} title={`Copy ${t.display_id}; ⌘-click or middle-click opens it`} onclick={(ev) => copyId(ev, t.display_id)}>{t.display_id}</a>
        </summary>
        {#if t.event.body}<Markdown text={placedBody(t)} media={t.media} />{/if}
      </details>
    </li>
    {:else}
    {@const shut = isFolded(t.display_id)}
    <li id={'e-' + t.display_id} data-event={t.display_id} class="entry {t.kind}" class:has-default={t.kind === 'question' && t.event.level !== 'blocked'} class:current={t.display_id === current} class:shut>
      <div class="head">
        <button data-keys="none" class="entry-fold" aria-expanded={!shut} aria-label={`${shut ? 'Unfold' : 'Fold'} ${t.display_id}`} title={tip(shut ? 'Unfold this entry' : 'Fold this entry to one line', 'fold-entry')} onclick={() => foldEntries([t.display_id])}>
          <svg class="chev" width="11" height="11" viewBox="0 0 12 12" aria-hidden="true"><path d="m3 4.5 3 3 3-3" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </button>
        <strong>{label(t)}</strong>
        {#if !fromAgent(t) && t.by}<span class="faint">to {t.by}</span>{/if}
        {#if fromAgent(t) && t.unread}<span class="dot" title="Unread"></span>{/if}
        <span class="faint">{t.age} ago</span>
        {#if shut}
          <button data-keys="none" class="fold-line" title="Unfold this entry" onclick={() => foldEntries([t.display_id], true)}>{foldLine(t.event.title, t.event.body)}</button>
        {/if}
        <a data-copy class="mono faint idlink" href={href({ item: t.display_id })} title={`Copy ${t.display_id}; ⌘-click or middle-click opens it`} onclick={(ev) => copyId(ev, t.display_id)}>{t.display_id}</a>
        {#if onreply}
          <button data-keys="none" class="reply-btn" class:on={replyingTo === t.display_id} title={tip('Reply', 'reply-entry')} aria-label={`Reply to ${t.display_id}`} onclick={() => onreply(t)}><Icon name="reply" size={14} /></button>
        {/if}
      </div>
      {#if !shut}
      {#if t.kind === 'question'}
        <div class="chips">
          {#if t.open}
            <span class="chip {t.event.level === 'blocked' ? 'blocked' : 'default'}">{t.event.level === 'blocked' ? 'blocked: waiting for your answer' : 'has a default'}</span>
            {#if t.display_id !== current}<a class="btn small" href={href({ item: t.display_id })}>Answer</a>{/if}
          {:else if t.superseded_by}
            <span class="chip">superseded</span>
            <a class="btn small" href={href({ item: t.superseded_by })}>Open {t.superseded_by}</a>
          {:else}
            <span class="chip ok">answered</span>
          {/if}
        </div>
        {#if t.event.title}<div class="qtitle">{t.event.title}</div>{/if}
      {/if}
      {#if t.kind === 'response' && (t.event.kind === 'deliverable' || t.event.kind === 'done')}
        <!-- Any agent item can respond; these say what kind they are. -->
        <div class="chips">
          <span class="chip {t.event.kind}">{t.event.kind === 'deliverable' ? 'Deliverable' : 'Done report'}</span>
          {#if deliverableURL(t.event)}<a class="btn small open-entry-btn" href={deliverableURL(t.event)} {...openTarget(deliverableURL(t.event))} title={tip(`Open: ${t.event.meta?.url || deliverableURL(t.event)}`, 'open-entry')}
              onclick={(ev) => openedEntry(ev, t)} onauxclick={(ev) => openedEntry(ev, t)}>Open</a>{/if}
          {#if t.unread && onread && t.event.kind === 'deliverable'}
            <button data-keys="none" class="btn small ghost dismiss-entry-btn" title={tip('Dismiss: mark it read without opening it', 'dismiss-entry')} onclick={() => onread(t.display_id, true)}>Dismiss</button>
          {/if}
        </div>
        {#if t.event.title}<div class="qtitle">{t.event.title}</div>{/if}
      {/if}
      {#if !fromAgent(t)}
        <div class="chips">
          {#if t.source === 'chat'}
            <span class="chip">given in chat</span>
          {:else}
            {#if t.behavior && t.behavior !== 'steer'}<span class="chip">{t.behavior === 'queue' ? 'after its turn' : 'stop and send'}</span>{/if}
            {#if t.delivery}
              {@const disposition = dispositionText(t.delivery)}
              <span class="chip ok" title={deliveryTitle(t.delivery)}>{disposition.startsWith('delivered') ? disposition : 'delivered · ' + disposition}</span>
            {:else if t.pending && !t.failure && !t.voice_failure}
              <span class="chip waiting">{t.pending}</span>
            {/if}
          {/if}
          {#if t.status === 'responded'}
            <span class="chip response">responded</span>
          {:else if t.status === 'no_response'}
            <span class="chip blocked" title="Delivered over 15 minutes ago with no response. Marking it read clears this.">no response yet</span>
          {:else if t.status === 'awaiting'}
            <span class="chip faint-chip">waiting for a response</span>
          {/if}
        </div>
        {#if t.delivery?.fallback}<div class="note">Sent as {t.delivery.behavior}: {t.delivery.fallback}</div>{/if}
        {#if t.compaction_note}<div class="note">{t.compaction_note}</div>{/if}
        {#if t.voice_failure && !t.delivery}
          <div class="failure" data-failure>
            <div><strong>Transcription failed</strong> · {t.voice_failure.error}</div>
            <div class="voice-actions">
              {#if t.voice_failure.retryable}
                <button class="btn small" {...off(undefined, [retrying === t.event.id, 'Wait: retrying'])} onclick={() => voiceAction(t, 'retry')} data-cmd="voice-retry">Retry transcription</button>
              {/if}
              <button class="btn small" {...off(undefined, [retrying === t.event.id, 'Wait: retrying'])} onclick={() => voiceAction(t, 'omit')} data-cmd="voice-omit">Send without recording</button>
            </div>
          </div>
        {/if}
        {#if t.failure && !t.delivery}
          <div class="failure" data-failure>
            <div><strong>{t.failure.retrying ? 'Retrying' : t.failure.uncertain ? 'Delivery unconfirmed' : 'Not delivered'}</strong> <span class="faint">({t.failure.age} ago)</span>: {t.failure.error}</div>
            {#if t.failure.resume}
              <div class="resume">
                <span class="faint">Resume its session by hand:</span>
                <code class="mono">{t.failure.resume}</code>
                <button data-keys="none" class="btn ghost small" data-copy onclick={() => copy(t.failure.resume)}>Copy</button>
              </div>
            {/if}
            {#if t.failure.uncertain}
              <div>Look for this message in the agent’s conversation before sending it again.</div>
              <div><button data-keys="none" class="btn small" {...off(undefined, [retrying === t.event.id, 'Wait: retrying'])} onclick={() => retry(t.event.id, true, t.failure.id)}>
                {retrying === t.event.id ? 'Queuing…' : 'Send again anyway'}
              </button></div>
            {:else if !t.failure.retrying}
              <div><button class="btn small" {...off(undefined, [retrying === t.event.id, 'Wait: retrying'])} onclick={() => retry(t.event.id)} data-cmd="deliver-retry">{retrying === t.event.id ? 'Queuing…' : 'Retry'}</button></div>
            {/if}
          </div>
        {/if}
        {#if notifyNote(t.notify)}<div class="note">{notifyNote(t.notify)}</div>{/if}
      {:else if t.event.meta?.asked}
        <div class="note">Answers what you asked in chat: {t.event.meta.asked}</div>
      {:else if t.re}
        <div class="note">Response to <a class="mono" href={'#e-' + t.re} onclick={(e) => { e.preventDefault(); document.getElementById('e-' + t.re)?.scrollIntoView({ block: 'center', behavior: 'smooth' }); }}>{t.re}</a></div>
      {/if}
      {#if currentBody && t.display_id === current}{@render currentBody()}
      {:else if t.event.body}<Markdown text={t.event.meta?.choices ? markersAsText(placedBody(t), t.event.meta.choices.questions) : placedBody(t)} media={t.media} />{/if}
      <Attachments media={restMedia(t)} />
      {/if}
    </li>
    {/if}
  {/each}
  {#each pending as message (message.key)}
    <li class="entry" class:answer={message.kind === 'answer'} class:message={message.kind === 'reply'}>
      <div class="head"><strong>{message.kind === 'answer' ? 'Your answer' : 'Your message'}</strong></div>
      {#if message.blocked}
        <div class="failure">
          <div><strong>Could not queue</strong>: {message.error}</div>
          <div>
            <button data-keys="none" class="btn small" onclick={() => retryPost(message.key)}>Retry</button>
            {#if message.body.text}<button data-keys="none" class="btn ghost small" data-copy onclick={() => copy(message.body.text)}>Copy text</button>{/if}
          </div>
        </div>
      {:else}
        <div class="chips"><span class="chip waiting" role="status">{message.error ? 'queued · reconnecting' : 'queued'}</span></div>
      {/if}
      {#if message.body.text}
        <Markdown text={message.body.text} />
      {:else if message.body.prompt === 'velocity-report'}
        <div class="note">Request for a velocity report</div>
      {/if}
      {#if message.body.media?.length}
        <div class="note">{message.body.media.map((ref) => ref.name).join(', ')}</div>
      {/if}
    </li>
  {/each}
</ol>

<style>
  .thread {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .entry {
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid transparent;
    scroll-margin: 80px;
    transition: box-shadow 0.3s;
  }
  .entry.answer {
    background: var(--ok-soft);
  }
  .entry.message {
    background: var(--default-soft);
  }
  .qtitle {
    font-weight: 600;
    margin: 4px 0 2px;
  }
  .entry.question {
    background: var(--panel);
    border-color: var(--line);
    border-left: 3px solid var(--blocked);
  }
  .entry.question.has-default {
    border-left-color: var(--default);
  }
  .entry.response {
    background: var(--panel);
    border-color: var(--line);
    border-left: 3px solid var(--response);
  }
  .entry.auto {
    padding: 4px 12px;
    font-size: 12.5px;
  }
  .entry.auto summary {
    cursor: pointer;
    list-style-position: inside;
  }
  .entry.auto .chip {
    font-size: 11px;
  }
  .entry.current {
    box-shadow: 0 0 0 2px var(--focus);
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 7px;
    font-size: 12.5px;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    margin-top: 6px;
  }
  .faint-chip {
    color: var(--muted);
  }
  .note {
    margin-top: 5px;
    font-size: 12px;
    color: var(--muted);
  }
  .note a {
    text-decoration: underline;
  }
  .failure {
    margin-top: 6px;
    padding: 7px 9px;
    border-radius: 8px;
    border-left: 3px solid var(--blocked);
    background: var(--panel);
    font-size: 12.5px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    overflow-wrap: anywhere;
  }
  .resume, .voice-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .resume code {
    font-size: 11.5px;
  }
  .entry :global(.md) {
    margin-top: 6px;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--default);
  }
  .idlink {
    margin-left: auto;
  }
  /* The fold chevron: a finger-sized target on a phone. */
  .entry-fold {
    display: inline-grid;
    place-items: center;
    width: 24px;
    height: 24px;
    margin: -4px -4px -4px -6px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .entry-fold:hover {
    background: var(--sunken);
    color: var(--text);
  }
  .entry-fold .chev {
    transition: transform 0.12s;
  }
  .entry.shut .entry-fold .chev {
    transform: rotate(-90deg);
  }
  /* A folded entry's first line: a row of its own under the heading. */
  .fold-line {
    order: 1;
    flex: 1 0 100%;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
  }
  .entry.shut {
    padding-top: 6px;
    padding-bottom: 6px;
  }
  .reply-btn {
    display: inline-grid;
    place-items: center;
    width: 24px;
    height: 24px;
    margin: -4px -4px -4px 0;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  .reply-btn:hover:not(:disabled),
  .reply-btn.on {
    background: var(--sunken);
    color: var(--text);
  }
</style>
