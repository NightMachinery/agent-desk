<script>
  // How the machines stand to one program's shared settings, from GET
  // api/settings-share: what is copied, and each machine in step or not.
  let { share, name, on } = $props();
  const p = $derived(share.programs?.[name]);
  // What each program's list covers and leaves out, after "Copied from HOST: ".
  const shareCovers = {
    paseo: 'how agents behave, which tools they get, and the agent profiles (added or updated; a machine keeps its own); never listen addresses, providers or plugins.',
    codex: 'model, effort, context window, compaction and a few display choices; never approvals, sandbox, hooks, MCP servers, project trust, plugins or logins. New sessions use them; running ones keep theirs.',
    claude: 'model, effort, compaction, output style and notices; never permissions, hooks, env, plugins, status line or logins.',
  };
</script>

<div class="share-state">
  {#if share.error || !p}
    <div class="note faint">{share.error || 'Nothing is known about these settings.'}</div>
  {:else if share.hub && share.hub !== share.host}
    <div class="note faint">Read on the hub, {share.hub}: this machine copies {share.hub}'s {p.label} settings while it is on there.</div>
  {:else}
    <div class="note faint">
      Copied from {share.host}: {shareCovers[name]}
      {#if !share.hub}No sync hub is set, so no machine copies them.{/if}
    </div>
    <details class="note faint">
      <summary>The {p.paths.length} settings</summary>
      <span class="mono">{p.paths.join(', ')}</span>
    </details>
    {#if p.error}<div class="small share-row"><span class="bad">{share.host}'s {p.label} settings could not be read: {p.error}</span></div>{/if}
    {#each p.machines as m (m.host)}
      {@const pass = m.pass}
      <div class="small share-row">
        <strong>{m.host}</strong>
        {#if m.unknown}<span class="faint">says nothing about these: its agent-desk is older</span>
        {:else if m.error}<span class="faint">its {p.label} settings could not be read: {m.error}</span>
        {:else if p.error}<span class="faint">not compared</span>
        {:else if !m.differ?.length}<span class="ok">in step</span>
        {:else if m.link}<span class="faint">differs in {m.differ.join(', ')}. Its settings file links to <span class="mono">{m.link}</span>, so the desk never writes it: bring that file up to date there</span>
        {:else if on && pass?.error}<span class="bad">not in step: {pass.error}</span>
        {:else}<span class="faint">differs in {m.differ.join(', ')}{on ? '; copies them on its next exchange' : ''}</span>{/if}
        {#if m.link && !m.differ?.length && !m.error}<span class="faint">· through <span class="mono">{m.link}</span>, a linked file the desk never writes</span>{/if}
        {#if pass?.skipped?.length}<span class="faint">· without {pass.skipped.join(', ')}: it lacks their provider</span>{/if}
        {#if pass?.changed?.length && !pass.error}<span class="faint">· last set {pass.changed.length} at {new Date(pass.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>{/if}
      </div>
    {:else}
      <div class="small faint">No other machine has been in touch in the last few minutes.</div>
    {/each}
  {/if}
</div>

<style>
  .share-state {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-top: 4px;
    font-size: 12.5px;
  }
  .note {
    font-size: 12px;
  }
  .note .mono,
  .share-row .mono {
    overflow-wrap: anywhere;
  }
  summary {
    cursor: pointer;
  }
  .share-row {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .ok {
    color: var(--ok);
  }
  .bad {
    color: var(--blocked);
  }
</style>
