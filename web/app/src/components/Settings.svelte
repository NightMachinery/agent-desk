<script>
  // The settings at one scope: one control per key, showing the resolved
  // value and where it comes from, for all kinds of event or for one.
  import { get, post } from '../lib/api.js';
  import { exportHref } from '../lib/exports.js';
  import { toast } from '../lib/toast.svelte.js';
  import { go, href } from '../lib/route.svelte.js';
  import { desktopText, remoteText, awayChoice, pushText, originText, behaviorLabel, autoContinueText } from '../lib/format.js';
  import { ui, saveUI } from '../lib/ui.svelte.js';
  import PushSettings from './PushSettings.svelte';
  import SectionOrder from './SectionOrder.svelte';
  import NavSettings from './NavSettings.svelte';
  import PromptEditor from './PromptEditor.svelte';
  import { off, BUSY } from '../lib/why.js';
  import { keyFor } from '../lib/keys.svelte.js';
  import { failed } from '../lib/errors.svelte.js';
  import ShareState from './ShareState.svelte';
  import { openCodex } from '../lib/codex.svelte.js';
  const lingerChoices = [0, 15, 30, 60, 120, 300];
  const lingerText = (n) => (n === 0 ? 'Drop it at once' : n < 60 ? `${n} seconds` : n === 60 ? '1 minute' : `${n / 60} minutes`);

  let { path = '', stamp = '', onchange = () => {} } = $props();

  // The org files (orgfiles.go): the server renders them once the desk has
  // been quiet for `debounce` seconds, when on. Shared by every device.
  const quietChoices = [1, 2, 5, 10, 30, 60, 300];
  const quietText = (n) => (n < 60 ? `${n} second${n === 1 ? '' : 's'}` : n === 60 ? '1 minute' : `${n / 60} minutes`);
  let org = $state(/** @type {any} */ (null));
  let orgBusy = $state(false);
  async function loadOrg() {
    try {
      org = await get('render');
    } catch {
      org = null;
    }
  }
  // Task changes (taskchanges.go): the server tells the agent working on a
  // task when the user changes its state, once no change has come for
  // `debounce` seconds. Shared by every device.
  const tellChoices = [3, 5, 10, 15, 30, 60, 120, 300, 600];
  let tc = $state(/** @type {any} */ (null));
  async function loadTc() {
    try {
      tc = await get('task-changes');
    } catch {
      tc = null;
    }
  }
  async function saveTc(over) {
    const data = { enabled: tc.enabled, debounce: tc.debounce, ...over };
    try {
      await post('dashboard-prefs', { key: 'task-changes', data });
      tc = { ...tc, ...data };
    } catch (err) {
      failed(err);
    }
  }
  // Reminders to agents (reminders.go): which are on, and on what; shared
  // by every device. Their templates, and every other prompt the desk
  // sends, are files on this machine (api/prompts).
  const hourChoices = [0, 1, 3, 6, 12, 24];
  const hourText = (n) => (n === 0 ? 'every time' : n === 1 ? '1 hour' : `${n} hours`);
  let rem = $state(/** @type {any} */ (null));
  let prompts = $state(/** @type {any[]} */ ([]));
  async function loadRem() {
    try {
      rem = await get('reminders');
    } catch {
      rem = null;
    }
    try {
      prompts = (await get('prompts')).prompts ?? [];
    } catch {
      prompts = [];
    }
  }
  async function saveRem(part, over) {
    const data = { ...rem, [part]: { ...rem[part], ...over } };
    try {
      await post('dashboard-prefs', { key: 'reminders', data });
      rem = data;
    } catch (err) {
      failed(err, 'save the reminders');
    }
  }
  const reminderNames = ['nag-no-task.md', 'nag-velocity.md'];
  const promptAt = (name) => prompts.findIndex((x) => x.name === name);
  $effect(() => {
    stamp;
    if (!path) loadOrg(), loadTc(), loadRem();
  });
  async function saveOrg(over) {
    const data = { enabled: org.enabled, debounce: org.debounce, ...over };
    try {
      await post('dashboard-prefs', { key: 'render', data });
      org = { ...org, ...data };
      setTimeout(loadOrg, 800); // turning it on renders at once
    } catch (err) {
      failed(err);
    }
  }
  async function renderOrg() {
    orgBusy = true;
    try {
      org = await post('render', {});
      toast(`Org files rendered in ${org.took_ms} ms.`, 'ok');
    } catch (err) {
      failed(err);
    } finally {
      orgBusy = false;
    }
  }
  const orgWhen = (ts) => new Date(ts).toLocaleString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', day: 'numeric', month: 'short' });

  let cls = $state('*');
  let view = $state(null);
  let error = $state('');
  let busy = $state(false);
  let dest = $state('');
  let reserveText = $state('');
  let slotsText = $state('');
  /** Who has and awaits this machine's slots (api/resources). null before it is read. */
  let slotsNow = $state(null);
  /** What the reserve stands at on this machine (api/reserve), or null before it is read. */
  let reserveNow = $state(null);
  /** Paseo's agents.defaultSendBehavior on this machine (api/paseo-send):
   * how a message from another agent reaches a busy one. null before it is read. */
  let paseoSend = $state(null);
  /** Whether the other machines copy this one's Paseo and Claude Code
   * settings, which, and how each stands (api/settings-share). null before
   * it is read. */
  let share = $state(null);
  const shareNames = { 'paseo.share': 'paseo', 'claude.share': 'claude' };
  // These have the Codex page, which one row here opens.
  const onCodexPage = ['codex.rotation', 'codex.gate', 'codex.programs', 'codex.push', 'codex.share'];

  const classNames = {
    '*': 'All kinds',
    'ask-blocked': 'Blocked questions',
    stopped: 'Agents stopped by an error',
    reset: 'Limit resets about to expire',
    'ask-default': 'Questions with a default',
    response: 'Responses to your messages',
    deliverable: 'Deliverables (deployments, packages)',
    'tell-notify': 'Notices that ask to notify',
    tell: 'Other notices',
    done: 'Done reports',
  };
  const keyNames = {
    'deliver.behavior': 'Messages to a busy agent',
    'notify.desktop': 'Desktop notification',
    'notify.remote': 'Phone notification',
    'notify.remote.dest': 'Phone destination',
    'notify.push': 'When to push (to every device with push turned on)',
    'auto-continue.main': 'Auto-continue for main agents',
    'auto-continue.subagents': 'Auto-continue for subagents',
    'quota.reserve': 'Quota kept free (agents and gate apps stop short of it)',
    'paseo.share': "Other machines copy this one's Paseo settings",
    'resets.auto-use': 'Use a limit reset in its last hour (else it is lost)',
    'claude.share': "Other machines copy this one's Claude Code settings",
    'resource.slots': 'How many of a thing agents may run at once (Android emulators)',
    'sweep.daily': 'Clean up old sessions and replaced builds once a day (the Storage page, SPC o d)',
  };

  const hm = (t) => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

  async function load() {
    try {
      view = await get('prefs', { path, class: cls === '*' ? '' : cls });
      dest = view.keys.find((k) => k.key === 'notify.remote.dest')?.value ?? '';
      const rv = view.keys.find((k) => k.key === 'quota.reserve')?.value ?? 'off';
      reserveText = rv === 'off' ? '' : rv;
      slotsText = view.keys.find((k) => k.key === 'resource.slots')?.value ?? '';
      if (!path) get('resources').then((r) => (slotsNow = r), (e) => (slotsNow = { error: e.message }));
      if (!path) get('reserve').then((r) => (reserveNow = r), () => (reserveNow = null));
      if (!path) get('paseo-send').then((r) => (paseoSend = r), (e) => (paseoSend = { error: e.message }));
      if (!path) get('settings-share').then((r) => (share = r), (e) => (share = { error: e.message }));
      error = '';
    } catch (e) {
      error = e.message;
    }
  }
  $effect(() => {
    void [path, cls, stamp];
    load();
  });

  // choice: the text of an option under the setting's own heading.
  function valueText(key, v, choice = false) {
    if (key === 'deliver.behavior') return `${behaviorLabel[v] || v} (${v})`;
    if (key === 'notify.desktop') return desktopText(v);
    if (key === 'notify.remote') return choice ? awayChoice(v) : remoteText(v, view?.remote_label);
    if (key === 'notify.push') return choice ? awayChoice(v) : pushText(v);
    if (key.startsWith('auto-continue.')) return autoContinueText(v);
    return v || 'not set';
  }
  function choices(k) {
    const out = [...(k.options ?? [])];
    if (k.key === 'notify.desktop') for (const h of view.hosts) if (!out.includes(h)) out.push(h);
    if (k.value && !out.includes(k.value)) out.unshift(k.value);
    return out;
  }
  async function savePaseoSend(value) {
    busy = true;
    try {
      const res = await post('paseo-send', { value });
      toast(res.note || 'Saved.', 'ok');
      paseoSend = await get('paseo-send');
    } catch (e) {
      failed(e);
    } finally {
      busy = false;
    }
  }
  async function save(k, value) {
    busy = true;
    try {
      const body = { scope: path, key: k.key, value };
      if (!k.classless && cls !== '*') body.class = cls;
      const res = await post('pref', body);
      toast(value === null ? 'Reset to the inherited value.' : res.note || 'Saved.', 'ok');
      await load();
      onchange();
    } catch (e) {
      failed(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="settings">
  <div class="scope-line">
    <span class="faint">Scope</span>
    <strong>{path || 'Everywhere'}</strong>
    {#if path}<a class="faint link" href={href({ item: '', settings: 'all' })}>global settings</a>{/if}
  </div>
  <label class="field">
    <span class="field-name">For</span>
    <select class="input" bind:value={cls}>
      {#each Object.entries(classNames) as [v, name] (v)}<option value={v}>{name}</option>{/each}
    </select>
  </label>

  {#if error}
    <div class="empty">{error}</div>
  {:else if view}
    <!-- Read at the global scope only, so a project's page leaves them out. -->
    {#each view.keys.filter((k) => !(['quota.reserve', 'resets.auto-use', 'sweep.daily', 'resource.slots'].includes(k.key) || shareNames[k.key]) || !path).filter((k) => !onCodexPage.includes(k.key)) as k (k.key)}
      <div class="key">
        <div class="key-head">
          <span class="key-name">{view.remote_label ? (keyNames[k.key] || k.key).replace('Phone', view.remote_label) : keyNames[k.key] || k.key}</span>
          <span class="mono faint">{k.key}</span>
        </div>
        {#if k.key === 'notify.remote.dest'}
          <div class="dest">
            <input class="input" bind:value={dest} placeholder="where your phone notifier sends" disabled={busy} />
            <button data-keys="none" class="btn small" {...off(undefined, [busy, BUSY], [!dest.trim(), 'Type where it sends first'], [dest === k.value, 'Unchanged'])} onclick={() => save(k, dest.trim())}>Save</button>
          </div>
        {:else if k.key === 'quota.reserve'}
          <div class="dest">
            <input class="input" data-cmd="quota-reserve" bind:value={reserveText} placeholder="e.g. codex:cis, claude:work=15, codex:fm/weekly=20" disabled={busy} />
            <button data-keys="none" class="btn small" {...off(undefined, [busy, BUSY], [(reserveText.trim() || 'off') === k.value, 'Unchanged'])} onclick={() => save(k, reserveText.trim() || 'off')}>Save</button>
          </div>
          <div class="faint small">Accounts as agent-quotas names them; a bare name keeps 10% of each window, <span class="mono">=15</span> keeps 15%, <span class="mono">/weekly=20</span> sets one window, <span class="mono">codex:all=5</span> every Codex account. <span class="mono">codex:cis@scion=5</span> is one machine, <span class="mono">codex:cis@vps.bot=0</span> one app at the Codex gate there, and <span class="mono">~2026-12-31T18:00Z</span> at the end lets an entry end; the most specific one counts. Your own use counts too. Past it, Paseo agents on the account are paused (Codex ones move to another account when rotation is on) and resumed once it is clear.</div>
          {#if reserveNow}
            {#each Object.entries(reserveNow.reached ?? {}) as [id, r] (id)}
              <div class="small"><strong>{id}</strong> is past its reserve: {r.why}{r.until && !r.until.startsWith('0001') ? `; clear at ${new Date(r.until).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' })}` : ''}</div>
            {/each}
            {#each reserveNow.held ?? [] as h (h.paseo)}
              <div class="small">Paused on {reserveNow.host}: <strong>{h.title || h.paseo}</strong> on {h.account}{h.waiting ? ' (clear now; auto-continue is off, so it waits for you)' : ''}</div>
            {/each}
            {#if reserveNow.error}<div class="small faint">On {reserveNow.host}: {reserveNow.error}</div>{/if}
          {/if}
        {:else if k.key === 'resource.slots'}
          <div class="dest">
            <input class="input" data-cmd="resource-slots" bind:value={slotsText} placeholder="emulator=1" disabled={busy} />
            <button data-keys="none" class="btn small" {...off(undefined, [busy, BUSY], [!slotsText.trim(), 'Type how many, such as emulator=1'], [slotsText.trim() === k.value, 'Unchanged'])} onclick={() => save(k, slotsText.trim())}>Save</button>
          </div>
          <div class="faint small"><span class="mono">emulator=1</span> is one at a time on each machine; <span class="mono">emulator@{slotsNow?.host || 'machine'}=2</span> sets one machine, and <span class="mono">=0</span> allows none. An agent waits its turn. An emulator started without asking counts too, but nothing stops it.</div>
          {#if slotsNow?.error}<div class="small faint">{slotsNow.error}</div>{/if}
          {#each slotsNow?.resources ?? [] as r (r.name)}
            <div class="small"><strong>{r.name}</strong> on {slotsNow.host}: {r.held.length + r.others.length} of {r.slots} in use</div>
            {#each r.held as h (h.id)}<div class="small faint">{h.agent || `Process ${h.pid}`} since {hm(h.since)}{h.until ? `, until ${hm(h.until)}` : ''}: {h.reason}</div>{/each}
            {#each r.others as o (o.pid)}<div class="small faint">{o.name} since {hm(o.start)}, started without asking (process {o.pid})</div>{/each}
            {#each r.waiting as h (h.id)}<div class="small faint">Waiting: {h.agent || `process ${h.pid}`} since {hm(h.since)}, {h.reason}</div>{/each}
          {/each}
        {:else}
          <select class="input" data-cmd={k.key === 'paseo.share' ? 'settings-share' : undefined} value={k.value} disabled={busy} onchange={(e) => save(k, e.currentTarget.value)}>
            {#each choices(k) as v (v)}<option value={v}>{valueText(k.key, v, true)}</option>{/each}
          </select>
        {/if}
        <div class="origin">
          <span class="faint">{originText(k.origin, path)}{k.classless && cls !== '*' ? ' · the same for every kind' : ''}{k.key.startsWith('auto-continue.') ? ' · an agent with its own choice keeps it' : ''}</span>
          {#if k.here}<button data-keys="none" class="btn ghost small" {...off(undefined, [busy, BUSY])} onclick={() => save(k, null)}>Reset to inherited</button>{/if}
        </div>
        {#if k.differs?.length}
          <div class="differs faint">
            Differs for {k.differs.map((d) => `${(classNames[d.class] || d.class).toLowerCase()} (${valueText(k.key, d.value)})`).join(', ')}.
          </div>
        {/if}
        {#if k.key === 'resets.auto-use'}
          <div class="note faint small">
            An unused limit reset is lost when it expires, so the desk warns you 24 hours, 3 hours and 1 hour before. With this on, it uses one itself an hour before; that cannot be undone. One you entered by hand stays a reminder: use it on claude.ai. Read on the hub.
          </div>
        {/if}
        {#if shareNames[k.key] && share}
          <div class="paseo-sub"><ShareState {share} name={shareNames[k.key]} on={k.value === 'on'} /></div>
        {/if}
        <!-- Paseo's own setting, for messages agents send each other: a machine's daemon, so global only. -->
        {#if k.key === 'deliver.behavior' && !path && paseoSend}
          <div class="paseo-sub">
            <div class="key-head">
              <span class="key-name">Messages from other agents</span>
              <span class="mono faint">paseo agents.defaultSendBehavior</span>
            </div>
            {#if paseoSend.error}
              <div class="note faint">Paseo on {paseoSend.host || 'this machine'}: {paseoSend.error}</div>
            {:else}
              <select class="input" value={paseoSend.value} disabled={busy} onchange={(e) => savePaseoSend(e.currentTarget.value)}>
                {#each ['steer', 'queue'].includes(paseoSend.value) ? ['steer', 'queue'] : [paseoSend.value, 'steer', 'queue'] as v (v)}<option value={v}>{valueText('deliver.behavior', v, true)}</option>{/each}
              </select>
              <div class="note faint">
                What a message one agent sends another through Paseo on {paseoSend.host} does when the sender names no behaviour{paseoSend.unset ? " (unset: Paseo's default)" : ''}. The setting above covers messages from the desk.
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {/each}
    {#if view.overrides.length}
      <details class="overrides">
        <summary>Every override on the desk ({view.overrides.length})</summary>
        <ul>
          {#each view.overrides as p (p.id)}
            <li>
              <span class="mono">{p.key}</span> = <strong>{p.value}</strong>
              <span class="faint">{p.scope || 'everywhere'}{p.class !== '*' ? ` · ${p.class}` : ''}</span>
            </li>
          {/each}
        </ul>
      </details>
    {/if}
  {:else}
    <div class="skeleton"></div>
  {/if}

  {#if !path}
    <div class="key">
      <div class="key-head">
        <span class="key-name">Codex</span>
        <button data-cmd="codex-accounts" class="btn small" onclick={() => openCodex()}>Open its page</button>
      </div>
      <div class="origin"><span class="faint">Accounts and rotation, who keeps the logins, the programs on another machine, and the settings the machines share.</span></div>
    </div>
    <div class="key" id="section-order">
      <div class="key-head">
        <span class="key-name">Order of the list's sections</span>
        <span class="mono faint">every device</span>
      </div>
      <SectionOrder />
    </div>
    <div class="key" id="nav-order">
      <div class="key-head">
        <span class="key-name">Auto-navigation: where n and moving on go</span>
        <span class="mono faint">every device</span>
      </div>
      <div class="origin"><span class="faint">Only open items: an open question, an unread item. Drag the criteria into the order that should decide; the switch turns one off.</span></div>
      <NavSettings />
    </div>
    <PushSettings {stamp} />
    <div class="key">
      <div class="key-head">
        <span class="key-name">Keep a read item in the list for</span>
        <span class="mono faint">this device</span>
      </div>
      <select class="input" value={ui.lingerSeconds} onchange={(e) => ((ui.lingerSeconds = +e.currentTarget.value), saveUI())}>
        {#each lingerChoices as n (n)}<option value={n}>{lingerText(n)}</option>{/each}
      </select>
      <div class="origin"><span class="faint">Opening an item marks it read. It stays in place, dimmed once you move on, for this long.</span></div>
    </div>
    <div class="key">
      <div class="key-head">
        <span class="key-name">Move to the next item</span>
        <span class="mono faint">this device</span>
      </div>
      <label class="check"><input type="checkbox" checked={ui.nextAfterQuestion} onchange={(e) => ((ui.nextAfterQuestion = e.currentTarget.checked), saveUI())} /> after dealing with an item: answering, approving, denying or dismissing a question, or marking any other item read (a deliverable's Dismiss and Works too)</label>
      <label class="check"><input type="checkbox" checked={ui.nextAfterMessage} onchange={(e) => ((ui.nextAfterMessage = e.currentTarget.checked), saveUI())} /> after sending a message in a conversation</label>
      <div class="origin"><span class="faint">On a wide screen, to the next open item in the auto-navigation order; on a phone, back to the list. Off: stay on the item.</span></div>
    </div>
    <div class="key">
      <div class="key-head">
        <span class="key-name">Toasts on a phone</span>
        <span class="mono faint">this device</span>
      </div>
      <select class="input" data-cmd="toasts-at" value={ui.toastsAt} onchange={(e) => ((ui.toastsAt = e.currentTarget.value), saveUI())}>
        <option value="bottom">At the bottom, above the controls</option>
        <option value="top">Docked at the top, pushing the page down</option>
      </select>
      <div class="origin"><span class="faint">Up to 900 px wide. At the top they never cover anything, but the page shifts while one shows. A wider screen always shows them at the bottom.</span></div>
    </div>
    <div class="key">
      <div class="key-head">
        <span class="key-name">Animations</span>
        <span class="mono faint">this device</span>
      </div>
      <label class="check"><input type="checkbox" data-cmd="animations" checked={ui.animate} onchange={(e) => ((ui.animate = e.currentTarget.checked), saveUI())} /> Animate the dashboard: rows marked read fold away, a repeated toast bumps</label>
      <div class="origin"><span class="faint">Off: rows leave the list at once. The system's reduce-motion setting does not change this.</span></div>
    </div>
    <div class="key" id="org-files">
      <div class="key-head">
        <span class="key-name">Org files</span>
        <span class="mono faint">every device</span>
      </div>
      {#if org}
        <label class="check"><input type="checkbox" checked={org.enabled} onchange={(e) => saveOrg({ enabled: e.currentTarget.checked })} /> Keep them up to date, once the desk has been quiet for</label>
        <select class="input" aria-label="Quiet time before the org files are rendered" value={org.debounce} {...off(undefined, [!org.enabled, 'Turn on rendering the org files first'])} onchange={(e) => saveOrg({ debounce: +e.currentTarget.value })}>
          {#each quietChoices as n (n)}<option value={n}>{quietText(n)}</option>{/each}
        </select>
        <div class="org-acts">
          <button class="btn small" data-cmd="org-render" {...off(undefined, [orgBusy, 'Wait: rendering'])} onclick={renderOrg}>Render now</button>
          <a class="btn small" data-cmd="org-export" href={exportHref()} download title="The inbox, boards, tasks and ledger as top-level headings of one file">Export as one .org file</a>
          <a class="btn small ghost" data-cmd="org-export-inbox" href={exportHref({ scope: 'inbox' })} download>Inbox only</a>
          <a class="btn small ghost" data-cmd="org-export-zip" href={exportHref({ zip: '1' })} download title="The same files as the render folder">As a zip</a>
        </div>
        <div class="origin">
          <span class="faint">
            The inbox, a board per project and a ledger per month, as org, in <span class="mono">{org.dir}</span>: for Emacs (agent-desk.el) and <code>cat</code>. Export downloads them as one .org file (or the same files as a zip); a node or an item exports alone from its page (<span class="mono">{keyFor('org-export-node') || 'M-x org-export-node'}</span>, <span class="mono">{keyFor('org-export-item') || 'M-x org-export-item'}</span>); <code>agent-desk render</code> renders them from a shell.
            {#if org.last}Last rendered {orgWhen(org.last)}, in {org.took_ms} ms.{/if}
            {#if org.error}<span class="err">Last render failed: {org.error}</span>{/if}
          </span>
        </div>
      {:else}
        <span class="faint">Cannot read the org file settings from the desk.</span>
      {/if}
    </div>
    <div class="key" id="task-changes">
      <div class="key-head">
        <span class="key-name">Telling agents about task changes</span>
        <span class="mono faint">every device</span>
      </div>
      {#if tc}
        <label class="check"><input type="checkbox" checked={tc.enabled} onchange={(e) => saveTc({ enabled: e.currentTarget.checked })} /> When you mark a task done, drop, reopen, start or defer it, tell the agent working on it once you have made no change for</label>
        <select class="input" aria-label="Quiet time before agents are told of task changes" value={tc.debounce} {...off(undefined, [!tc.enabled, 'Turn on telling agents of task changes first'])} onchange={(e) => saveTc({ debounce: +e.currentTarget.value })}>
          {#each [...new Set([...tellChoices, tc.debounce])].sort((a, b) => a - b) as n (n)}<option value={n}>{quietText(n)}</option>{/each}
        </select>
        <div class="origin">
          <span class="faint">
            Each agent gets one message for all your changes in that time; a change you undo in it is not sent. Reopen asks what is still wrong (you can leave it empty) and passes that on. The wording is <span class="mono">internal/prompts/task-changes.md</span>; a copy in <span class="mono">~/.config/agent-desk/prompts/</span> replaces it.
          </span>
        </div>
      {:else}
        <span class="faint">Cannot read this setting from the desk.</span>
      {/if}
    </div>
    <div class="key" id="reminders">
      <div class="key-head">
        <span class="key-name">Reminders to agents</span>
        <span class="mono faint">every device</span>
      </div>
      {#if rem}
        <div class="sub">No started task</div>
        <label class="check"><input type="checkbox" data-cmd="reminders" checked={rem.no_task.on} onchange={(e) => saveRem('no_task', { on: e.currentTarget.checked })} /> When a message reaches an agent with no started task at its node, add one line asking it to file and start one. On:</label>
        <div class="occasions">
          {#each [['user', 'messages you type'], ['desk', 'your answers and messages from the desk'], ['heartbeat', 'Paseo heartbeats and schedules'], ['agent', 'messages from other agents']] as [k, label] (k)}
            <label class="check"><input type="checkbox" checked={rem.no_task[k]} disabled={!rem.no_task.on} onchange={(e) => saveRem('no_task', { [k]: e.currentTarget.checked })} /> {label}</label>
          {/each}
        </div>
        <div class="origin"><span class="faint">Never on cache keepalive pings, <code>/compact</code> and other slash commands, harness notices or the auto-continue ping. It comes from the prompt hook (<code>agent-desk hook prompt</code>), which adds its output to the message.</span></div>
        {#if promptAt('nag-no-task.md') >= 0}<PromptEditor bind:prompt={prompts[promptAt('nag-no-task.md')]} />{/if}
        <div class="sub">Velocity</div>
        <label class="check"><input type="checkbox" checked={rem.velocity.on} onchange={(e) => saveRem('velocity', { on: e.currentTarget.checked })} /> When a coordinator marks a task done, ask it to update its velocity slot when the slot is missing or older than</label>
        <select class="input" aria-label="How old the velocity slot may be before the reminder" value={rem.velocity.hours} {...off(undefined, [!rem.velocity.on, 'Turn on the velocity reminder first'])} onchange={(e) => saveRem('velocity', { hours: +e.currentTarget.value })}>
          {#each [...new Set([...hourChoices, rem.velocity.hours])].sort((a, b) => a - b) as n (n)}<option value={n}>{hourText(n)}</option>{/each}
        </select>
        <div class="origin"><span class="faint">A coordinator holds a run's top node, or a node with nodes under it. <code>agent-desk task done</code> prints the line to it.</span></div>
        {#if promptAt('nag-velocity.md') >= 0}<PromptEditor bind:prompt={prompts[promptAt('nag-velocity.md')]} />{/if}
      {:else}
        <span class="faint">Cannot read this setting from the desk.</span>
      {/if}
    </div>
    {#if prompts.length}
      <div class="key" id="prompts">
        <div class="key-head">
          <span class="key-name">Other prompts the desk sends</span>
          <span class="mono faint">this machine</span>
        </div>
        <div class="origin"><span class="faint">Go templates. Your copy of one, saved here or written by hand, replaces the built-in one on this machine.</span></div>
        {#each prompts as p, i (p.name)}
          {#if !reminderNames.includes(p.name)}
            <details class="more-prompt">
              <summary><span class="mono">{p.name}</span>{#if p.overridden} <span class="chip">your copy</span>{/if}</summary>
              <PromptEditor bind:prompt={prompts[i]} />
            </details>
          {/if}
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .org-acts {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .org-acts a {
    text-decoration: none;
  }
  .err {
    color: var(--blocked);
  }
  .sub {
    margin-top: 6px;
    font-size: 12px;
    font-weight: 700;
    color: var(--muted);
  }
  .occasions {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-left: 20px;
  }
  .more-prompt summary {
    cursor: pointer;
    font-size: 13px;
  }
  .check {
    display: flex;
    gap: 6px;
    align-items: center;
    font-size: 13px;
  }
  .settings {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .scope-line {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex-wrap: wrap;
    font-size: 13px;
  }
  .link {
    text-decoration: underline;
    margin-left: auto;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .field-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--muted);
  }
  .key {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 10px 12px;
    border-radius: 10px;
    background: var(--sunken);
  }
  .key-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
  }
  .key-name {
    font-weight: 600;
    font-size: 13.5px;
  }
  .key-head .mono {
    font-size: 11px;
  }
  .origin {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 26px;
    font-size: 12px;
  }
  .differs {
    font-size: 12px;
  }
  .paseo-sub {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-top: 4px;
    padding-top: 8px;
    border-top: 1px solid var(--line);
  }
  .paseo-sub .note {
    font-size: 12px;
  }
  .dest {
    display: flex;
    gap: 6px;
  }
  .overrides {
    font-size: 12.5px;
  }
  .overrides summary {
    cursor: pointer;
    color: var(--muted);
  }
  .overrides ul {
    margin: 6px 0 0;
    padding-left: 18px;
  }
  .skeleton {
    height: 200px;
    border-radius: 10px;
    background: var(--sunken);
  }
</style>
