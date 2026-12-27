<script>
  // Codex accounts (server: internal/cli/codexaccounts.go, login.go,
  // codexrotate.go). Several ChatGPT accounts stay signed in on each
  // machine; one is in use there, and rotation switches to another when it
  // runs out. The dialog lists every machine's accounts (one row per
  // account, one cell per machine), signs them in with Codex's device code,
  // switches the one in use, and holds the rotation switch and the one that
  // has the hub keep every other machine's logins (codexpush.go).
  //
  // Signing in walks the accounts one at a time, because the ChatGPT account
  // the browser is signed in to decides which account a code signs in: for
  // one account it starts the login on every machine that lacks it and shows
  // all their codes together. A login ends by itself once the browser
  // sign-in is done, so the dialog only watches (login-status) and moves on.
  // Closing it cancels the logins still open.
  import { get, post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { failed } from '../lib/errors.svelte.js';
  import { copy } from '../lib/format.js';
  import { off } from '../lib/why.js';
  import { codexUi } from '../lib/codex.svelte.js';
  import { hostOrder, accountRows, loginSteps, cellState, aliasProblem, signedIn, pushTargets, pushNote } from '../lib/codexaccounts.js';
  import Sheet from './Sheet.svelte';
  import { runCommand } from '../lib/keys.svelte.js';

  const POLL_MS = 2500;

  let data = $state(/** @type {any} */ ({ host: '', machines: {} }));
  let loaded = $state(false);
  let error = $state('');
  let rotation = $state(''); // the setting codex.rotation: on, off, or '' before it is read
  let pushValue = $state('off'); // the setting codex.push
  let hub = $state(''); // '' until read, and where no machine is the hub
  let extra = $state(/** @type {string[]} */ ([])); // accounts added here, signed in nowhere yet
  let adding = $state('');
  let busy = $state('');
  let now = $state(Date.now());
  // The quota reserve (quota.reserve), shown so it is found from here.
  let reserveValue = $state(/** @type {string | null} */ (null));
  $effect(() => {
    if (!codexUi.open) return;
    get('reserve').then((r) => (reserveValue = r?.value ?? 'off'), () => (reserveValue = 'off'));
  });

  // The sign-in under way: its steps (one per account), the one shown, and
  // that step's logins, one per machine.
  let steps = $state(/** @type {{alias: string, email: string, hosts: string[]}[]} */ ([]));
  let stepAt = $state(0);
  let logins = $state(/** @type {{host: string, id: string, url: string, code: string, state: string, note: string, error: string}[]} */ ([]));

  const hosts = $derived(hostOrder(data.machines, data.host));
  const rows = $derived(accountRows(data.machines, hosts, extra));
  const push = $derived(pushTargets(hosts, hub, pushValue));
  const missing = $derived(loginSteps(rows, hosts, push.on));
  const step = $derived(steps[stepAt] ?? null);
  const waiting = $derived(logins.some((l) => l.state === 'starting' || l.state === 'waiting'));
  const signInUrl = $derived(logins.find((l) => l.url)?.url ?? '');
  const here = (host) => (host === data.host ? `${host} (this machine)` : host);

  async function load() {
    try {
      const [quota, prefs, share] = await Promise.all([get('quota', { unfocused: 1 }), get('prefs', { path: '', class: '' }), get('settings-share').catch(() => null)]);
      data = { host: quota.host ?? '', machines: quota.machines ?? {} };
      rotation = prefs.keys?.find((k) => k.key === 'codex.rotation')?.value ?? 'off';
      pushValue = prefs.keys?.find((k) => k.key === 'codex.push')?.value ?? 'off';
      hub = share?.hub ?? '';
      error = '';
    } catch (e) {
      error = e.message;
    } finally {
      loaded = true;
    }
  }

  // refresh reads one machine's accounts now (the list above is up to a
  // minute or two old for another machine).
  async function refresh(host) {
    try {
      const codex = await post('quota', { action: 'codex-accounts', host });
      data.machines[host] = { ...(data.machines[host] ?? {}), codex };
      extra = extra.filter((alias) => !codex.accounts?.some((a) => a.alias === alias));
    } catch {
      // That machine is out of touch: its last list stays.
    }
  }

  $effect(() => {
    if (!codexUi.open) return;
    loaded = false;
    load().then(() => hostOrder(data.machines, data.host).forEach(refresh));
    const clock = setInterval(() => (now = Date.now()), 30000);
    return () => clearInterval(clock);
  });

  async function toggleRotation(e) {
    const value = rotation === 'on' ? 'off' : 'on';
    busy = 'rotation';
    try {
      await post('pref', { scope: '', key: 'codex.rotation', value });
      rotation = value;
      toast(value === 'on' ? 'Rotation on: each machine switches Codex to another account when the one in use runs out.' : 'Rotation off.', 'ok');
    } catch (err) {
      failed(err);
      if (e?.currentTarget) e.currentTarget.checked = rotation === 'on';
    } finally {
      busy = '';
    }
  }

  async function togglePush(e) {
    const on = push.on.length === 0;
    busy = 'push';
    try {
      const value = on ? push.all.join(',') : 'off';
      await post('pref', { scope: '', key: 'codex.push', value });
      const names = push.all.join(', ');
      pushValue = value;
      toast(on ? `${hub} now keeps the logins for ${names}. They arrive there within about two minutes.` : `${names} will use its own logins again, within about two minutes.`, 'ok', 6000);
    } catch (err) {
      failed(err);
      if (e?.currentTarget) e.currentTarget.checked = push.on.length > 0;
    } finally {
      busy = '';
    }
  }

  function addAccount(e) {
    e?.preventDefault();
    const alias = adding.trim();
    if (aliasProblem(alias, rows)) return;
    extra = [...extra, alias];
    adding = '';
  }

  async function act(action, alias, host, confirmText = '') {
    if (confirmText && !confirm(confirmText)) return;
    busy = `${action} ${alias} ${host}`;
    try {
      const res = await post('quota', { action, profile: alias, host });
      toast(res.note || 'Done.', 'ok', 6000);
      await refresh(host);
    } catch (e) {
      failed(e);
    } finally {
      busy = '';
    }
  }

  // signIn starts the walk through these steps.
  function signIn(list) {
    if (!list.length || steps.length) return;
    steps = list;
    stepAt = 0;
    startStep();
  }

  async function startStep() {
    const s = steps[stepAt];
    if (!s) return;
    logins = s.hosts.map((host) => ({ host, id: '', url: '', code: '', state: 'starting', note: '', error: '' }));
    await Promise.all(s.hosts.map((host, i) => startLogin(s.alias, i)));
  }

  async function startLogin(alias, i) {
    const host = logins[i].host;
    Object.assign(logins[i], { id: '', url: '', code: '', state: 'starting', note: '', error: '' });
    try {
      const st = await post('quota', { action: 'login-start', profile: `codex-account:${alias}`, host });
      Object.assign(logins[i], { id: st.id, url: st.url, code: st.user_code ?? '', state: 'waiting' });
    } catch (e) {
      Object.assign(logins[i], { state: 'failed', error: e.message });
    }
  }

  // While a login waits for the browser, ask how far it is.
  let polling = false;
  async function poll() {
    if (polling) return;
    polling = true;
    try {
      await Promise.all(logins.map(async (l, i) => {
        if (l.state !== 'waiting' || !l.id) return;
        try {
          const st = await post('quota', { action: 'login-status', id: l.id, host: l.host });
          if (logins[i]?.id !== l.id || st.state === 'waiting') return;
          Object.assign(logins[i], { state: st.state, note: st.note ?? '', error: st.error ?? '' });
          if (st.state === 'done') await refresh(l.host);
        } catch (e) {
          if (logins[i]?.id === l.id) Object.assign(logins[i], { state: 'failed', error: e.message });
        }
      }));
      // Every machine of this account is signed in: on to the next account.
      if (logins.length && logins.every((l) => l.state === 'done')) setTimeout(next, 900);
    } finally {
      polling = false;
    }
  }
  $effect(() => {
    if (!codexUi.open || !waiting) return;
    const t = setInterval(poll, POLL_MS);
    return () => clearInterval(t);
  });

  function next() {
    if (!steps.length) return;
    cancelOpen();
    if (stepAt + 1 < steps.length) {
      stepAt += 1;
      startStep();
    } else {
      const all = logins.every((l) => l.state === 'done');
      steps = [];
      logins = [];
      if (all) toast('Signed in.', 'ok');
    }
  }

  function cancelOpen() {
    for (const l of logins) {
      if (l.id && (l.state === 'waiting' || l.state === 'starting')) post('quota', { action: 'login-cancel', id: l.id, host: l.host }).catch(() => {});
    }
  }

  function stopSignIn() {
    cancelOpen();
    steps = [];
    logins = [];
  }

  function close() {
    stopSignIn();
    codexUi.open = false;
  }

  function copyCode(code) {
    copy(code);
    toast('Copied the code.', 'ok', 2500);
  }
</script>

<Sheet title="Codex accounts" done="" width={720} bind:open={() => codexUi.open, (v) => { if (!v) close(); }}>
  <div class="codex">
    <label class="rotation">
      <input type="checkbox" data-cmd="codex-rotation-toggle" checked={rotation === 'on'} disabled={!rotation || busy === 'rotation'} onchange={toggleRotation} />
      <span>
        <b>Rotation</b>
        <span class="faint">When the account in use runs out, switch to another one that has quota, and let the stopped Codex agents carry on. Every machine does it for itself.</span>
      </span>
    </label>
    {#if push.all.length}
      <label class="rotation">
        <input type="checkbox" data-cmd="codex-push-toggle" checked={push.on.length > 0} disabled={!loaded || busy === 'push'} onchange={togglePush} />
        <span>
          <b>{hub} keeps the logins for {(push.on.length ? push.on : push.all).join(', ')}</b>
          <span class="faint">You then sign each account in on {hub} only. It renews the logins and sends a token that lasts about 10 days, never what renews it. With {hub} off, Codex goes on elsewhere for about a week. A machine's own logins are kept, and come back when you turn this off.</span>
        </span>
      </label>
    {/if}

    {#if error}<p class="err">{error}</p>{/if}

    {#if step}
      <!-- One account at a time: the browser's ChatGPT account decides which account a code signs in. -->
      <section class="signin">
        <h4>Sign in <span class="mono">{step.alias}</span>{#if step.email} <span class="faint">({step.email})</span>{/if}{steps.length > 1 ? ` · ${stepAt + 1} of ${steps.length}` : ''}</h4>
        <div class="link">
          {#if signInUrl}
            <a class="btn primary" href={signInUrl} target="_blank" rel="noopener noreferrer" data-cmd="codex-login-open">Open the sign-in page</a>
            <button type="button" class="btn" data-keys="none" onclick={() => { copy(signInUrl); toast('Copied the sign-in link.', 'ok', 2500); }}>Copy link</button>
          {:else}
            <span class="faint">Starting the login…</span>
          {/if}
        </div>
        <ul class="codes">
          {#each logins as l, i (l.host)}
            <li class={l.state}>
              <span class="host">{here(l.host)}</span>
              {#if l.state === 'starting'}
                <span class="faint">starting…</span>
              {:else if l.state === 'waiting'}
                <button type="button" class="code mono" title="Copy the code" data-keys="none" onclick={() => copyCode(l.code)}>{l.code}</button>
              {:else if l.state === 'done'}
                <span class="ok">{l.note || 'signed in'}</span>
              {:else}
                <span class="bad">{l.error || 'the login failed'}</span>
                <button type="button" class="btn small" data-keys="none" onclick={() => startLogin(step.alias, i)}>Try again</button>
              {/if}
            </li>
          {/each}
        </ul>
        <div class="row">
          <button type="button" class="btn small" data-keys="none" onclick={stopSignIn}>Stop signing in</button>
          {#if steps.length > 1 || !waiting}
            <button type="button" class="btn small" data-keys="none" onclick={next}>{stepAt + 1 < steps.length ? 'Skip to the next account' : 'Finish'}</button>
          {/if}
        </div>
      </section>
    {/if}

    {#if !loaded}
      <div class="skeleton"></div>
    {:else if !hosts.length}
      <p class="faint">No machine reports its Codex accounts yet. A machine shows here once its desk server runs this version; another machine also has to be in touch over the desk sync.</p>
    {:else}
      <div class="grid" style:--machines={hosts.length}>
        <div class="corner faint">Account</div>
        {#each hosts as host (host)}<div class="machine">{here(host)}</div>{/each}
        {#each rows as r (r.alias)}
          <div class="account">
            <span class="mono alias">{r.alias}</span>
            <span class="faint email">{r.email || 'not signed in yet'}{r.plan ? ` · ${r.plan}` : ''}</span>
            {#if r.mixed}<span class="bad small">The machines hold different ChatGPT accounts under this name: forget one and sign it in again.</span>{/if}
          </div>
          {#each hosts as host (host)}
            {@const cell = r.cells[host]}
            {@const st = cellState(cell, data.machines[host]?.codex?.rotation, now)}
            {@const fed = pushNote(r.alias, cell, data.machines[host]?.codex?.push, now)}
            <div class="cell {st.kind}">
              <span class="state">{st.text}</span>
              {#if fed.text}<span class="faint small">{fed.text}</span>{/if}
              {#if fed.bad}<span class="bad small">{fed.bad}</span>{/if}
              {#if cell && cell.email && cell.email !== r.email}<span class="faint small">{cell.email}</span>{/if}
              <span class="acts">
                {#if !push.on.includes(host) && (!signedIn(cell) || st.kind === 'problem' || fed.bad)}
                  <button type="button" class="btn small primary" data-keys="none"
                    {...off(`Sign ${r.alias} in on ${host} with a device code`, [steps.length > 0, 'Wait: a sign-in is under way'])}
                    onclick={() => signIn([{ alias: r.alias, email: r.email, hosts: [host] }])}>Sign in</button>
                {/if}
                {#if signedIn(cell) && !cell.active}
                  <button type="button" class="btn small" data-keys="none"
                    {...off(`Make ${r.alias} the account Codex uses on ${host}. A Codex process already running keeps its account until it is restarted.`, [busy, 'Wait: the last request is still running'])}
                    onclick={() => act('codex-use', r.alias, host)}>Use</button>
                {/if}
                {#if cell && !(cell.pushed && push.on.includes(host))}
                  <button type="button" class="btn small ghost" data-keys="none"
                    {...off(`Drop the login of ${r.alias} stored on ${host}`, [busy, 'Wait: the last request is still running'])}
                    onclick={() => act('codex-forget', r.alias, host, `Forget the login of account ${r.alias} on ${host}?${cell.active ? ' It is in use there: Codex keeps using it until another account is used.' : ''}`)}>Forget</button>
                {/if}
              </span>
            </div>
          {/each}
        {/each}
      </div>

      {#each hosts as host (host)}
        {@const m = data.machines[host]?.codex}
        {#if m?.error}<p class="err">{here(host)}: {m.error}</p>{/if}
        {#if m?.push?.error}<p class="err">{here(host)}: no new logins: {m.push.error}</p>{/if}
        {#if m?.stray}<p class="note">{here(host)}: Codex is signed in as <b>{m.stray}</b>, which no account here holds. Signing an account in with that ChatGPT account adopts it.</p>{/if}
        {#if m?.rotation?.note}<p class="note">{here(host)}: {m.rotation.note}</p>{/if}
        {#if m?.rotation?.last}
          <p class="faint small">{here(host)}: last switch {new Date(m.rotation.last.at).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' })}, {m.rotation.last.from || 'no account'} → {m.rotation.last.to} ({m.rotation.last.why}).</p>
        {/if}
      {/each}

      <form class="add" onsubmit={addAccount}>
        <input class="input mono" bind:value={adding} placeholder="a short name for another account" autocomplete="off" autocapitalize="off" spellcheck="false" />
        <button type="submit" class="btn small" data-keys="none" {...off('Add an account to sign in', [!!aliasProblem(adding.trim(), rows), aliasProblem(adding.trim(), rows)])}>Add account</button>
      </form>
      <p class="small reserve">
        <span>Kept for your own chats (web, apps): {reserveValue === null ? '…' : reserveValue === 'off' || !reserveValue ? 'nothing; agents may use every account to its limit' : reserveValue}.</span>
        <button data-cmd="quota-reserve" type="button" class="btn small ghost" title="Keep a share of chosen accounts for your own chats: Paseo agents stop short of it (the setting quota.reserve)" onclick={() => runCommand('quota-reserve')}>Set the reserve…</button>
      </p>
      <p class="faint small">{push.on.length ? `Sign accounts in on ${hub}: the other machines get theirs from it.` : 'Each machine keeps its own logins: an account is signed in once per machine.'} Only its email, plan and quota are shown here.</p>
    {/if}

    <footer>
      <button data-cmd="sheet-close" type="button" class="btn" onclick={close}>Close</button>
      <button type="button" class="btn primary" data-cmd="codex-login-all"
        {...off('Sign in every account on every machine that lacks it, one account at a time', [steps.length > 0, 'A sign-in is under way'], [!missing.length, 'Every account is signed in on every machine in touch'])}
        onclick={() => signIn(missing)}>
        {missing.length ? `Sign in everything missing (${missing.reduce((n, s) => n + s.hosts.length, 0)})` : 'All signed in'}
      </button>
    </footer>
  </div>
</Sheet>

<style>
  .codex {
    display: flex;
    flex-direction: column;
    gap: 14px;
    font-size: 13px;
    line-height: 1.45;
  }
  .rotation {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 10px;
    cursor: pointer;
  }
  .rotation input {
    margin-top: 3px;
  }
  .rotation span span {
    display: block;
  }
  .signin {
    padding: 12px;
    border: 1px solid var(--line-strong);
    border-radius: 10px;
    background: var(--sunken);
  }
  h4 {
    margin: 0 0 8px;
    font-size: 14px;
  }
  .link,
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 8px;
  }
  .link a {
    text-decoration: none;
  }
  .codes {
    list-style: none;
    margin: 8px 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .codes li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .host {
    font-weight: 600;
  }
  .code {
    padding: 4px 10px;
    border: 1px solid var(--line-strong);
    border-radius: 6px;
    background: var(--panel);
    font-size: 16px;
    letter-spacing: 0.06em;
  }
  .mono {
    font-family: var(--mono);
  }
  .grid {
    display: grid;
    grid-template-columns: minmax(84px, 1fr) repeat(var(--machines), minmax(104px, 1.15fr));
    gap: 1px;
    border: 1px solid var(--line);
    border-radius: 10px;
    background: var(--line);
    overflow-x: auto;
  }
  .grid > div {
    padding: 8px 10px;
    background: var(--panel);
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .machine,
  .corner {
    font-weight: 600;
    font-size: 12px;
  }
  .alias {
    font-size: 14px;
    font-weight: 600;
  }
  .email {
    overflow-wrap: anywhere;
  }
  .cell.active .state {
    color: var(--ok);
    font-weight: 600;
  }
  .cell.out .state,
  .cell.problem .state {
    color: var(--blocked);
  }
  .cell.none .state,
  .cell.unknown .state {
    color: var(--muted);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .add {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .add .input {
    flex: 1;
    min-width: 0;
    padding: 6px 10px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
    font-size: 13px;
  }
  .small {
    font-size: 12px;
  }
  .ok {
    color: var(--ok);
  }
  .bad {
    color: var(--blocked);
    overflow-wrap: anywhere;
  }
  .note,
  .err {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
  }
  .note {
    background: var(--sunken);
  }
  .err {
    background: var(--blocked-soft);
    color: var(--blocked);
    overflow-wrap: anywhere;
  }
  p {
    margin: 0;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 8px;
  }
  .skeleton {
    height: 96px;
    border-radius: 10px;
    background: var(--sunken);
  }
  .reserve {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
  }
</style>
