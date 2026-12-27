<script>
  // Log a logged-out agent's provider in again (server: internal/cli/login.go).
  // Opening the dialog starts Paseo's login on the agent's machine; it shows
  // the sign-in link, and either takes the code the sign-in page gives back
  // (Claude) or waits for the user to finish on the page (a device code, as
  // Codex gives). Once logged in, Resume tells the agent to carry on.
  // Closing it before the end cancels the login.
  // The Spend page opens it too, for Alibaba's CLI (provider alibaba-cli),
  // with its own lead and no agent to resume: there the sign-in page ends
  // on an address that is pasted back whole (flow paste_url).
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { copy, short } from '../lib/format.js';
  import { off } from '../lib/why.js';
  import { accountName } from '../lib/quotatime.js';
  import Sheet from './Sheet.svelte';

  /** agent: a card of api/quota marked login ({provider, host} at least);
   * remote: it runs on another machine, which runs the login. onresume:
   * tell it to carry on. title and lead replace the agent's wording;
   * resumable: false when there is no agent to resume. */
  let { agent = null, remote = false, onclose = () => {}, onresume = () => {}, title = '', lead = '', resumable = true } = $props();
  const pasted = $derived(login?.flow === 'paste_code' || login?.flow === 'paste_url');

  let login = $state(/** @type {any} */ (null)); // loginStarted
  let starting = $state(true);
  let finishing = $state(false);
  let done = $state('');
  let failed = $state('');
  let code = $state('');
  let codeInput = $state(/** @type {HTMLInputElement | null} */ (null));

  async function start() {
    starting = true;
    failed = '';
    login = null;
    code = '';
    try {
      login = await post('quota', { action: 'login-start', profile: agent.provider, host: agent.host });
    } catch (err) {
      failed = err.message;
    } finally {
      starting = false;
    }
  }
  $effect(() => {
    if (agent) start();
  });

  async function finish(e) {
    e?.preventDefault();
    if (!login || finishing || (pasted && !code.trim())) return;
    finishing = true;
    failed = '';
    try {
      const res = await post('quota', { action: 'login-finish', id: login.id, text: code, host: agent.host });
      done = res.note || `${login.provider} is logged in again.`;
      login = null;
    } catch (err) {
      failed = err.message;
      // The login ended with the error: a new link is needed to try again.
      login = null;
    } finally {
      code = '';
      finishing = false;
    }
  }

  function close() {
    if (login && !finishing) post('quota', { action: 'login-cancel', id: login.id, host: agent.host }).catch(() => {});
    onclose();
  }

  function resume() {
    if (resumable) onresume();
    onclose();
  }

  function copyLink() {
    copy(login.url);
    toast('Copied the sign-in link.', 'ok', 3000);
  }
</script>

<!-- A Sheet, so the keys work in it; Escape, a tap outside, q and Cancel close it. -->
<Sheet title={title || `Log in ${accountName(agent)}`} done="" width={540}
  bind:open={() => true, (v) => { if (!v) close(); }}>
  <form onsubmit={done ? (e) => { e.preventDefault(); resume(); } : finish}>
    {#if lead}
      <p class="lead">{lead}</p>
    {:else}
      <p class="lead">
        “{agent?.title || short(agent?.paseo ?? '')}” stopped because its account is logged out.
        This logs <b>{accountName(agent)}</b> (Paseo provider <span class="mono">{agent?.provider}</span>) in again{remote ? ` on ${agent.host}` : ''}, for every agent that uses it there.
      </p>
    {/if}

    {#if starting}
      <p class="faint">Starting the login{remote ? ` on ${agent.host}` : ''}…</p>
    {:else if done}
      <p class="ok">{done}</p>
    {:else if login}
      <ol>
        <li>
          Sign in on this page{lead ? '' : `, with the ${accountName(agent)} account`}:
          <div class="link">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer" data-cmd="login-open"
              onclick={() => setTimeout(() => codeInput?.focus(), 300)}>Open the sign-in page</a>
            <button type="button" class="btn" data-keys="none" data-copy onclick={copyLink}>Copy link</button>
          </div>
        </li>
        {#if login.user_code}
          <li>Enter this code there: <button type="button" class="code mono" data-copy title="Copy it" data-keys="none" onclick={() => copy(login.user_code)}>{login.user_code}</button></li>
        {/if}
        {#if login.flow === 'paste_code'}
          <li>
            <label for="login-code">Paste the code the page shows:</label>
            <input id="login-code" bind:this={codeInput} bind:value={code} class="mono" autocomplete="off" autocapitalize="off" spellcheck="false"
              disabled={finishing} placeholder="code" />
          </li>
        {:else if login.flow === 'paste_url'}
          <li>
            <label for="login-code">Once you allow it, the page goes to an address starting <span class="mono">http://127.0.0.1</span>, which may fail to load. Copy that whole address from the address bar and paste it here:</label>
            <input id="login-code" bind:this={codeInput} bind:value={code} class="mono" autocomplete="off" autocapitalize="off" spellcheck="false"
              disabled={finishing} placeholder="http://127.0.0.1:…/oauth/callback?code=…" />
          </li>
        {:else}
          <li>When the page says you are signed in, press <b>Signed in</b>.</li>
        {/if}
      </ol>
    {/if}

    {#if failed}<p class="err">{failed}</p>{/if}

    <footer>
      <button data-cmd="sheet-close" type="button" class="btn" onclick={close}>{done ? 'Close' : 'Cancel'}</button>
      {#if done && resumable}
        <button type="submit" class="btn primary" data-keys="none">Resume it</button>
      {:else if login}
        <button type="submit" class="btn primary" data-keys="none"
          {...off(undefined, [finishing, 'Wait: logging in'], [pasted && !code.trim(), login.flow === 'paste_url' ? 'Paste the address first' : 'Paste the code first'])}>
          {finishing ? 'Logging in…' : pasted ? 'Log in' : 'Signed in'}
        </button>
      {:else if failed && !starting}
        <button type="button" class="btn primary" data-keys="none" onclick={start}>Start again</button>
      {/if}
    </footer>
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
  .mono {
    font-family: var(--mono);
    font-size: 12px;
  }
  ol {
    margin: 0;
    padding-left: 20px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    line-height: 1.45;
  }
  .link {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 8px;
  }
  .link a {
    text-decoration: none;
  }
  .code {
    padding: 2px 8px;
    border: 1px solid var(--line-strong);
    border-radius: 6px;
    background: var(--sunken);
    font-size: 14px;
    letter-spacing: 0.05em;
  }
  input {
    display: block;
    width: 100%;
    margin-top: 6px;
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
</style>
