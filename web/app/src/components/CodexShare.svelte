<script>
  // Whether the other machines copy the hub's Codex settings (codex.share),
  // and how each stands.
  import { get, post } from '../lib/api.js';
  import { toast } from '../lib/toast.svelte.js';
  import { failed } from '../lib/errors.svelte.js';
  import ShareState from './ShareState.svelte';

  let { stamp = '' } = $props();
  let value = $state(''); // on, off, or '' before it is read
  let share = $state.raw(/** @type {any} */ (null));
  let error = $state('');
  let busy = $state(false);

  async function load() {
    try {
      const prefs = await get('prefs', { path: '', class: '' });
      value = prefs.keys?.find((k) => k.key === 'codex.share')?.value ?? 'off';
      error = '';
    } catch (e) {
      error = e.message;
    }
    get('settings-share').then((r) => (share = r), (e) => (share = { error: e.message }));
  }
  $effect(() => {
    stamp;
    load();
  });

  async function toggle(e) {
    const box = e.currentTarget;
    const next = value === 'on' ? 'off' : 'on';
    busy = true;
    try {
      await post('pref', { scope: '', key: 'codex.share', value: next });
      value = next;
      toast(next === 'on' ? 'The other machines copy these Codex settings.' : 'Each machine keeps its own Codex settings.', 'ok');
    } catch (err) {
      failed(err);
      box.checked = value === 'on';
    } finally {
      busy = false;
    }
  }
</script>

<h2 id="codex-settings">Settings</h2>
{#if error}<p class="err" role="alert">Could not read it: {error}</p>{/if}
<label>
  <input type="checkbox" data-cmd="codex-share-toggle" checked={value === 'on'} disabled={!value || busy} onchange={toggle} />
  <span>
    <b>Other machines copy {share?.hub || 'this machine'}'s Codex settings</b>
    <span class="faint">Model, effort, context window and a few more; listed below.</span>
  </span>
</label>
{#if share}<ShareState {share} name="codex" on={value === 'on'} />{/if}

<style>
  label {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 10px;
    font-size: 13px;
    cursor: pointer;
  }
  label input {
    margin-top: 3px;
  }
  label span span {
    display: block;
  }
  p {
    margin: 0;
  }
  .err {
    color: var(--blocked);
    overflow-wrap: anywhere;
  }
</style>
