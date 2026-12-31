<script>
  import { onDestroy, untrack } from 'svelte';
  import { tip } from '../lib/shortcuts.js';
  // A text box that sends on ⌘/Ctrl+Enter, with optional quick replies.
  // Given a target, the Send button uses its resolved behaviour, a menu
  // beside it offers the others, and "Notify me" routes the response.
  // Files can be attached (the clip button, paste or drop): each is uploaded
  // at once and sent with the message; the session gets their paths.
  import { behaviorLabel, behaviorHelp, desktopText, awayChoice } from '../lib/format.js';
  import { get, upload } from '../lib/api.js';
  import { clearDraft, discardDrafts, filled, loadDraft, onDraftChange, saveDraft, watchDraft } from '../lib/drafts.js';
  import Icon from './Icon.svelte';
  import { toast } from '../lib/toast.svelte.js';
  import Sheet from './Sheet.svelte';
  import { VoiceBox } from '../lib/voicebox.svelte.js';
  import { spokenCount } from '../lib/voicetext.js';
  import AgentMention from './AgentMention.svelte';
  import VoiceButtons from './VoiceButtons.svelte';
  import VoiceNotes from './VoiceNotes.svelte';
  import { off } from '../lib/why.js';
  import { diag } from '../lib/tapdiag.js';
  import { openImage } from '../lib/viewer.svelte.js';

  // compose turns the typed text into what is sent (a question's picks plus
  // the text); ready allows sending with the box empty. draft names the box
  // (e.g. "reply:t-k2m9"): its text is saved until sent, and a new name
  // starts from that box's own draft, with no files or notify overrides
  // carried over from the last one.
  // alongside: buttons beside Send that send what is typed their own way,
  // { label, cmd, title, wrap(text), send }; wrap turns the text (maybe
  // empty) into the message, so they work with the box empty too; send, if
  // given, sends it in place of the box's own send (as send does). linked: other
  // drafts that Discard drops with this box's (a question's picks).
  // ondiscard(restore), when given, takes over after Discard (the item page
  // moves on, with Undo running restore); else a toast offers Undo.
  // active (bindable) says the box holds something unsent: text, files or
  // a recording; the item page keeps such a box docked in view.
  // wait, when set, says why Send must wait (a recording in the questions
  // above, components/Choices.svelte).
  let { wait = '', voiceNode = '', draft = '', id = undefined, label, placeholder, send, hint = '', quick = [], sendLabel = 'Send', target = null, compose = null, ready = false, alongside = [], linked = [], ondiscard = null, active = $bindable(false) } = $props();
  let text = $state('');
  let busy = $state(false);
  let menu = $state(false);
  let notifySheet = $state(false);
  let confirming = $state(false);
  let notify = $state({ desktop: '', remote: '' }); // overrides for this message
  const MAX_FILES = 8;
  let files = $state([]); // {key, name, size, status: uploading|ready|error, ref, error, url: an image's local preview}
  let picker = $state();
  let dragging = $state(false);
  let seq = 0;
  let textarea = $state();
  let missing = $state(null);
  let missingOpen = $state(false);
  // The voice side (lib/voicebox.svelte.js): the microphone, the tokens and
  // transcripts in the text, and its recordings, saved as voice:<draft>.
  const voice = new VoiceBox({ get: () => text, set: (v) => (text = v), el: () => textarea, node: () => voiceNode });
  $effect(() => {
    active = !!text.trim() || files.length > 0 || !!voice.capture || voice.has;
  });
  let closed = false;

  // An agent whose model hears gets a recording itself, not its transcript
  // (internal/cli/voiceaudio.go); asText sends the text instead.
  let hears = $state(false);
  let asText = $state(false);
  // The agent to ask about, by value: target is a new object at every live
  // update, and asking again each time would make the line below flicker.
  const listener = $derived(voice.has ? (target?.paseo ?? '') : '');
  $effect(() => {
    const paseo = listener;
    hears = false;
    if (!paseo) return;
    let live = true;
    get('hears', { paseo }).then((r) => live && (hears = !!r.hears), () => {});
    return () => (live = false);
  });
  const spoken = $derived(hears ? spokenCount(text, voice.entries) : 0);

  $effect(() => {
    void draft;
    return voice.watch();
  });

  onDestroy(() => {
    closed = true;
    stopWatch();
    voice.destroy();
  });

  let draftOf = null; // the box whose text is in the field
  let stopWatch = () => {};
  // This box's draft changed outside the field (Discard, its Undo, another
  // component): show it. linkedTick follows the linked drafts.
  let linkedTick = $state(0);
  function fromLocal() {
    const v = loadDraft(draftOf);
    const next = typeof v === 'string' ? v : '';
    if (next === text) return;
    text = next;
    voice.adopt();
  }
  $effect(() =>
    onDraftChange((key) => {
      if (key === draftOf) fromLocal();
      if (linked.includes(key)) linkedTick++;
    }),
  );
  const linkedFilled = $derived.by(() => {
    void linkedTick;
    return linked.some((k) => filled(loadDraft(k)));
  });
  // Drop this box's draft (and the linked ones) everywhere, with Undo.
  function discard() {
    const restore = discardDrafts([draftOf, 'voice:' + draftOf, ...linked]);
    text = '';
    voice.entries = [];
    if (ondiscard) ondiscard(restore);
    else toast('Draft discarded.', 'ok', 8000, { label: 'Undo', run: restore });
  }
  // The desk has a newer draft for this box, typed on another device (or
  // null: sent or emptied there).
  function fromDesk(k, v) {
    if (closed || draftOf !== k || busy) return;
    const next = typeof v === 'string' ? v : '';
    if (next === text) return;
    text = next;
    voice.adopt();
    if (next.trim()) toast('Picked up the draft from your other device.', 'info', 3000);
  }
  $effect(() => {
    const k = draft;
    const t = text;
    if (k !== draftOf) {
      draftOf = k;
      untrack(() => voice.open(k));
      text = loadDraft(k) ?? '';
      untrack(() => voice.adopt());
      clearFiles();
      asText = false;
      notify = { desktop: '', remote: '' };
      stopWatch();
      stopWatch = watchDraft(k, (v) => fromDesk(k, v));
      return;
    }
    saveDraft(k, t, !t.trim());
  });
  const uploading = $derived(files.some((f) => f.status === 'uploading'));
  const readyFiles = $derived(files.filter((f) => f.status === 'ready'));
  // Why Send is disabled right now, if it is (see lib/why.js).
  const SENDING = 'Wait: sending';
  const UPLOADING = 'Wait: the files are still uploading';
  const sendWhy = $derived(/** @type {[unknown, string][]} */ ([
    [busy, SENDING],
    [uploading, UPLOADING],
    [!!wait, wait],
    [!(text.trim() || ready || readyFiles.length || voice.has), 'Nothing to send yet: write a message, pick an option or attach a file'],
  ]));

  function sizeText(n) {
    return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} B`;
  }
  async function addFiles(list) {
    for (const file of list) {
      if (files.length >= MAX_FILES) {
        files.push({ key: ++seq, name: file.name, size: file.size, status: 'error', error: `at most ${MAX_FILES} files` });
        break;
      }
      const key = ++seq;
      const url = file.type?.startsWith('image/') ? URL.createObjectURL(file) : '';
      files.push({ key, name: file.name || 'pasted-file', size: file.size, status: 'uploading', url });
      try {
        const res = await upload(file);
        const f = files.find((x) => x.key === key);
        if (f) Object.assign(f, { status: 'ready', ref: res.ref, name: res.ref.name });
      } catch (err) {
        const f = files.find((x) => x.key === key);
        if (f) Object.assign(f, { status: 'error', error: err.message });
      }
    }
  }
  function removeFile(key) {
    for (const f of files) if (f.key === key && f.url) URL.revokeObjectURL(f.url);
    files = files.filter((f) => f.key !== key);
  }
  function clearFiles() {
    for (const f of files) if (f.url) URL.revokeObjectURL(f.url);
    files = [];
  }
  // An attached image stays viewable: a thumbnail on its chip, a larger
  // preview on hover (the tooltip), and the viewer on click.
  function viewFile(f) {
    const images = files.filter((x) => x.url).map((x) => ({ url: x.url, name: x.name }));
    openImage(images, images.findIndex((x) => x.url === f.url));
  }
  function onpaste(e) {
    const list = [...(e.clipboardData?.files ?? [])];
    if (list.length) {
      e.preventDefault();
      addFiles(list);
    } else {
      voice.paste(e);
    }
  }
  function ondrop(e) {
    dragging = false;
    const list = [...(e.dataTransfer?.files ?? [])];
    if (list.length) {
      e.preventDefault();
      addFiles(list);
    }
  }

  const def = $derived(target?.default_behavior || 'steer');
  const defSupport = $derived((target?.behaviors ?? []).find((b) => b.name === def));
  const others = $derived((target?.behaviors ?? []).filter((b) => b.name !== def));
  const mainLabel = $derived(def === 'steer' ? sendLabel : `${sendLabel === 'Send' ? '' : sendLabel + ': '}${behaviorLabel[def]}`);
  const resolved = $derived(target?.notify ?? null);
  const desktopNow = $derived(notify.desktop || resolved?.desktop || '');
  const remoteNow = $derived(notify.remote || resolved?.remote || '');
  const overridden = $derived(!!(notify.desktop || notify.remote));
  const remoteName = $derived(target?.remote_label || 'Phone');

  async function submit(value = text, behavior = '', allowMissing = false, via = send) {
    // Never silent: a press that sends nothing says why.
    const note = (outcome) => diag('send', { box: id, label: sendLabel, outcome });
    note(busy ? 'busy' : uploading ? 'uploading' : wait ? 'wait' : 'try');
    if (busy) return void toast('Still sending the last one…', 'info', 2500, null, 'composer-why');
    if (uploading) return void toast(UPLOADING, 'info', 3000, null, 'composer-why');
    if (wait) return void toast(wait, 'info', 3000, null, 'composer-why');
    const { used, ask: removed } = voice.sort(value);
    if (!allowMissing && removed.length) {
      missing = { value, behavior, removed, via };
      missingOpen = true;
      return;
    }
    if (compose) value = compose(value);
    if (!value.trim() && !readyFiles.length) return void (note('empty'), toast('Nothing to send yet: write a message, pick an option or attach a file', 'info', 3000, null, 'composer-why'));
    const key = draftOf;
    busy = true;
    try {
      const opts = {};
      if (behavior) opts.behavior = behavior;
      if (overridden) opts.notify = Object.fromEntries(Object.entries(notify).filter(([, v]) => v));
      if (readyFiles.length) opts.media = readyFiles.map((f) => f.ref);
      if (used.length) opts.voice_recordings = used.map(({ id }) => id);
      if (asText && spoken) opts.voice_as_text = true;
      const sent = await via(value, opts);
      note(sent ? 'sent' : 'not sent');
      if (sent) {
        if (draftOf === key) void voice.capture?.stop();
        clearDraft(key);
        clearDraft('voice:' + key);
        if (draftOf === key) {
          text = '';
          voice.remember([]);
          asText = false;
          notify = { desktop: '', remote: '' };
          clearFiles();
        }
      }
    } finally {
      busy = false;
    }
  }


  async function restoreMissing() {
    const choices = missing;
    missing = null;
    missingOpen = false;
    if (await voice.restore(choices.removed)) await submit(text, choices.behavior, true, choices.via);
  }

  // A press on one of its buttons never moves the focus. Focus entering the
  // box docks it (Detail's .msgbox:focus-within: on a phone its heading
  // hides), which moves the button between the touch and the click that
  // follows, so the click lands beside it and nothing is sent. The focus
  // moves at the mousedown a touch emulates; preventing that keeps the
  // layout still. (Keyboard focus is untouched.)
  function keepFocus(e) {
    if (e.target instanceof Element && e.target.closest('button')) e.preventDefault();
  }

  /** Sends what is in the box, as ⌘/Ctrl+Enter there does (for the
   * questions above it, components/Choices.svelte). */
  /** Attaches files from outside the box (a choices note they were pasted
   * or dropped into): they go with this answer. */
  export function attach(list) {
    void addFiles(list);
  }
  export function sendNow() {
    return submit();
  }

  function onkeydown(e) {
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      submit();
    }
  }
  function pick(b) {
    if (!b.supported) return;
    if (b.name === 'interrupt' && !confirming) {
      confirming = true;
      return;
    }
    menu = false;
    confirming = false;
    submit(text, b.name);
  }
  function setNotify(key, v) {
    notify[key] = v === resolved?.[key] ? '' : v;
  }
  const desktopChoices = $derived.by(() => {
    const base = ['origin', 'all', 'none'];
    const cur = resolved?.desktop;
    return cur && !base.includes(cur) ? [cur, ...base] : base;
  });
</script>

<!-- A press on its buttons keeps the focus in the text box: losing it
     shrinks a docked box and closes a phone's keyboard at once, so the
     button would move between press and release and the click be lost. -->
<div class="composer" class:dragging role="group" data-scope onmousedown={keepFocus}
  ondragover={(e) => { if (e.dataTransfer?.types?.includes('Files')) { e.preventDefault(); dragging = true; } }}
  ondragleave={() => (dragging = false)} {ondrop}>
  {#if label}<label class="label" for={id}>{label}</label>{/if}
  {#if target?.finished}
    <div class="finished">
      {target.finished === 'archived' ? 'Its Paseo agent is archived' : 'This session has finished'}; sending revives it.
    </div>
  {/if}
  {#if defSupport && !defSupport.supported}
    <div class="finished">Your default, {behaviorLabel[def].toLowerCase()}, is unavailable here: {defSupport.why}.</div>
  {/if}
  <textarea {id} class="input" rows="3" {placeholder} bind:this={textarea} bind:value={text} {onkeydown} {onpaste} onbeforeinput={voice.beforeinput} oncut={voice.oncut} disabled={busy}></textarea>
  <AgentMention el={textarea} node={voiceNode} paseo={target?.paseo ?? ''} />
  <VoiceNotes {voice} {text} />
  {#if spoken}
    <div class="spoken faint">
      <span>{asText ? 'The agent gets the text.' : spoken > 1 ? `The agent hears these ${spoken} recordings; the text is for you.` : 'The agent hears the recording; the text is for you.'}</span>
      <button type="button" data-cmd="voice-as-text" class="btn ghost small" {...off(tip(asText ? 'Send the recording itself, which this model hears' : 'Send the transcript in place of the recording', 'voice-as-text'), [busy, SENDING])} onclick={() => (asText = !asText)}>{asText ? 'Send the recording' : 'Send as text instead'}</button>
    </div>
  {/if}
  {#if files.length}
    <ul class="files">
      {#each files as f (f.key)}
        <li class="file {f.status}" class:has-thumb={!!f.url} title={f.error || ''}>
          {#if f.url}<button data-keys="none" class="thumb" data-tip-img={f.url} title={`${f.name}: click to view it larger`} onclick={() => viewFile(f)}><img src={f.url} alt="" /></button>{/if}
          <span class="fname">{f.name}</span>
          <span class="faint">{f.status === 'uploading' ? 'uploading…' : f.status === 'error' ? f.error : sizeText(f.ref?.size ?? f.size)}</span>
          <button data-keys="none" class="x" aria-label={`Remove ${f.name}`} onclick={() => removeFile(f.key)} {...off(undefined, [busy, SENDING])}>×</button>
        </li>
      {/each}
    </ul>
  {/if}
  <input bind:this={picker} type="file" multiple hidden onchange={(e) => { addFiles([...e.currentTarget.files]); e.currentTarget.value = ''; }} />
  <div class="bar">
    <button data-cmd="attach" class="btn ghost small attach" onclick={() => picker.click()}
      {...off(tip('Attach files: images, audio, video or anything else (you can also paste or drop them)', 'attach'), [busy, SENDING], [files.length >= MAX_FILES, `At most ${MAX_FILES} files per message`])} aria-label="Attach files">
      <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true"><path d="M10.5 4.5 5.8 9.2a1.3 1.3 0 0 0 1.9 1.9l5-5a2.7 2.7 0 0 0-3.8-3.8l-5 5a4 4 0 0 0 5.7 5.7l4.2-4.2" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
      <span class="lbl">Attach</span>
    </button>
    {#if voiceNode}<VoiceButtons {voice} node={voiceNode} why={[[busy, SENDING]]} />{/if}
    <!-- Always in the row, hidden with no draft: typing must not move Send
         to a second row (the item page docks this box). -->
    <button data-cmd="draft-discard" class="btn ghost small discard" class:idle={!(text.trim() || linkedFilled)} aria-label="Discard" tabindex={text.trim() || linkedFilled ? undefined : -1}
      onclick={discard} {...off(tip(linked.length ? 'Discard this draft: the text and your picks (Undo brings it back)' : 'Discard this draft (Undo brings it back)', 'draft-discard'), [busy, SENDING], [!(text.trim() || linkedFilled), 'Nothing to discard'])}>
      <Icon name="trash" size={14} />
    </button>
    {#each quick as q (q.label)}
      <button data-cmd="quick" class="btn small" onclick={() => submit(q.text)} {...off(tip(q.text, 'quick'), [busy, SENDING])}>{q.label}</button>
    {/each}
    {#if resolved}
      {@const notifyText = (remoteNow === 'off' ? 'Desktop only' : remoteNow === 'always' ? `${remoteName} too` : `${remoteName} when away`) + (overridden ? ' · changed' : '')}
      <button data-cmd="notify-menu" class="btn ghost small notify" class:set={overridden} onclick={() => (notifySheet = true)} title={tip(`Where the response to this notifies you: ${notifyText}`, 'notify-menu')} aria-label={`Notify: ${notifyText}`}>
        <span class="bell" aria-hidden="true">◔</span>
        <span class="notify-text">{notifyText}</span>
      </button>
    {/if}
    <span class="hint faint" title={hint || undefined}>{hint}</span>
    <div class="sends">
    {#each alongside as a (a.label)}
      <button data-cmd={a.cmd} class="btn small alongside" {...off(tip(a.title, a.cmd), [busy, SENDING], [uploading, UPLOADING], [!!wait, wait])} onclick={() => submit(a.wrap ? a.wrap(text.trim()) : text.trim(), '', false, a.send ?? send)}>{a.label}</button>
    {/each}
    <div class="split">
      <button data-cmd="send" class="btn primary small main" onclick={() => submit()} {...off(tip(behaviorHelp[def] || 'Send', 'send'), ...sendWhy)}>
        {busy ? 'Sending…' : mainLabel}
      </button>
      {#if others.length}
        <button data-cmd="send-menu" class="btn primary small more" aria-label="Other ways to send" {...off(tip('Other ways to send', 'send-menu'), ...sendWhy)} onclick={() => { confirming = false; menu = true; }}>
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="m2 3.5 3 3 3-3" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </button>
      {/if}
    </div>
    </div>
  </div>
</div>

<Sheet bind:open={missingOpen} title="Recording removed">
  {#if missing}
    <p>{missing.removed.length === 1 ? '1 recording is' : `${missing.removed.length} recordings are`} no longer in the text.</p>
    <div class="bar">
      <button data-keys="none" class="btn small" onclick={restoreMissing}>Put {missing.removed.length === 1 ? 'it' : 'them'} at the end</button>
      <button data-keys="none" class="btn small" onclick={() => { const choice = missing; missing = null; missingOpen = false; submit(choice.value, choice.behavior, true, choice.via); }}>Leave out</button>
    </div>
  {/if}
</Sheet>

<Sheet bind:open={menu} title="Send how?">
  <div class="choices">
    <button data-keys="none" class="choice current" onclick={() => { menu = false; submit(); }}>
      <span class="choice-name">{behaviorLabel[def]} <span class="faint">· default</span></span>
      <span class="choice-help">{defSupport && !defSupport.supported ? `Unavailable: ${defSupport.why}` : behaviorHelp[def]}</span>
    </button>
    {#each others as b (b.name)}
      <button data-keys="none" class="choice" class:danger={b.name === 'interrupt'} {...off(undefined, [!b.supported, `Unavailable: ${b.why}`])} aria-disabled={!b.supported} onclick={() => pick(b)}>
        <span class="choice-name">{behaviorLabel[b.name]}</span>
        <span class="choice-help">{b.supported ? behaviorHelp[b.name] : `Unavailable: ${b.why}`}</span>
      </button>
      {#if b.name === 'interrupt' && confirming}
        <div class="confirm">
          <p>This cancels the agent's running turn and loses its work in progress. Stop it and send?</p>
          <div class="confirm-bar">
            <button data-keys="none" class="btn small" onclick={() => (confirming = false)}>Cancel</button>
            <button data-keys="none" class="btn small stop" onclick={() => pick(b)}>Stop and send</button>
          </div>
        </div>
      {/if}
    {/each}
  </div>
</Sheet>

<Sheet bind:open={notifySheet} title="Notify me of the response">
  <div class="fields">
    <label class="field">
      <span class="field-name">Desktop</span>
      <select class="input" value={desktopNow} onchange={(e) => setNotify('desktop', e.currentTarget.value)}>
        {#each desktopChoices as v (v)}
          <option value={v}>{desktopText(v)}{v === resolved?.desktop ? ' (default)' : ''}</option>
        {/each}
      </select>
    </label>
    <label class="field">
      <span class="field-name">{remoteName}</span>
      <select class="input" value={remoteNow} onchange={(e) => setNotify('remote', e.currentTarget.value)}>
        {#each ['off', 'away', 'always'] as v (v)}
          <option value={v}>{awayChoice(v)}{v === resolved?.remote ? ' (default)' : ''}</option>
        {/each}
      </select>
    </label>
    <p class="faint small">For this message only. Standing defaults are under Settings.</p>
    {#if overridden}<button data-keys="none" class="btn small" onclick={() => (notify = { desktop: '', remote: '' })}>Back to the defaults</button>{/if}
  </div>
</Sheet>

<style>
  .spoken {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    font-size: 13px;
  }
  .composer {
    display: flex;
    flex-direction: column;
    gap: 8px;
    container-type: inline-size;
  }
  /* A narrow box shows Attach, Record voice and Recordings as icons (their
     tooltips name them), so Send keeps the row. */
  @container (max-width: 640px) {
    .lbl {
      display: none;
    }
    /* A phone: the bell alone (its tooltip says where), so Send keeps the
       row instead of wrapping to a second one. */
    .notify-text {
      display: none;
    }
    .attach {
      padding: 0 8px;
    }
  }
  .label {
    font-weight: 600;
    font-size: 13px;
  }
  .composer.dragging .input {
    outline: 2px dashed var(--accent);
    outline-offset: 2px;
  }
  .files {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .file {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 100%;
    padding: 3px 4px 3px 9px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--panel);
    font-size: 12.5px;
  }
  .file.has-thumb {
    padding-left: 3px;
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
    background: var(--sunken);
  }
  .thumb img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .file.error {
    border-color: var(--blocked);
    color: var(--blocked);
  }
  .fname {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 22ch;
  }
  .x {
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
    font-size: 15px;
    line-height: 1;
    padding: 0 4px;
  }
  .attach {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--muted);
  }
  .finished {
    font-size: 12.5px;
    padding: 7px 10px;
    border-radius: 8px;
    background: var(--accent-soft);
    color: var(--accent);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .discard {
    color: var(--muted);
    padding: 0 7px;
  }
  .discard.idle {
    visibility: hidden;
  }
  .discard:hover:not(:disabled) {
    color: var(--blocked);
  }
  .alongside {
    border-color: color-mix(in srgb, var(--deliverable) 45%, var(--line));
    color: var(--deliverable);
  }
  /* The hint gives way first: at most two lines, the height of a button,
     with the whole text in its tooltip, so Send keeps its row. */
  .hint {
    flex: 1 1 90px;
    min-width: 0;
    font-size: 12px;
    line-height: 1.3;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }
  .notify {
    color: var(--muted);
  }
  .notify.set {
    color: var(--default);
  }
  .bell {
    font-size: 12px;
  }
  /* Send, and any button that sends its own way (alongside), stay together
     at the end of the row. */
  .sends {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    margin-left: auto;
  }
  .split {
    display: inline-flex;
  }
  .split .main:not(:last-child) {
    border-top-right-radius: 0;
    border-bottom-right-radius: 0;
  }
  .split .more {
    border-top-left-radius: 0;
    border-bottom-left-radius: 0;
    border-left: 1px solid color-mix(in srgb, var(--panel) 35%, transparent);
    padding: 0 7px;
  }
  .choices {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .choice {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    text-align: left;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--line);
    background: var(--panel);
    color: var(--text);
    font: inherit;
    cursor: pointer;
  }
  .choice:hover:not(:disabled) {
    border-color: var(--line-strong);
    background: var(--sunken);
  }
  .choice:disabled {
    cursor: not-allowed;
    opacity: 0.55;
  }
  .choice.current {
    border-color: var(--line-strong);
  }
  .choice.danger .choice-name {
    color: var(--blocked);
  }
  .choice-name {
    font-weight: 600;
    font-size: 13.5px;
  }
  .choice-help {
    font-size: 12.5px;
    color: var(--muted);
  }
  .confirm {
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--blocked-soft);
    font-size: 13px;
  }
  .confirm p {
    margin: 0 0 8px;
  }
  .confirm-bar {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }
  .stop {
    background: var(--blocked);
    border-color: var(--blocked);
    color: #fff;
  }
  .fields {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .field-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--muted);
  }
  .small {
    font-size: 12px;
    margin: 0;
  }
  @media (max-width: 900px) {
    .hint {
      flex-basis: 100%;
      order: 9;
    }
  }
</style>
