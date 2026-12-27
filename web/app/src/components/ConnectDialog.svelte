<script>
  // Connect an optional agent-quotas key from the Spend page (lib/connect.js
  // says which, server: internal/cli/credentials.go). It says what the key
  // unlocks and the least access to give it, opens the page that creates
  // it, and takes the pasted key: agent-quotas checks it with one read-only
  // call and stores it in the Keychain only if that works. The fields are
  // passwords, never autofilled, and cleared after every try; the answer
  // shows the last four characters at most. mode 'remove' asks before
  // deleting the Keychain items. Keys live on the hub desk's machine (host),
  // whichever desk opens the dialog; this desk forwards them there.
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { copy } from '../lib/format.js';
  import { off } from '../lib/why.js';
  import { fieldReady } from '../lib/connect.js';
  import Sheet from './Sheet.svelte';

  /** connector: an entry of CONNECTORS; status: its entry of api/credentials
   * (present, source, last4, keychain, fields), or null when unknown. */
  let { connector, status = null, mode = 'connect', host = '', onclose = () => {}, onchange = (_s) => {} } = $props();
  let savedOn = $state('');

  let values = $state(/** @type {Record<string, string>} */ ({}));
  let busy = $state(false);
  let done = $state('');
  let failed = $state('');

  const fromEnv = $derived(status?.present && status?.source === 'env');
  const noKeychain = $derived(status && status.keychain === false);
  const envNames = $derived((status?.fields ?? []).map((f) => f.env).filter(Boolean));
  const ready = $derived(connector.fields.every((f) => fieldReady(f, values[f.key] ?? '')));

  async function save(e) {
    e?.preventDefault();
    if (busy || !ready) return;
    busy = true;
    failed = '';
    try {
      const res = await post('credentials', { name: connector.name, values: { ...values } });
      done = res.message || 'Works.';
      savedOn = res.host || host;
      onchange(res.credential);
    } catch (err) {
      failed = err.message;
    } finally {
      values = {};
      busy = false;
    }
  }

  async function remove() {
    if (busy) return;
    busy = true;
    failed = '';
    try {
      const res = await post('credentials', { name: connector.name, remove: true });
      onchange(res.credential);
      const on = res.host || host;
      toast(`Removed the ${connector.short} from ${on ? `${on}’s` : 'the'} Keychain.`, 'ok', 3000);
      onclose();
    } catch (err) {
      failed = err.message;
    } finally {
      busy = false;
    }
  }

  async function copyPolicy() {
    toast((await copy(connector.policy)) ? 'Copied the policy.' : 'Could not copy: select it instead.', 'ok', 3000);
  }
</script>

<Sheet title={mode === 'remove' ? `Remove the ${connector.short}` : connector.title} done="" width={600}
  bind:open={() => true, (v) => { if (!v) onclose(); }}>
  {#if mode === 'remove'}
    <div class="body">
      <p class="lead">
        This deletes the {connector.short} (<span class="mono">{status?.last4 ?? ''}</span>) from {host ? `${host}’s` : 'the'} Keychain.
        {connector.removes}
        It stays valid at the provider: revoke it there too if you no longer want it.
      </p>
      {#if failed}<p class="err">{failed}</p>{/if}
      <footer>
        <button data-cmd="sheet-close" type="button" class="btn" onclick={() => onclose()}>Cancel</button>
        <button type="button" class="btn danger" data-keys="none" onclick={remove} {...off(undefined, [busy, 'Wait: removing'])}>
          {busy ? 'Removing…' : 'Remove'}
        </button>
      </footer>
    </div>
  {:else}
    <form class="body" onsubmit={save} autocomplete="off">
      {#if done}
        <p class="ok">{done}</p>
        {#if connector.setting}
          <p class="faint small">Saved on {savedOn || 'this machine'}; the seat is read again with it.</p>
        {:else}
          <p class="faint small">Saved on {savedOn || 'this machine'}, in its Keychain, as <span class="mono">{status?.last4 ?? ''}</span>; the seats there are read again with it.</p>
        {/if}
      {:else}
      <p class="lead">{connector.unlocks}</p>
      {#if connector.access}<p class="access"><b>Least access:</b> {connector.access}</p>{/if}
      {#if host && !connector.setting}<p class="faint small">The key is kept on {host}, the hub desk’s machine, whichever desk you save it from.</p>{/if}

      {#if status?.present && connector.setting}
        <p class="faint small">Entered last: {status.value}. A new amount replaces it.</p>
      {:else if status?.present}
        <p class="faint small">
          Connected now: <span class="mono">{status.last4}</span>{fromEnv ? ', from the environment' : ', in the Keychain'}.
          {fromEnv ? 'The environment variable wins over the Keychain, so a key saved here is not used until it is unset.' : 'A key saved here replaces it.'}
        </p>
      {/if}

      <div class="links">
        <a class="btn primary" href={connector.url} target="_blank" rel="noopener noreferrer">{connector.open}</a>
        {#each connector.links ?? [] as l (l.url)}
          <a class="btn" href={l.url} target="_blank" rel="noopener noreferrer">{l.label}</a>
        {/each}
      </div>

      <ol>
        {#each connector.steps as step, i (i)}<li>{step}</li>{/each}
      </ol>

      {#if connector.policy}
        <div class="policy">
          <div class="policy-head">
            <span class="faint small">Policy (JSON)</span>
            <button type="button" class="btn ghost small" data-keys="none" data-copy onclick={copyPolicy}>Copy</button>
          </div>
          <pre class="mono">{connector.policy}</pre>
        </div>
      {/if}

      {#if noKeychain}
        <p class="err">
          This machine has no Keychain. Set {envNames.map((n) => `$${n}`).join(' and ')} in agent-quotas’ environment instead.
        </p>
      {:else}
        {#each connector.fields as f (f.key)}
          <label>
            <span>{f.label}</span>
            {#if f.plain}
              <input type="text" inputmode="decimal" bind:value={values[f.key]} placeholder={f.placeholder} disabled={busy}
                autocomplete="off" name={`aq-${f.key}`} />
            {:else}
              <input type="password" bind:value={values[f.key]} class="mono" placeholder={f.placeholder} disabled={busy}
                autocomplete="off" autocapitalize="off" spellcheck="false" data-1p-ignore data-lpignore="true" name={`aq-${f.key}`} />
            {/if}
          </label>
        {/each}
        {#if !connector.setting}<p class="faint small">Checked with one read-only call before it is saved; a key that fails is not saved.</p>{/if}
      {/if}
      {/if}

      {#if failed}<p class="err">{failed}</p>{/if}

      <footer>
        <button data-cmd="sheet-close" type="button" class="btn" onclick={() => onclose()}>{done ? 'Done' : 'Cancel'}</button>
        {#if !done && !noKeychain}
          <button type="submit" class="btn primary" data-keys="none"
            {...off(undefined, [busy, connector.setting ? 'Wait: saving' : 'Wait: checking the key'],
              [!ready, connector.setting ? 'Type the amount first, such as 42.50' : 'Paste the key first'])}>
            {connector.setting ? (busy ? 'Saving…' : 'Save') : busy ? 'Checking…' : 'Check and save'}
          </button>
        {/if}
      </footer>
    </form>
  {/if}
</Sheet>

<style>
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .lead,
  .access {
    margin: 0;
    font-size: 13px;
    line-height: 1.45;
  }
  .lead {
    color: var(--muted);
  }
  .mono {
    font-family: var(--mono);
    font-size: 12px;
  }
  .small {
    font-size: 12px;
    margin: 0;
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .links a {
    text-decoration: none;
  }
  ol {
    margin: 0;
    padding-left: 20px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 13px;
    line-height: 1.45;
  }
  .policy {
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--sunken);
    min-width: 0;
  }
  .policy-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 4px 6px 0 10px;
  }
  pre {
    margin: 0;
    padding: 6px 10px 10px;
    overflow-x: auto;
    white-space: pre;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 13px;
  }
  input {
    display: block;
    width: 100%;
    padding: 8px 10px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
    font-size: 14px;
    box-sizing: border-box;
  }
  .ok {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 13px;
    background: var(--ok-soft);
    color: var(--ok);
  }
  .err {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 13px;
    background: var(--blocked-soft);
    color: var(--blocked);
    overflow-wrap: anywhere;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  .danger {
    color: var(--blocked);
    border-color: var(--blocked);
  }
</style>
