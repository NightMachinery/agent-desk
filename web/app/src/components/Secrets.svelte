<script>
  // The Secrets page: every secret given to an agent (ask --secret), on any
  // machine, as the desk records it (GET api/secrets): no values, which only
  // the Keychain of the agent's machine holds. Who may use each, until when,
  // its last use and the command; Revoke deletes it there.
  import { get, post } from '../lib/api.js';
  import { go, href } from '../lib/route.svelte.js';
  import { ageText } from '../lib/format.js';
  import { failed } from '../lib/errors.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { secretUntil } from '../lib/secrets.js';

  let { stamp = '' } = $props();
  let doc = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  let confirming = $state('');
  let now = $state(Date.now());

  let seq = 0;
  async function load() {
    const mine = ++seq;
    try {
      const r = await get('secrets');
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

  const key = (s) => s.host + '/' + s.name;
  const live = $derived((doc?.secrets ?? []).filter((s) => !s.revoked && !s.expired));
  const ended = $derived((doc?.secrets ?? []).filter((s) => s.revoked || s.expired).slice(-20).reverse());

  async function revoke(s) {
    if (confirming !== key(s)) return void (confirming = key(s));
    confirming = '';
    try {
      const r = await post('secret', { action: 'revoke', name: s.name, host: s.host });
      toast(r.note || `Revoked ${s.name}: deleted from the Keychain on ${s.host}.`, r.note ? 'info' : 'ok', r.note ? 9000 : 4500);
      load();
    } catch (err) {
      failed(err);
    }
  }
</script>

<section class="secrets-page">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ secrets: false })}>← Back</button>
  </div>
  <h1>Secrets</h1>
  <p class="faint lede">
    What agents asked for with <code>ask --secret</code> and you gave. Each value is only in the Keychain of the agent's machine; agents use it through
    <code>agent-desk secret run</code> without seeing it.
  </p>
  {#if error}<p class="err" role="alert">Could not read the secrets: {error}</p>{/if}
  {#if !doc}
    {#if !error}<p class="faint">Loading…</p>{/if}
  {:else}
    <h2>In use <span class="n">{live.length}</span></h2>
    {#if !live.length}<p class="faint">None. When an agent asks for one, its question has a password field.</p>{/if}
    <ul>
      {#each live as s (key(s))}
        <li data-secret={key(s)} tabindex="-1">
          <div class="head">
            <code class="name">{s.name}</code>
            <span class="faint">on {s.host}, {secretUntil(s, now)}</span>
            {#if s.each}<span class="chip" title="Every use asks you first, showing the full command">each use approved</span>{/if}
            <span class="spacer"></span>
            {#if confirming === key(s)}
              <button class="btn small" data-keys="none" onclick={() => (confirming = '')}>Keep it</button>
            {/if}
            <button class="btn small" class:danger={confirming === key(s)} data-cmd="secret-revoke" onclick={() => revoke(s)}>{confirming === key(s) ? `Revoke ${s.name}` : 'Revoke'}</button>
          </div>
          <div class="facts faint">
            Given to {s.owner}{#if s.agents?.length}; also {s.agents.join(', ')}{/if}
            {#if s.request}(<a class="mono" href={href({ item: s.request, secrets: false })}>{s.request}</a>){/if}.
            {#if s.uses}Used {s.uses}×, last {ageText(s.last_use, now)} ago by {s.last_by}: <code>{s.last_command}</code>{:else}Not used yet.{/if}
          </div>
        </li>
      {/each}
    </ul>
    {#if ended.length}
      <h2>Ended</h2>
      <ul class="ended">
        {#each ended as s (key(s))}
          <li class="faint"><code>{s.name}</code> on {s.host}: {secretUntil(s, now)}{#if s.uses}, used {s.uses}×{/if}</li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .secrets-page {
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
  li[data-secret] {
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
