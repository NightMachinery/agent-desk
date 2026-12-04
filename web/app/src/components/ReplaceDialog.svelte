<script>
  // Replace an agent out of quota: pick the provider for the new agent from
  // every one Paseo offers (with its account's quota), then its model and
  // effort, filled in for that provider and still editable (ProviderPicker,
  // shared with the Care-taker dialog). The new agent recovers the old one's
  // partial work, takes over its role and desk nodes, and archives it
  // (prompt: replace-agent.md).
  import { post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { pickProvider, profileOf, profileSummary } from '../lib/replace.js';
  import { short } from '../lib/format.js';
  import { off } from '../lib/why.js';
  import Sheet from './Sheet.svelte';
  import ProviderPicker from './ProviderPicker.svelte';

  /** agent: a card of api/quota; presets: the [quota] profiles of its
   * machine; remote: it runs on another machine, which starts the new agent. */
  let { agent = null, presets = [], remote = false, onclose = () => {}, ondone = () => {} } = $props();

  const KEY = 'agent-desk:replace';
  const saved = (() => {
    try {
      return JSON.parse(localStorage.getItem(KEY) ?? '{}');
    } catch {
      return {};
    }
  })();
  const remembered = saved.models ?? {};

  let providers = $state(/** @type {any[]} */ ([]));
  let loading = $state(true);
  let provider = $state('');
  let model = $state('');
  let thinking = $state('');
  let starting = $state(false);
  let failed = $state('');

  const current = $derived(providers.find((p) => p.id === provider));
  const profile = $derived(profileOf(provider, model, thinking));

  async function start(e) {
    e?.preventDefault();
    if (!profile || starting) return;
    starting = true;
    failed = '';
    try {
      const res = await post('quota', { action: 'replace', id: agent.paseo, profile, host: agent.host });
      try {
        localStorage.setItem(KEY, JSON.stringify({ provider, models: { ...remembered, [provider]: { model, thinking } } }));
      } catch {
        // Private mode: the choice is not remembered.
      }
      toast(res.note || `Started a replacement on ${current?.label ?? provider}.`, 'ok', 8000);
      ondone();
      close();
    } catch (err) {
      failed = err.message;
    } finally {
      starting = false;
    }
  }

  const close = () => onclose();
</script>

<!-- A Sheet, so the keys work in it; Escape, a tap outside, q and Cancel close it. -->
<Sheet title={`Replace “${agent?.title || short(agent?.paseo ?? '')}”`} done="" width={540}
  bind:open={() => true, (v) => { if (!v) close(); }}>
  <form onsubmit={start}>
    <header>
      <p class="lead">A new agent recovers its partial work, takes over its role and desk nodes, and archives it.
        {#if agent?.model}It ran <span class="mono">{agent.provider}/{agent.model}{agent.thinking ? '@' + agent.thinking : ''}</span>.{/if}
        {#if remote}It runs on {agent.host}, which starts the new agent there; the providers and quota below are this machine's.{/if}</p>
    </header>

    <ProviderPicker bind:provider bind:model bind:thinking bind:providers bind:loading bind:failed
      initial={(ps) => pickProvider(ps, agent, saved.provider)} prefer={agent} {remembered} {presets} disabled={starting}
      tag={(p) => (p.id === agent?.provider ? 'this agent’s' : '')} />

    {#if failed}<p class="err">{failed}</p>{/if}

    <footer>
      <span class="profile faint" title="The profile handed to launch_command">{profileSummary(providers, provider, model, thinking)}</span>
      <button data-cmd="sheet-close" type="button" class="btn" onclick={close}>Cancel</button>
      <button type="submit" class="btn primary" data-keys="none" {...off(undefined, [starting, 'Wait: starting the new agent'], [loading && !providers.length, 'Wait: loading the providers'], [!profile, 'Pick a provider first'])}>
        {starting ? 'Starting…' : 'Start replacement'}
      </button>
    </footer>
    <p class="keys faint">↑↓ provider · Tab to model and effort · Enter starts · Esc cancels</p>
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
    footer {
      flex-wrap: wrap;
    }
    .profile {
      flex-basis: 100%;
    }
  }
</style>
