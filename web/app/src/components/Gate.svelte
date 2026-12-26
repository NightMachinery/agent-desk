<script>
  // The Codex gate page: which programs on another machine use this one's
  // Codex accounts, in which order, and how much of each stays free, as GET
  // api/gate tells it. Each change writes one setting (POST api/gate).
  import { get, post } from '../lib/api.js';
  import { go } from '../lib/route.svelte.js';
  import { ageText } from '../lib/format.js';
  import { failed } from '../lib/errors.svelte.js';
  import { toast } from '../lib/toast.svelte.js';
  import { off, BUSY } from '../lib/why.js';
  import { day, loginState, programState, share, usedText } from '../lib/gate.js';

  let { stamp = '' } = $props();
  let doc = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  let busy = $state(false);
  let host = $state('');
  let adding = $state('');
  let removing = $state('');
  /** The shares being typed, by place. */
  let typed = $state(/** @type {Record<string, { weekly: string, short: string, hours: number }>} */ ({}));

  let seq = 0;
  async function load() {
    const mine = ++seq;
    try {
      const r = await get('gate');
      if (mine !== seq) return;
      doc = r;
      host ||= r.host;
      error = '';
    } catch (err) {
      if (mine === seq) error = err.message;
    }
  }
  $effect(() => {
    stamp;
    load();
  });
  // The gate answers a change a moment later.
  $effect(() => {
    const t = setInterval(load, 15000);
    return () => clearInterval(t);
  });

  async function act(action, gate, said = 'Saved.') {
    busy = true;
    try {
      await post('gate', { action, gate });
      toast(said, 'ok', 3000);
      await load();
      return true;
    } catch (err) {
      failed(err);
      return false;
    } finally {
      busy = false;
    }
  }
  const save = (p, over, said) => act('program', { program: p.name, accounts: p.accounts.map((a) => a.name), wait: p.wait, paused: p.paused, ...over }, said);
  function move(p, i, by) {
    const names = p.accounts.map((a) => a.name);
    [names[i], names[i + by]] = [names[i + by], names[i]];
    save(p, { accounts: names });
  }
  async function add() {
    const name = adding.trim();
    if (await act('program', { program: name, accounts: [] }, `Added ${name}: now give it an account.`)) adding = '';
  }
  async function remove(p) {
    if (removing !== p.name) return void (removing = p.name);
    removing = '';
    await act('program-remove', { program: p.name }, `Removed ${p.name}.`);
  }

  const place = (program, account) => `${program}/${account}`;
  function edit(program, account, kept) {
    typed[place(program, account)] = { weekly: String(kept.weekly), short: String(kept.short), hours: 0 };
  }
  async function keep(program, account, weekly, short, hours, said) {
    if (await act('keep', { program, account, weekly, short, hours }, said)) delete typed[place(program, account)];
  }
  const left = (kept) => (kept.weekly === kept.short ? (kept.weekly ? `${kept.weekly}% stays free` : 'may be used up') : `${kept.weekly}% of the week and ${kept.short}% of the 5 hours stay free`);
</script>

{#snippet shares(program, account, kept, max)}
  {@const t = typed[place(program, account)]}
  {#if t}
    {@const w = share(t.weekly, max)}
    {@const s = share(t.short, max)}
    <form
      class="shares"
      onsubmit={(e) => {
        e.preventDefault();
        if (w !== null && s !== null) keep(program, account, w, s, t.hours);
      }}
    >
      <label>Week <input class="input num" inputmode="decimal" bind:value={t.weekly} aria-label="Percent of the week kept free" />%</label>
      <label>5 hours <input class="input num" inputmode="decimal" bind:value={t.short} aria-label="Percent of the 5 hours kept free" />%</label>
      {#if program}
        <select class="input" bind:value={t.hours} aria-label="For how long">
          <option value={0}>for good</option><option value={5}>for 5 hours</option><option value={24}>for a day</option><option value={168}>for a week</option>
        </select>
      {/if}
      <button class="btn small" data-keys="none" {...off(undefined, [busy, BUSY], [w === null || s === null, `A percent from 0 to ${max}`])}>Save</button>
      <button class="btn small ghost" type="button" data-keys="none" onclick={() => delete typed[place(program, account)]}>Cancel</button>
    </form>
  {:else}
    <div class="shares">
      <span>{left(kept)}{#if kept.until}{' '}until {day(new Date(kept.until).getTime())}{/if}{#if program && !kept.set}<span class="faint">, as for everyone</span>{/if}</span>
      <button class="btn small ghost" data-keys="none" onclick={() => edit(program, account, kept)}>Change</button>
      {#if program && (kept.weekly || kept.short)}
        <button class="btn small ghost" data-keys="none" title="Nothing is kept free of {account} for {program}, for a day" {...off(undefined, [busy, BUSY])} onclick={() => keep(program, account, 0, 0, 24, `${program} may use all of ${account} for a day.`)}
          >Allow all for a day</button
        >
      {/if}
      {#if kept.set}
        <button class="btn small ghost" data-keys="none" {...off(undefined, [busy, BUSY])} onclick={() => keep(program, account, null, null, 0, 'Back to the usual share.')}>{program ? 'End this' : 'Keep nothing'}</button>
      {/if}
    </div>
  {/if}
{/snippet}

<section class="gate-page">
  <div class="bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ gate: false })}>← Back</button>
  </div>
  <h1>Codex gate</h1>
  <p class="faint lede">
    Programs on another machine use your Codex accounts through a gate there. They get answers, never a login: the gate holds only tokens that end by themselves, and no account with Gmail or
    another app connected.
  </p>
  {#if error}<p class="err" role="alert">Could not read it: {error}</p>{/if}
  {#if !doc}
    {#if !error}<p class="faint">Reading…</p>{/if}
  {:else}
    <form
      class="now"
      onsubmit={(e) => {
        e.preventDefault();
        act('host', { host: host.trim() });
      }}
    >
      <label class="host">Machine <input class="input" bind:value={host} placeholder="its ssh name" autocapitalize="off" spellcheck="false" /></label>
      {#if host.trim() !== doc.host}
        <button class="btn small" data-keys="none" {...off(undefined, [busy, BUSY])}>{host.trim() ? 'Save' : 'Turn off'}</button>
      {/if}
      <span class="spacer"></span>
      {#if doc.host}
        <button type="button" class="btn small" data-cmd="gate-pause" {...off(undefined, [busy, BUSY])} onclick={() => act('pause', { paused: !doc.paused }, doc.paused ? 'Every program may go on.' : 'Every program is stopped.')}
          >{doc.paused ? 'Let every program go on' : 'Stop every program'}</button
        >
      {/if}
    </form>
    {#if doc.host && !host.trim()}
      <p class="faint small">Turning it off stops the updates and takes nothing back. Stop every program first, or remove them below.</p>
    {/if}
    {#if !doc.here}
      <p class="faint small">{doc.hub} keeps the gate in line; its page also shows what the gate says.</p>
    {:else if doc.host}
      {#if doc.gate.error}<p class="err small" role="alert">Last look failed: {doc.gate.error}</p>
      {:else if !doc.gate.at.startsWith('0001')}<p class="faint small">In step {ageText(doc.gate.at, Date.now())} ago.{doc.gate.state?.stopped ? ' The gate was stopped by its own switch.' : ''}</p>{/if}
    {/if}

    <h2>Programs</h2>
    <ul>
      {#each doc.programs as p (p.name)}
        {@const st = programState(doc, p.name)}
        <li data-program={p.name} tabindex="-1">
          <div class="head">
            <span class="name">{p.name}</span>
            <span class="small" class:err={st.bad} class:faint={!st.bad}>{st.text}</span>
            <span class="spacer"></span>
            <button class="btn small" data-cmd="gate-program-pause" {...off(undefined, [busy, BUSY])} onclick={() => save(p, { paused: !p.paused }, p.paused ? `${p.name} may go on.` : `${p.name} is stopped.`)}>{p.paused ? 'Go on' : 'Stop'}</button>
            {#if removing === p.name}<button class="btn small" data-keys="none" onclick={() => (removing = '')}>Not now</button>{/if}
            <button class="btn small ghost" class:danger={removing === p.name} data-cmd="gate-program-remove" {...off(undefined, [busy, BUSY])} onclick={() => remove(p)}>{removing === p.name ? `Remove ${p.name}` : 'Remove'}</button>
          </div>
          <ol>
            {#each p.accounts as a, i (a.name)}
              <li class="acc">
                <div class="head">
                  <strong>{a.name}</strong>
                  <span class="spacer"></span>
                  {#if i > 0}<button class="btn small ghost" data-keys="none" aria-label="Use {a.name} earlier" {...off('Use it earlier', [busy, BUSY])} onclick={() => move(p, i, -1)}>↑</button>{/if}
                  <button class="btn small ghost" data-keys="none" aria-label="Take {a.name} away from {p.name}" {...off(`Take it away from ${p.name}`, [busy, BUSY])} onclick={() => save(p, { accounts: p.accounts.filter((x) => x !== a).map((x) => x.name) })}>✕</button>
                </div>
                {@render shares(p.name, a.name, doc.shares[p.name][a.name], 99)}
              </li>
            {:else}
              <li class="acc faint small">No account yet, so it gets nothing.</li>
            {/each}
          </ol>
          <div class="now">
            <select class="input" value="" aria-label="Give {p.name} an account" disabled={busy} onchange={(e) => e.currentTarget.value && save(p, { accounts: [...p.accounts.map((a) => a.name), e.currentTarget.value] })}>
              <option value="">Add an account…</option>
              {#each doc.accounts.filter((a) => !p.accounts.some((x) => x.name === a.alias)) as a (a.alias)}<option value={a.alias}>{a.alias}</option>{/each}
            </select>
            {#if p.accounts.length > 1}
              <select class="input" value={p.wait ? 'wait' : 'move'} aria-label="When an account is spent" disabled={busy} onchange={(e) => save(p, { wait: e.currentTarget.value === 'wait' })}>
                <option value="move">When one is spent: use the next, and stay there</option>
                <option value="wait">When the first is spent: wait for it</option>
              </select>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
    <form
      class="now"
      onsubmit={(e) => {
        e.preventDefault();
        add();
      }}
    >
      <input class="input" bind:value={adding} placeholder="Name of a program" autocapitalize="off" spellcheck="false" aria-label="Name of a new program" />
      <button class="btn small" data-cmd="gate-program-add" {...off(undefined, [busy, BUSY], [!/^[a-z0-9][a-z0-9-]{0,31}$/.test(adding.trim()), 'Type a name first: small letters, digits, hyphens'], [doc.programs.some((p) => p.name === adding.trim()), 'There is one of that name'])}>Add program</button>
    </form>

    <h2>Accounts</h2>
    <p class="faint small">What stays free of each, whoever used the rest. It counts everywhere: for these programs, and for the Paseo agents on every machine. A program's own share, above, comes first.</p>
    <ul>
      {#each doc.accounts as a (a.alias)}
        {@const st = loginState(doc, a.alias)}
        {@const listed = doc.programs.some((p) => p.accounts.some((x) => x.name === a.alias))}
        <li>
          <div class="head">
            <span class="name">{a.alias}</span>
            <span class="faint small">{[a.plan, usedText(doc, a.alias)].filter(Boolean).join(' · ')}</span>
          </div>
          {#if listed}<div class="small" class:err={st.bad} class:faint={!st.bad}>{st.text}</div>{:else}<div class="small faint">no program uses it</div>{/if}
          {@render shares('', a.alias, a.kept, 50)}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .gate-page {
    padding: max(16px, calc(env(safe-area-inset-top) - var(--toastbar-h, 0px))) 20px 40px;
    max-width: 760px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .bar,
  .now,
  .head,
  .shares,
  .shares label,
  .host {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .shares {
    font-size: 13px;
    margin-top: 4px;
  }
  .shares .input {
    width: auto;
  }
  .shares .num {
    width: 58px;
  }
  .now .input {
    width: auto;
    max-width: 100%;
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
    color: var(--blocked);
    overflow-wrap: anywhere;
  }
  ul,
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  ul > li {
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 10px 12px;
    background: var(--panel);
  }
  ol {
    gap: 0;
    margin: 6px 0;
  }
  .acc {
    border-top: 1px solid var(--line);
    padding: 8px 0;
  }
  .name {
    font-size: 14px;
    font-weight: 600;
  }
  .spacer {
    flex: 1;
  }
  .danger {
    background: var(--blocked);
    color: #fff;
    border-color: var(--blocked);
  }
</style>
