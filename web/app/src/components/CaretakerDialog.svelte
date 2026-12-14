<script>
  // Start a care-taker for agents out of quota: one agent that covers their
  // urgent and routine work until their quota returns, and keeps a care log
  // for each, which it gets when it wakes (prompt: caretaker.md). The user
  // picks which of the candidates it covers, its provider, model and effort
  // (ProviderPicker, as Replace does) and may add instructions.
  // One request starts one care-taker on one machine, so wards on several
  // machines get one care-taker each; a failure keeps the dialog open
  // without the wards already covered, so a retry starts no second one.
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { availableText } from '../lib/quotatime.js';
  import { profileOf, profileSummary } from '../lib/replace.js';
  import { byHost, pickCaretakerProvider, caretakerTitle } from '../lib/caretaker.js';
  import { short } from '../lib/format.js';
  import { off } from '../lib/why.js';
  import { SvelteSet } from 'svelte/reactivity';
  import Sheet from './Sheet.svelte';
  import ProviderPicker from './ProviderPicker.svelte';
  import VoiceArea from './VoiceArea.svelte';
  import { WAIT_VOICE } from '../lib/why.js';
  import { desk } from '../lib/desk.svelte.js';
  import { Uploads } from '../lib/uploads.svelte.js';
  import AttachChips from './AttachChips.svelte';

  /** wards: the candidate cards of api/quota; host: the machine this
   * dashboard runs on; presets: the [quota] profiles of the wards' machines. */
  let { wards = /** @type {any[]} */ ([]), host = '', presets = /** @type {string[]} */ ([]), onclose = () => {}, ondone = () => {} } = $props();

  const KEY = 'agent-desk:caretaker';
  const saved = (() => {
    try {
      return JSON.parse(localStorage.getItem(KEY) ?? '{}');
    } catch {
      return {};
    }
  })();
  const remembered = saved.models ?? {};

  // The candidates still to start for; a machine that has started its
  // care-taker drops its wards. A snapshot of the prop, on purpose.
  // svelte-ignore state_referenced_locally
  let list = $state([...wards]);
  const skipped = new SvelteSet(); // Paseo ids unchecked
  let providers = $state(/** @type {any[]} */ ([]));
  let loading = $state(true);
  let provider = $state('');
  let model = $state('');
  let thinking = $state('');
  let text = $state('');
  let textWaits = $state(false); // a recording in the instructions is not transcribed yet
  let starting = $state(false);
  let failed = $state('');
  let now = $state(Date.now());

  const chosen = $derived(list.filter((a) => !skipped.has(a.paseo)));
  const groups = $derived(byHost(chosen));
  // Files attached to the instructions: uploaded here, so only a care-taker
  // on this machine can read them.
  const files = new Uploads();
  const remoteHost = $derived(groups.map(([h]) => h).find((h) => h && h !== desk.host) ?? '');
  const remote = (a) => !!a.host && !!host && a.host !== host;
  const theirs = $derived(new Set(list.map((a) => a.provider)));
  const profile = $derived(profileOf(provider, model, thinking));
  const one = $derived(chosen.length === 1);

  function toggle(id) {
    if (skipped.has(id)) skipped.delete(id);
    else skipped.add(id);
  }

  function remember() {
    try {
      localStorage.setItem(KEY, JSON.stringify({ provider, models: { ...remembered, [provider]: { model, thinking } } }));
    } catch {
      // Private mode: the choice is not remembered.
    }
  }

  async function start(e) {
    e?.preventDefault();
    if (!profile || starting || !chosen.length || textWaits || files.uploading) return;
    if (files.refs.length && remoteHost) return void (failed = `Files attached here stay on ${desk.host}; a care-taker on ${remoteHost} cannot read them. Remove them, or pick only this machine's agents.`);
    starting = true;
    failed = '';
    const several = groups.length > 1;
    let at = '';
    try {
      for (const [h, group] of groups) {
        at = h;
        const res = await post('quota', { action: 'caretaker', targets: group.map((a) => a.paseo), profile, host: h, text: text.trim(), ...(files.refs.length && { media: files.refs }) });
        remember();
        toast(res.note || `Started a care-taker for ${group.length} agent${group.length === 1 ? '' : 's'}${several ? ' on ' + h : ''}.`, 'ok', 8000);
        const done = new Set(group.map((a) => a.paseo));
        list = list.filter((a) => !done.has(a.paseo));
      }
      ondone();
      close();
    } catch (err) {
      failed = several && at ? `On ${at}: ${err.message}` : err.message;
    } finally {
      starting = false;
    }
  }

  const close = () => onclose();

  // Re-render the reset countdowns every half minute.
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 30000);
    return () => clearInterval(t);
  });
</script>

<!-- A Sheet, so the keys work in it; Escape, a tap outside, q and Cancel close it. -->
<Sheet title={caretakerTitle(chosen.length ? chosen : list)} done="" width={540}
  bind:open={() => true, (v) => { if (!v) close(); }}>
  <form onsubmit={start}>
    <header>
      <p class="lead">
        {#if one}One agent covers its urgent and routine work until its quota returns, and logs what it does. It gets its role back, with that log, when it wakes.
        {:else}One agent covers their urgent and routine work until their quota returns, and logs what it does. Each gets its role back, with that log, when it wakes.{/if}
        {#if groups.length > 1}They run on {groups.length} machines, so one care-taker starts on each: {groups.map(([h]) => h).join(', ')}.{/if}
        {#if chosen.some(remote)}The providers and quota below are this machine's.{/if}</p>
    </header>

    <fieldset class="wards" disabled={starting}>
      <legend>Agents</legend>
      {#each list as a (a.paseo)}
        <label class="ward" class:off={skipped.has(a.paseo)}>
          <input type="checkbox" checked={!skipped.has(a.paseo)} onchange={() => toggle(a.paseo)} />
          <span class="name" title={a.title}>{a.title || short(a.paseo)}</span>
          <span class="meta faint">
            {#if remote(a)}<span class="host">on {a.host}</span>{/if}
            <span>{a.provider}</span>
            {#if availableText(a.seat, now)}<span class="seat" class:ok={a.seat.verdict === 'usable'}>{availableText(a.seat, now)}</span>{/if}
          </span>
        </label>
      {/each}
    </fieldset>

    <ProviderPicker bind:provider bind:model bind:thinking bind:providers bind:loading bind:failed
      initial={(ps) => pickCaretakerProvider(ps, list, saved.provider)} {remembered} {presets} disabled={starting}
      tag={(p) => (theirs.has(p.id) ? (list.length === 1 ? 'this agent’s' : 'theirs') : '')} who="the care-taker" />

    <label class="instructions">
      <span class="lbl">Instructions</span>
      <VoiceArea rows="3" bind:value={text} bind:pending={textWaits} disabled={starting} placeholder="Optional: what to watch, what to leave alone" onpaste={files.paste} ondrop={files.drop} />
    </label>
    <AttachChips uploads={files} disabled={starting} />

    {#if failed}<p class="err">{failed}</p>{/if}

    <footer>
      <span class="profile faint" title="The profile handed to launch_command">{profileSummary(providers, provider, model, thinking)}</span>
      <button data-cmd="sheet-close" type="button" class="btn" onclick={close}>Cancel</button>
      <button type="submit" class="btn primary" data-keys="none" {...off(undefined, [starting, 'Wait: starting the care-taker'], [textWaits, WAIT_VOICE], [files.uploading, 'Wait: a file is uploading'], [loading && !providers.length, 'Wait: loading the providers'], [!chosen.length, 'Check at least one agent'], [!profile, 'Pick a provider first'])}>
        {starting ? 'Starting…' : groups.length > 1 ? `Start ${groups.length} care-takers` : 'Start care-taker'}
      </button>
    </footer>
    <p class="keys faint">↑↓ provider · Tab to model, effort and instructions · Enter starts (a newline in the instructions) · Esc cancels</p>
  </form>
</Sheet>

<style>
  form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .lead {
    margin: 0;
    color: var(--muted);
    font-size: 13px;
    line-height: 1.45;
  }
  fieldset {
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
  }
  legend,
  .lbl {
    font-size: 11.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--muted);
    margin-bottom: 6px;
    padding: 0;
  }
  .wards {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 30vh;
    overflow-y: auto;
  }
  .ward {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 10px;
    padding: 6px 10px;
    border-radius: 8px;
    cursor: pointer;
    font-size: 14px;
  }
  .ward:hover {
    background: var(--sunken);
  }
  .ward.off .name {
    color: var(--muted);
    text-decoration: line-through;
  }
  .ward input {
    margin: 0;
    accent-color: var(--accent);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0 6px;
    font-size: 12px;
  }
  .meta span + span::before {
    content: '·';
    margin-right: 6px;
  }
  .meta .host {
    color: var(--accent);
    font-weight: 600;
  }
  .meta .seat {
    color: var(--blocked);
  }
  .meta .seat.ok {
    color: var(--ok);
  }
  .instructions {
    display: flex;
    flex-direction: column;
  }
  .instructions :global(textarea) {
    font: inherit;
    font-size: 14px;
    padding: 7px 8px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
    resize: vertical;
  }
  .err {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 13px;
    background: var(--blocked-soft);
    color: var(--blocked);
  }
  footer {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .profile {
    font-size: 12.5px;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .keys {
    margin: -6px 0 0;
    font-size: 11.5px;
    text-align: right;
  }
  @media (pointer: coarse) {
    .keys {
      display: none;
    }
  }
  @media (max-width: 480px) {
    .ward {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .meta {
      grid-column: 2;
      justify-content: flex-start;
    }
    footer {
      flex-wrap: wrap;
    }
    .profile {
      flex-basis: 100%;
    }
  }
</style>
