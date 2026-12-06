<script>
  // The Sync page: how this desk exchanges events with the other machines'
  // desks, as `agent-desk sync status` says it (GET api/sync, built by the
  // same function). Read only: tokens stay on the command line. It asks
  // again every few seconds while shown, and on any change to the desk, and
  // its ages tick every second on the desk's clock.
  import { get } from '../lib/api.js';
  import { go } from '../lib/route.svelte.js';
  import { ageText } from '../lib/format.js';

  let { stamp = '' } = $props();

  const GUIDE = 'https://github.com/NightMachinery/agent-desk/blob/main/docs/usage.md#desk-sync';
  const POLL = 5000;

  let info = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  // The desk's clock minus this device's, so ages read the desk's time.
  let skew = 0;
  let now = $state(Date.now());

  let seq = 0;
  async function load() {
    const mine = ++seq;
    try {
      const s = await get('sync');
      if (mine !== seq) return;
      const t = Date.parse(s.now);
      skew = Number.isNaN(t) ? 0 : t - Date.now();
      now = Date.now() + skew;
      info = s;
      error = '';
    } catch (err) {
      if (mine === seq) error = err.message;
    }
  }

  $effect(() => {
    stamp;
    load();
  });
  $effect(() => {
    const poll = setInterval(() => document.visibilityState === 'visible' && load(), POLL);
    const tick = setInterval(() => (now = Date.now() + skew), 1000);
    return () => {
      clearInterval(poll);
      clearInterval(tick);
    };
  });

  const ROLE = {
    hub: ['hub', 'The hub: this machine syncs with it'],
    fallback: ['fallback', 'Synced with only while the hub cannot be reached'],
    peer: ['peer', 'Synced with directly: every machine syncs with every other'],
    client: ['syncs with this hub', 'It syncs with this machine, the hub, which only answers'],
    '': ['not in the config', 'Not in [sync.peers] any more: known from an earlier exchange'],
  };
  const STATE = {
    live: ['Live', 'ok', 'An exchange in the last two minutes'],
    idle: ['Idle', '', 'No exchange in the last two minutes'],
    failing: ['Failing', 'blocked', "This machine's last try failed; it retries"],
    never: ['Never synced', '', 'No exchange yet'],
  };

  /** A time as a clock reading: today's to the second, older with its date. */
  function when(ts) {
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts;
    if (now - d.getTime() < 20 * 3600e3) return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
    return d.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
  }
  const ago = (ts) => {
    const a = ageText(ts, now);
    return a ? `${a} ago` : '';
  };

  const mode = $derived(info?.mode ?? '');
  const role = $derived.by(() => {
    if (!info) return '';
    if (mode === 'hub') return info.host === info.hub ? 'is the hub: the others sync with it' : 'syncs with the hub, and with the other machines while the hub is away';
    if (mode === 'peers') return 'syncs with every other machine';
    return 'syncs with nobody';
  });
  const serverDoes = $derived(mode === 'off' ? 'serves this desk' : info?.syncs ? 'serves this desk and syncs it' : "serves this desk and answers the others' syncs");
  // A peer this machine sends requests to has cursors worth showing.
  const dials = (p) => ['hub', 'fallback', 'peer'].includes(p.role);
</script>

<section class="sync-page">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ sync: false })}>← Back</button>
  </div>
  <h1>Sync</h1>
  <p class="faint lede">
    How this desk exchanges events with your other machines' desks, as <code>agent-desk sync status</code> says it.
    Read only: pairing and tokens stay on the command line.
  </p>

  {#if error}
    <p class="err" role="alert">Could not read the sync state: {error}</p>
  {/if}
  {#if !info}
    {#if !error}<p class="faint">Loading…</p>{/if}
  {:else}
    <dl class="summary">
      <dt>Mode</dt>
      <dd>
        {#if mode === 'off'}<span class="chip">Off</span>
        {:else if mode === 'hub'}<span class="chip ok">Hub</span> <span class="faint">through</span> <strong>{info.hub}</strong>
        {:else}<span class="chip ok">Peers</span>{/if}
      </dd>
      <dt>This machine</dt>
      <dd><strong>{info.host}</strong> <span class="faint">{role}</span></dd>
      <dt>Desk server</dt>
      <dd>
        {#if info.server}
          Running <span class="faint">(pid {info.server.pid}{#if info.server.since}, since {when(info.server.since)}{/if})</span>; it {serverDoes}.
          <span class="mono where">{info.server.listen}</span>
        {:else if info.syncs}
          <span class="warn">None runs here</span>, so nothing syncs this desk until one does (<code>agent-desk host</code>), or until <code>agent-desk sync now</code>.
        {:else}
          <span class="faint">None runs here.</span>
        {/if}
      </dd>
      {#if info.config}
        <dt>Config</dt>
        <dd class="mono where">{info.config}</dd>
      {/if}
    </dl>

    {#if mode === 'off'}
      <div class="off">
        <p><strong>Sync is off:</strong> the config names no <code>[sync.peers]</code>.</p>
        <p>
          To share this desk with your other machines, name them in <code>[sync]</code> in the config, pair each two once with
          <code>agent-desk sync token</code> and <code>agent-desk sync trust</code>, and keep a desk server running on each
          (<code>agent-desk host</code>).
        </p>
        <p><a class="link" href={GUIDE} target="_blank" rel="noreferrer">Desk sync in the guide</a></p>
      </div>
    {/if}

    {#if info.peers.length}
      <h2>{mode === 'off' ? 'Machines it synced with before' : 'Machines'} <span class="faint n">{info.peers.length}</span></h2>
      <ul class="peers">
        {#each info.peers as p (p.host)}
          {@const st = STATE[p.state] ?? [p.state, '', '']}
          {@const r = ROLE[p.role] ?? [p.role, '']}
          <li class="peer" class:failing={p.state === 'failing'}>
            <div class="head">
              <strong class="name">{p.host}</strong>
              <span class="chip {st[1]}" title={st[2]}>{#if p.state === 'live'}<span class="dot"></span>{/if}{st[0]}</span>
              <span class="role faint" title={r[1]}>{r[0]}</span>
            </div>
            {#if p.url}<div class="mono where url">{p.url}</div>{/if}
            <dl class="facts">
              {#if p.last_ok}
                <dt>{p.state === 'failing' ? 'Last worked' : 'Last exchange'}</dt>
                <dd><span title={p.last_ok}>{when(p.last_ok)}</span> <span class="faint">({ago(p.last_ok)})</span></dd>
              {:else if p.state !== 'failing'}
                <dt>Last exchange</dt>
                <dd class="faint">never</dd>
              {/if}
              {#if p.state === 'failing'}
                <dt>Failing since</dt>
                <dd><span title={p.failing_since}>{when(p.failing_since)}</span> <span class="faint">({ago(p.failing_since)})</span></dd>
                <dt>Error</dt>
                <dd class="err plain">{p.error}</dd>
              {/if}
              {#if dials(p) && (p.pushed || p.pulled)}
                <dt>Cursors</dt>
                <dd class="faint" title="Events go by number: this desk's up to the first were sent to it; its own up to the second were read">
                  sent up to #{p.pushed} of #{info.seq}; read up to its #{p.pulled}
                </dd>
              {/if}
            </dl>
            {#if !p.trusted}
              <p class="note faint">
                Its requests are refused here until <code>agent-desk sync trust {p.host}</code> (with its token, from <code>agent-desk sync token</code> there).
              </p>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if mode !== 'off'}
      <p class="faint">No other machine is named in <code>[sync.peers]</code>.</p>
    {/if}
  {/if}
</section>

<style>
  .sync-page {
    padding: max(16px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 20px 40px;
    max-width: 720px;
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
  }
  .summary,
  .facts {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 6px 14px;
    margin: 0;
  }
  .summary {
    padding: 12px 14px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--panel);
  }
  dt {
    color: var(--muted);
    font-size: 12.5px;
    line-height: 20px;
  }
  dd {
    margin: 0;
    min-width: 0;
    line-height: 20px;
  }
  .where {
    display: block;
    overflow-wrap: anywhere;
  }
  .warn {
    color: var(--accent);
    font-weight: 600;
  }
  .err {
    color: var(--blocked);
  }
  .plain {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .off {
    padding: 4px 14px;
    border: 1px dashed var(--line-strong);
    border-radius: 10px;
  }
  .off p {
    margin: 8px 0;
  }
  .link {
    color: var(--default);
    text-decoration: underline;
  }
  .peers {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .peer {
    padding: 10px 14px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--panel);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .peer.failing {
    border-color: var(--blocked);
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
  }
  .name {
    font-size: 15px;
  }
  .role {
    font-size: 12.5px;
  }
  .url {
    color: var(--muted);
  }
  .note {
    margin: 0;
    font-size: 12.5px;
  }
  /* A phone: the labels go above their values. */
  @media (max-width: 480px) {
    .sync-page {
      padding-left: 14px;
      padding-right: 14px;
    }
    .summary,
    .facts {
      grid-template-columns: 1fr;
      gap: 0;
    }
    dd + dt {
      margin-top: 8px;
    }
  }
</style>
