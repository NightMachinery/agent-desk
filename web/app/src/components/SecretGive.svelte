<script>
  // The form on a question that asks for a secret (ask --secret): a
  // password field, how long the secret lasts and whether each use needs
  // approval. POST api/secret sends it to the Keychain of the agent's
  // machine; the desk keeps only that it was given. The field is never a
  // draft, never autofilled, and is cleared once sent.
  import { post } from '../lib/api.js';
  import { failed } from '../lib/errors.svelte.js';
  import { SECRET_LIVES, SECRET_DEFAULT_LIFE } from '../lib/secrets.js';
  import { href } from '../lib/route.svelte.js';

  let { id, name, host, ongiven } = $props();
  let value = $state('');
  let shown = $state(false);
  let life = $state(SECRET_DEFAULT_LIFE);
  let each = $state(false);
  let busy = $state(false);

  async function give(ev) {
    ev.preventDefault();
    if (!value || busy) return;
    busy = true;
    const asked = id; // the page may show another item by the answer
    try {
      const res = await post('secret', { action: 'give', id: asked, value, ttl: life, each });
      value = '';
      ongiven?.(res, asked);
    } catch (err) {
      failed(err);
    } finally {
      busy = false;
    }
  }
</script>

<form class="secret" onsubmit={give} autocomplete="off">
  <label class="field">
    <span>Secret <code>{name}</code>, kept in the Keychain on {host}</span>
    <span class="row">
      <input
        data-cmd="secret-value"
        type={shown ? 'text' : 'password'}
        bind:value
        autocomplete="new-password"
        autocapitalize="off"
        spellcheck="false"
        placeholder="The value; the agent never sees it"
      />
      <button type="button" class="btn small" data-cmd="secret-show" aria-pressed={shown} onclick={() => (shown = !shown)}>{shown ? 'Hide' : 'Show'}</button>
    </span>
  </label>
  <div class="row opts">
    <label>
      Lasts
      <select data-cmd="secret-life" bind:value={life}>
        {#each SECRET_LIVES as [ttl, label] (ttl)}<option value={ttl}>{label}</option>{/each}
      </select>
    </label>
    <label class="check" title="Every use files a request here showing the full command; nothing runs until you approve it">
      <input type="checkbox" data-cmd="secret-each" bind:checked={each} /> Approve each use
    </label>
    <span class="spacer"></span>
    <button type="submit" class="btn small primary" data-cmd="secret-give" disabled={!value || busy}>{busy ? 'Saving…' : 'Give it'}</button>
  </div>
  <p class="faint hint">Only the agent that asked can use it, and only through a command that hands it the value. Another agent's first use asks you here. Revoke it on the <a href={href({ item: '', secrets: true })}>Secrets page</a>.</p>
</form>

<style>
  .secret {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-weight: 600;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  input:not([type='checkbox']) {
    flex: 1;
    min-width: 12em;
    font: inherit;
    font-family: var(--mono);
    padding: 7px 10px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
  }
  .opts label {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .spacer {
    flex: 1;
  }
  .hint {
    margin: 0;
    font-size: 12px;
  }
</style>
