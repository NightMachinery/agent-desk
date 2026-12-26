<script>
  // The Bin page: what was deleted from the desk (agent-desk delete, or
  // Delete on a node), as GET api/bin lists it: a path, or single items
  // (agent-desk delete --item). Each delete waits here until
  // bin.days have passed; Restore brings it back, Delete now erases it on
  // every machine.
  import { get, post } from '../lib/api.js';
  import { go, href } from '../lib/route.svelte.js';
  import { ageText } from '../lib/format.js';
  import { failed } from '../lib/errors.svelte.js';
  import { toast } from '../lib/toast.svelte.js';

  let { stamp = '' } = $props();
  let doc = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  let confirming = $state('');
  let busy = $state('');
  let now = $state(Date.now());

  let seq = 0;
  async function load() {
    const mine = ++seq;
    try {
      const r = await get('bin');
      if (mine !== seq) return;
      doc = r;
      error = '';
      now = Date.now();
    } catch (err) {
      if (mine === seq) error = err.message;
    }
  }
  $effect(() => {
    stamp;
    load();
  });

  const held = $derived((doc?.entries ?? []).filter((e) => !e.restored && !e.purged));
  const past = $derived((doc?.entries ?? []).filter((e) => e.restored || e.purged).slice(0, 20));

  /** How long it can still be restored. */
  function erasesIn(e) {
    const ms = Date.parse(e.erases) - now;
    if (!(ms > 0)) return 'expired, erased within the hour';
    const h = Math.round(ms / 3600e3);
    return `can be restored for ${h < 1 ? 'under an hour' : h < 48 ? `${h} h` : `${Math.round(h / 24)} days`}`;
  }

  async function act(e, action) {
    if (action === 'purge' && confirming !== e.id) return void (confirming = e.id);
    confirming = '';
    busy = e.id;
    try {
      const r = await post('bin', { id: e.id, action });
      toast(r.message, 'ok', 4500);
      load();
    } catch (err) {
      failed(err);
    } finally {
      busy = '';
    }
  }
</script>

<section class="bin-page">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ bin: false })}>← Back</button>
  </div>
  <h1>Bin</h1>
  <p class="faint lede">
    What was deleted from the desk, on every machine. It is erased {doc?.days ?? 7} days after its delete (the setting <code>bin.days</code>); until then Restore
    brings it all back. <code>agent-desk bin empty</code> in a terminal erases everything here at once.
  </p>
  {#if error}<p class="err" role="alert">Could not read the bin: {error}</p>{/if}
  {#if !doc}
    {#if !error}<p class="faint">Loading…</p>{/if}
  {:else}
    <h2>Held <span class="n">{held.length}</span></h2>
    {#if !held.length}<p class="faint">Empty. Delete a project, run or role from its page (the Delete button), or with <code>agent-desk delete</code>, which also takes single items (<code>--item</code>).</p>{/if}
    <ul>
      {#each held as e (e.id)}
        <li data-bin={e.id} tabindex="-1">
          <div class="head">
            {#if e.forget}<span class="name" title="agent-desk forget (/nohistory) erased a session: its desk items, transcripts and logs wait here, named nowhere else">A forgotten session</span>{:else if e.ids}<span class="name">{e.name}</span>{:else}<code class="name">{e.target}</code>{/if}
            <span class="faint" title={`Until ${new Date(e.erases).toLocaleString()}`}>{e.events} events, {erasesIn(e)}</span>
            <span class="spacer"></span>
            <button class="btn small" data-cmd="bin-restore" disabled={busy === e.id || !(Date.parse(e.erases) > now)} onclick={() => act(e, 'restore')}>Restore</button>
            {#if confirming === e.id}
              <button class="btn small" data-keys="none" onclick={() => (confirming = '')}>Keep it</button>
            {/if}
            <button class="btn small" class:danger={confirming === e.id} data-cmd="bin-purge" disabled={busy === e.id} onclick={() => act(e, 'purge')}
              >{confirming === e.id ? `Erase ${e.events} events for good` : 'Delete now'}</button
            >
          </div>
          <div class="facts faint">
            Deleted {ageText(e.at, now)} ago by {e.by}{#if e.why}: {e.why}{/if}.
          </div>
        </li>
      {/each}
    </ul>
    {#if past.length}
      <h2>Restored and erased</h2>
      <ul class="ended">
        {#each past as e (e.id)}
          <li class="faint">
            {#if e.forget}A forgotten session: {e.restored ? 'restored' : 'erased'}{:else if e.ids}{#if e.restored && e.items?.length === 1}<a href={href({ item: e.items[0].id, bin: false })}>{e.name}</a>{:else}{e.name}{/if}: {e.restored ? 'restored' : 'erased'}{:else if e.restored}<a class="mono" href={href({ path: e.target, bin: false })}>{e.target}</a>: restored{:else}<code>{e.target}</code>: erased{/if}, deleted {ageText(e.at, now)} ago by {e.by}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .bin-page {
    padding: max(16px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 20px 40px;
    max-width: 760px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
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
  .lede {
    margin: 0;
    font-size: 13px;
  }
  code {
    font-family: var(--mono);
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  li[data-bin] {
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 10px 12px;
    background: var(--panel);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .name {
    font-size: 14px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .spacer {
    flex: 1;
  }
  .facts {
    margin-top: 6px;
    font-size: 12.5px;
  }
  .danger {
    background: var(--blocked);
    color: #fff;
    border-color: var(--blocked);
  }
  .ended {
    gap: 2px;
    font-size: 12.5px;
  }
</style>
