<script>
  // The provider, model and effort for an agent a dialog starts (Replace,
  // Care-taker): every provider Paseo offers with its account's quota, then
  // the model and effort, filled in for that provider and still editable, and
  // the machine's presets. It renders no wrapper, so its parts sit in the
  // dialog's form like the rest of it.
  import { get } from '../lib/api.js';
  import { availableText } from '../lib/quotatime.js';
  import { pickModel, pickThinking, parseProfile, profileOf } from '../lib/replace.js';
  import { onMount } from 'svelte';

  /** initial: the provider to select first, given the list; prefer: an
   * agent whose model and effort to keep where a provider offers them;
   * remembered: per provider, the {model, thinking} last started on it;
   * tag: a provider's tag beside its name ('' for none); who: what would
   * stop at once on a provider out of quota. */
  let {
    provider = $bindable(''),
    model = $bindable(''),
    thinking = $bindable(''),
    providers = $bindable(/** @type {any[]} */ ([])),
    loading = $bindable(true),
    failed = $bindable(''),
    initial = (/** @type {any[]} */ ps) => ps[0]?.id ?? '',
    prefer = /** @type {any} */ (null),
    remembered = /** @type {Record<string, any>} */ ({}),
    presets = /** @type {string[]} */ ([]),
    disabled = false,
    tag = (/** @type {any} */ _p) => '',
    who = 'the new agent',
  } = $props();

  let list = $state();
  let error = $state('');
  let now = $state(Date.now());

  const current = $derived(providers.find((p) => p.id === provider));
  const models = $derived(current?.models ?? []);
  const currentModel = $derived(models.find((m) => m.id === model));
  const efforts = $derived(currentModel?.thinking ?? []);
  const profile = $derived(profileOf(provider, model, thinking));

  async function load(fresh = false) {
    loading = true;
    error = '';
    try {
      const res = await get('providers', { fresh: fresh ? 1 : '' });
      providers = res.providers ?? [];
      now = Date.now();
      if (!providers.some((p) => p.id === provider)) choose(initial(providers));
      if (!providers.length) error = 'Paseo lists no enabled, available provider.';
    } catch (err) {
      error = err.message;
    } finally {
      loading = false;
    }
  }

  // Selecting a provider fills in its model and effort.
  function choose(id) {
    provider = id;
    const p = providers.find((x) => x.id === id);
    ({ model, thinking } = pickModel(p, prefer, remembered));
    failed = '';
  }
  // A new model keeps the effort if it offers it.
  function chooseModel(id) {
    model = id;
    thinking = pickThinking(models.find((m) => m.id === id), thinking);
  }
  function applyPreset(s) {
    const pr = parseProfile(s);
    const p = providers.find((x) => x.id === pr.provider);
    if (!p) {
      failed = `Preset ${s}: Paseo has no enabled provider ${pr.provider}.`;
      return;
    }
    provider = p.id;
    const m = (p.models ?? []).find((x) => x.id === pr.model) ?? null;
    if (m) {
      model = m.id;
      thinking = pickThinking(m, pr.thinking);
    } else ({ model, thinking } = pickModel(p, prefer, remembered));
    failed = '';
  }

  onMount(() => void load());
  // Focus the selected provider once the list is there, so the arrow keys
  // move between providers and Enter starts.
  $effect(() => {
    if (loading || !provider || !list) return;
    queueMicrotask(() => list?.querySelector(`input[name="provider"][value="${CSS.escape(provider)}"]`)?.focus());
  });

  const quotaText = (p) => {
    if (!p.verdict) return 'quota unknown';
    if (p.verdict === 'usable') return 'quota left';
    if (p.verdict === 'blocked') {
      const at = availableText(p, now).split(', at ')[1];
      return at ? `out of quota · back ${at}` : 'out of quota';
    }
    return 'quota unknown';
  };
</script>

<fieldset class="providers" disabled={disabled} bind:this={list}>
  <legend>Provider</legend>
  {#if loading && !providers.length}
    <p class="faint">Asking Paseo for its providers…</p>
  {:else if error}
    <p class="err">{error}</p>
    <button data-keys="none" type="button" class="btn small" onclick={() => load(true)}>Try again</button>
  {:else}
    {#each providers as p (p.id)}
      <label class="prov" class:on={p.id === provider} class:blocked={p.verdict === 'blocked'}>
        <input type="radio" name="provider" value={p.id} checked={p.id === provider} onchange={() => choose(p.id)} />
        <span class="name">{p.label}
          {#if tag(p)}<span class="tag">{tag(p)}</span>{/if}</span>
        <span class="quota" class:ok={p.verdict === 'usable'} class:bad={p.verdict === 'blocked'}
          title={[p.account && 'Account ' + p.account, availableText(p, now), ...(p.reasons ?? [])].filter(Boolean).join('\n') || 'The quota keeper has not seen an agent on this provider'}>
          {p.account_label ? p.account_label + ' · ' : ''}{quotaText(p)}</span>
      </label>
    {/each}
  {/if}
</fieldset>

{#if current}
  <div class="pickers">
    <label>
      <span class="lbl">Model</span>
      {#if models.length}
        <select value={model} disabled={disabled} onchange={(e) => chooseModel(e.currentTarget.value)}>
          {#each models as m (m.id)}
            <option value={m.id} title={m.description}>{m.label}{m.id === prefer?.model ? ' (as before)' : ''}</option>
          {/each}
        </select>
      {:else}
        <select disabled><option>Provider default</option></select>
      {/if}
    </label>
    <label>
      <span class="lbl">Effort</span>
      {#if efforts.length}
        <select bind:value={thinking} disabled={disabled}>
          {#each efforts as t (t)}
            <option value={t}>{t}{t === currentModel?.default_thinking ? ' (default)' : ''}</option>
          {/each}
        </select>
      {:else}
        <select disabled><option>Provider default</option></select>
      {/if}
    </label>
  </div>
  {#if currentModel?.description}<p class="desc faint">{currentModel.description}</p>{/if}
  {#if current.verdict === 'blocked'}
    <p class="warn">{current.label} is out of quota too; {who} would stop at once.</p>
  {/if}
{/if}

{#if presets.length && providers.length}
  <div class="presets">
    <span class="faint">Presets</span>
    {#each presets as s (s)}
      <button data-keys="none" type="button" class="chip mono" class:on={s === profile} onclick={() => applyPreset(s)}>{s}</button>
    {/each}
  </div>
{/if}

<style>
  .mono {
    font-family: var(--mono);
    font-size: 12px;
  }
  fieldset {
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
  }
  legend,
  .lbl {
    font-size: 11.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--muted);
    margin-bottom: 6px;
    padding: 0;
  }
  .providers {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .prov {
    display: grid;
    grid-template-columns: auto 1fr auto;
    align-items: center;
    gap: 10px;
    padding: 9px 10px;
    border: 1px solid var(--line);
    border-radius: 9px;
    cursor: pointer;
    font-size: 14px;
  }
  .prov:hover:not(:disabled) {
    background: var(--sunken);
  }
  .prov.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .prov.blocked:not(.on) .name {
    color: var(--muted);
  }
  .prov input {
    margin: 0;
    accent-color: var(--accent);
  }
  .tag {
    white-space: nowrap;
    margin-left: 6px;
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--sunken);
    color: var(--muted);
    font-size: 11px;
  }
  .quota {
    font-size: 12px;
    color: var(--faint);
    text-align: right;
  }
  .quota.ok {
    color: var(--ok);
  }
  .quota.bad {
    color: var(--blocked);
  }
  .pickers {
    display: grid;
    grid-template-columns: 2fr 1fr;
    gap: 10px;
  }
  .pickers label {
    display: flex;
    flex-direction: column;
  }
  select {
    font: inherit;
    font-size: 14px;
    padding: 7px 8px;
    border: 1px solid var(--line-strong);
    border-radius: 8px;
    background: var(--panel);
    color: var(--text);
  }
  .desc {
    margin: -6px 0 0;
    font-size: 12.5px;
  }
  .warn,
  .err {
    margin: 0;
    padding: 8px 10px;
    border-radius: 8px;
    font-size: 13px;
    background: var(--blocked-soft);
    color: var(--blocked);
  }
  .presets {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    font-size: 12px;
  }
  .chip {
    border: 1px solid var(--line);
    background: transparent;
    color: inherit;
    border-radius: 999px;
    padding: 3px 9px;
    cursor: pointer;
  }
  .chip.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  @media (max-width: 480px) {
    .pickers {
      grid-template-columns: 1fr;
    }
  }
</style>
