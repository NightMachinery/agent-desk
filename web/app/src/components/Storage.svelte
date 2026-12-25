<script>
  // The Storage page: what takes space on this machine, what a cleanup
  // (sweep.go) would take now and why the rest stays, as GET api/storage
  // tells it; the switch for the daily cleanup; and the sessions waiting in
  // its bin, each with Put back.
  import { get, post } from '../lib/api.js';
  import { go } from '../lib/route.svelte.js';
  import { ageText } from '../lib/format.js';
  import { failed } from '../lib/errors.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { off } from '../lib/why.js';

  let { stamp = '' } = $props();
  let doc = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  let confirming = $state(false);
  let busy = $state('');

  let seq = 0;
  async function load() {
    const mine = ++seq;
    try {
      const r = await get('storage');
      if (mine !== seq) return;
      doc = r;
      error = '';
    } catch (err) {
      if (mine === seq) error = err.message;
    }
  }
  $effect(() => {
    stamp;
    load();
  });
  // A cleanup runs for minutes: look again until it is done.
  $effect(() => {
    if (!doc?.running) return;
    const t = setTimeout(load, 3000);
    return () => clearTimeout(t);
  });

  const dueSize = $derived((doc?.kinds ?? []).reduce((n, k) => n + k.due_size, 0));
  const biggest = $derived(Math.max(1, ...(doc?.kinds ?? []).map((k) => k.size)));
  const names = { codex: 'Codex', claude: 'Claude Code', agy: 'Antigravity' };

  function size(n) {
    if (n >= 1e9) return `${(n / 1e9).toFixed(1)} GB`;
    if (n >= 1e6) return `${Math.round(n / 1e6)} MB`;
    return `${Math.ceil(n / 1e3)} KB`;
  }
  const many = (n, what) => `${n.toLocaleString()} ${what}${n === 1 ? '' : 's'}`;

  function lastText(r) {
    const parts = [`moved ${many(r.sessions, 'session')} (${size(r.bytes)}) to its bin`];
    if (r.files) parts.push(`deleted ${many(r.files, 'file')} (${size(r.file_size)})`);
    if (r.erased) parts.push(`erased ${many(r.erased, 'session')} for good (${size(r.freed)})`);
    if (r.restored) parts.push(`put back ${r.restored} pinned or in use again`);
    return `Last cleanup, ${ageText(r.at, Date.now())} ago: ${parts.join(', ')}.${r.left ? ` ${many(r.left, 'session')} left for the next one.` : ''}`;
  }

  async function act(what, body, path = 'storage') {
    confirming = false;
    busy = what;
    try {
      const r = await post(path, body);
      toast(r.message || r.note || 'Saved.', 'ok', 4000);
      await load();
    } catch (err) {
      failed(err);
    } finally {
      busy = '';
    }
  }
  const sweep = () => (confirming ? act('sweep', { action: 'sweep' }) : (confirming = true));
  const daily = (on) => act('daily', { scope: '', key: 'sweep.daily', value: on ? 'on' : 'off' }, 'pref');
</script>

<section class="storage-page">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ storage: false })}>← Back</button>
  </div>
  <h1>Storage</h1>
  <p class="faint lede">
    Old session transcripts and replaced app builds on {doc?.host ?? 'this machine'}. A cleanup never takes a session that is pinned, running or not yet archived in Paseo, nor
    anything such a session started. Notices, answers and tasks stay.
  </p>
  {#if error}<p class="err" role="alert">Could not read the storage: {error}</p>{/if}
  {#if !doc}
    {#if !error}<p class="faint">Measuring…</p>{/if}
  {:else}
    {#if doc.error}<p class="err" role="alert">A cleanup would take no session now: {doc.error}</p>{/if}
    <div class="now">
      <span><strong>{size(dueSize)}</strong> can go now{#if doc.free}, {size(doc.free)} free on the disk{/if}</span>
      <span class="spacer"></span>
      {#if confirming}<button class="btn small" data-keys="none" onclick={() => (confirming = false)}>Not now</button>{/if}
      <button
        class="btn small"
        class:danger={confirming}
        data-cmd="storage-clean"
        {...off(undefined, [doc.running, 'A cleanup is running'], [!!busy, 'Working on it'], [!dueSize, 'Nothing to clean up'])}
        onclick={sweep}>{doc.running ? 'Cleaning up…' : confirming ? `Clean up ${size(dueSize)}` : 'Clean up now'}</button
      >
    </div>
    {#if confirming}
      <p class="faint small">Sessions wait {doc.days} days in a bin, where you can put them back; after that they are gone, and cannot be resumed or searched. Replaced builds go at once.</p>
    {/if}
    <label class="daily">
      <input type="checkbox" data-cmd="storage-daily" checked={doc.daily} disabled={busy === 'daily'} onchange={(e) => daily(e.currentTarget.checked)} />
      Clean up once a day, on every machine
    </label>
    {#if doc.last}
      <p class="faint small">{lastText(doc.last)}</p>
      {#each doc.last.errors ?? [] as e, i (i)}<p class="err small">{e}</p>{/each}
    {/if}

    <ul>
      {#each doc.kinds as k (k.key)}
        <li>
          <div class="head">
            <span class="name">{k.name}</span>
            <span class="spacer"></span>
            <span>{size(k.size)}</span>
          </div>
          <div class="gauge" aria-hidden="true">
            <i class="due" style:width="{(100 * k.due_size) / biggest}%"></i><i class="rest" style:width="{(100 * (k.size - k.due_size)) / biggest}%"></i>
          </div>
          <div class="facts">
            {#if k.due}<strong>{size(k.due_size)}</strong> can go ({k.due.toLocaleString()} of {k.count.toLocaleString()}){:else}Nothing to go{/if}
            <span class="faint">· {k.rule}</span>
          </div>
          {#if k.kept?.length}
            <details>
              <summary class="faint">Why {size(k.size - k.due_size)} stays</summary>
              {#each k.kept as r (r.why)}<div class="small faint">{size(r.size)} · {r.count.toLocaleString()} {r.why}</div>{/each}
            </details>
          {/if}
        </li>
      {/each}
    </ul>

    <h2>In its bin <span class="n">{doc.swept_count.toLocaleString()}{doc.swept_count ? `, ${size(doc.swept_size)}` : ''}</span></h2>
    {#if !doc.swept_count}
      <p class="faint">Empty.</p>
    {:else}
      <ul class="swept">
        {#each doc.swept as s (s.tool + s.id)}
          <li data-swept={s.id} tabindex="-1">
            <div class="head">
              <span class="title">{s.title || s.id}</span>
              <span class="spacer"></span>
              <button class="btn small" data-cmd="storage-restore" disabled={!!busy || doc.running} onclick={() => act(s.id, { action: 'restore', id: s.id })}>Put back</button>
            </div>
            <div class="facts faint">{names[s.tool]}{s.worker ? ' worker' : ''} · {size(s.size)} · erased {new Date(s.erases).toLocaleDateString([], { day: 'numeric', month: 'short' })}</div>
          </li>
        {/each}
      </ul>
      {#if doc.swept_count > doc.swept.length}
        <p class="faint small">{(doc.swept_count - doc.swept.length).toLocaleString()} more: <code>agent-desk sweep list</code></p>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .storage-page {
    padding: max(16px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 20px 40px;
    max-width: 760px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .bar,
  .now,
  .head,
  .daily {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .head {
    flex-wrap: nowrap;
  }
  h1 {
    margin: 4px 0 0;
  }
  h2 {
    margin: 12px 0 0;
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--muted);
  }
  .n {
    font-weight: 500;
  }
  p {
    margin: 0;
  }
  .lede {
    font-size: 13px;
  }
  .small {
    font-size: 12.5px;
  }
  .err {
    overflow-wrap: anywhere;
  }
  code {
    font-family: var(--mono);
    font-size: 12px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  li {
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 10px 12px;
    background: var(--panel);
  }
  .name {
    font-size: 14px;
    font-weight: 600;
  }
  .title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13.5px;
  }
  .head .btn {
    flex: none;
  }
  .spacer {
    flex: 1;
  }
  .gauge {
    display: flex;
    gap: 2px;
    height: 6px;
    margin: 6px 0;
  }
  .gauge i {
    border-radius: 3px;
  }
  .due {
    background: var(--accent);
  }
  .rest {
    background: var(--line);
  }
  .facts,
  details {
    font-size: 12.5px;
  }
  .danger {
    background: var(--blocked);
    color: #fff;
    border-color: var(--blocked);
  }
</style>
