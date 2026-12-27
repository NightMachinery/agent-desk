<script>
  // The Spend page: what OpenCode's calls cost per day and model, and each
  // OpenCode seat's credit (OpenRouter's balance), from agent-quotas (GET
  // api/spend, read from OpenCode's own database). Two stacked-bar charts on
  // one axis each: cost per day (pay-per-token seats) and tokens per day
  // (every seat, so flat-rate plans such as Alibaba's Token Plan show too),
  // with a hover or tap layer per day, a legend, and a table view.
  import { get } from '../lib/api.js';
  import { go } from '../lib/route.svelte.js';
  import { openCodex } from '../lib/codex.svelte.js';
  import { spendModel, money, moneyTenth, tokens, RANGES } from '../lib/spend.js';
  import { CONNECTORS } from '../lib/connect.js';
  import ConnectDialog from './ConnectDialog.svelte';
  import LoginDialog from './LoginDialog.svelte';


  let days = $state(14);
  let doc = $state.raw(/** @type {any} */ (null));
  let message = $state('');
  /** The hub desk's figures, on a desk that is not the hub: {host, ok, message}. */
  let hub = $state.raw(/** @type {any} */ (null));
  let loading = $state(true);

  let seq = 0;
  async function load() {
    const mine = ++seq;
    loading = true;
    try {
      const r = await get('spend', { days: String(days) });
      if (mine !== seq) return;
      doc = r.available ? r.spend : null;
      message = r.available ? (r.spend?.error ?? '') : r.message || 'Spend is unavailable';
      hub = r.hub ?? null;
    } catch (err) {
      if (mine === seq) message = err.message;
    } finally {
      if (mine === seq) loading = false;
    }
  }
  // Load on a range change and every minute. Not on the desk's stamp: it
  // moves with every desk event, and a reload that often never let a slow
  // load finish (the page said "Loading…" for good).
  $effect(() => {
    days;
    load();
  });
  $effect(() => {
    const poll = setInterval(() => document.visibilityState === 'visible' && load(), 60000);
    return () => clearInterval(poll);
  });

  // The optional keys (api/credentials): present or not, never a secret.
  // They live on the hub desk's machine (credsHost), whichever desk shows them.
  let creds = $state(/** @type {Record<string, any>} */ ({}));
  let credsNote = $state('');
  let credsHost = $state('');
  async function loadCreds() {
    try {
      const r = await get('credentials');
      creds = Object.fromEntries((r.available ? r.credentials ?? [] : []).map((c) => [c.name, c]));
      credsNote = r.available ? '' : r.message || '';
      credsHost = r.host || '';
    } catch (err) {
      credsNote = err.message;
    }
  }
  $effect(() => {
    loadCreds();
  });
  /** The Connect dialog open now: {name, mode}, or null. */
  let connecting = $state(/** @type {{name: string, mode: string} | null} */ (null));
  /** The seat whose CLI sign-in is open (LoginDialog), or null. */
  let signingIn = $state.raw(/** @type {any} */ (null));
  function connected(status) {
    if (status?.name) creds = { ...creds, [status.name]: status };
    load();
    loadCreds();
  }

  /** A date as the tiles show it: "Tue 1 Dec". */
  const day = (unix) => new Date(unix * 1000).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });

  const m = $derived(doc ? spendModel(doc) : null);
  const total = $derived(m ? m.days.reduce((s, d) => s + d.cost, 0) : 0);

  // Chart geometry: the plot's measured width, fixed height; one column per
  // day. The svg is width 100%, so the measure follows the pane and never
  // the svg itself (an svg sized from its own box held the page wide).
  let width = $state(640);
  const H = 220, PAD_L = 52, PAD_R = 8, PAD_T = 10, PAD_B = 26;

  /** Nice axis ticks for 0..max: about four steps of 1, 2 or 5 × 10^k. */
  function ticks(max) {
    if (!(max > 0)) return [0];
    const raw = max / 4, p = 10 ** Math.floor(Math.log10(raw));
    const step = [1, 2, 5, 10].map((f) => f * p).find((s) => s >= raw) ?? raw;
    const out = [];
    for (let v = 0; v <= max + step * 1e-9; v += step) out.push(v);
    if (out[out.length - 1] < max) out.push(out[out.length - 1] + step);
    return out;
  }

  /** The bars of one measure: per day, its segments bottom-up. */
  function chart(measure) {
    if (!m) return null;
    const series = m.series.filter((s) => s[measure] > 0);
    if (!series.length) return null;
    const max = Math.max(...m.days.map((d) => d[measure]));
    const axis = ticks(max);
    const top = axis[axis.length - 1] || 1;
    const plotW = Math.max(60, width - PAD_L - PAD_R), plotH = H - PAD_T - PAD_B;
    const slot = plotW / m.days.length;
    const barW = Math.max(3, Math.min(36, slot * 0.62));
    const y = (v) => PAD_T + plotH - (v / top) * plotH;
    const cols = m.days.map((d, i) => {
      let acc = 0;
      const segs = [];
      for (const s of series) {
        const v = d.by[s.key]?.[measure] ?? 0;
        if (v <= 0) continue;
        const y0 = y(acc), y1 = y(acc + v);
        segs.push({ s, v, y: y1, h: Math.max(0, y0 - y1) });
        acc += v;
      }
      return { d, i, x: PAD_L + slot * i + (slot - barW) / 2, cx: PAD_L + slot * i + slot / 2, slot, segs, total: acc };
    });
    // Label about six days along the axis, always the last (today).
    const every = Math.max(1, Math.ceil(m.days.length / 6));
    const labels = cols.filter((c) => (m.days.length - 1 - c.i) % every === 0);
    return { series, axis, y, cols, barW, labels, plotW, top };
  }
  const costChart = $derived(chart('cost'));
  const tokenChart = $derived(chart('tokens'));
  const charts = $derived([
    { key: 'cost', title: 'Cost per day', c: costChart },
    { key: 'tokens', title: 'Tokens per day', c: tokenChart },
  ]);

  let hover = $state(/** @type {{chart: string, i: number} | null} */ (null));
  /** @type {Record<string, (v: number, axis?: boolean) => string>} */
  const fmt = { cost: money, tokens };

  /** A rounded-top bar segment: 4px radius only on the top of the stack. */
  function segPath(x, y, w, h, round) {
    const r = round ? Math.min(4, w / 2, h) : 0;
    return `M${x},${y + h}V${y + r}${r ? `Q${x},${y} ${x + r},${y}` : ''}H${x + w - r}${r ? `Q${x + w},${y} ${x + w},${y + r}` : ''}V${y + h}Z`;
  }

  let showTable = $state(false);
</script>

<section class="spend-page">
  <div class="settings-bar">
    <button data-cmd="close" class="btn ghost small" onclick={() => go({ spend: false })}>← Back</button>
    <button data-cmd="codex-accounts" class="btn ghost small" title="The ChatGPT accounts Codex is signed in to on each machine, and rotation between them" onclick={() => openCodex('accounts')}>Codex accounts…</button>
  </div>
  <h1>Spend</h1>
  <p class="faint lede">What OpenCode's calls cost, per day and model, from OpenCode's own records on this machine, and each seat's credit, OpenAI's API included.</p>

  <div class="filters" role="group" aria-label="Range">
    {#each RANGES as r (r)}
      <button class="chip" class:on={days === r} aria-pressed={days === r} data-cmd={`spend-days-${r}`} onclick={() => (days = r)}>{r} days</button>
    {/each}
    {#if loading && doc?.days !== days}<span class="faint small">Loading…</span>{/if}
  </div>

  {#if message}<div class="banner">{message}</div>{/if}
  {#if hub?.message}<div class="notice" role="status">{hub.message}</div>{/if}

  {#if m}
    <div class="tiles">
      {#each m.seats as seat (seat.id)}
        <div class="tile">
          <div class="tile-label">{seat.label}{#if seat.from}<span class="from" title={`Balance and quota as ${seat.from} reads them`}>from {seat.from}</span>{/if}</div>
          {#if seat.credit}
            <!-- The credit left and the spend only: the total ever bought says
                 nothing about what is left, so no "of $N" and no meter. -->
            <div class="hero" class:blocked={seat.credit.remaining <= 0}>{moneyTenth(seat.credit.remaining)}</div>
            <div class="faint small">credit left</div>
            {#if seat.credit.spent_today != null}
              <div class="spent">
                <span><b>{moneyTenth(seat.credit.spent_today)}</b> today</span>
                <span><b>{moneyTenth(seat.credit.spent_week)}</b> this week</span>
                <span><b>{moneyTenth(seat.credit.spent_month)}</b> this month</span>
              </div>
              <div class="faint small">Account-wide, UTC days.</div>
            {/if}
            {#if seat.balance && !seat.balance.exact}
              <div class="faint small">Counted from the {money(seat.balance.entered)} you entered on {day(seat.balance.at)}. Enter it again after a top-up.</div>
            {/if}
          {:else if seat.name === 'openai-api'}
            <!-- No credit to show: no key yet, no balance entered, or a refusal
                 (the notice below says which). -->
            <div class="hero verdict">{(seat.credentials ?? []).includes('openai-balance') ? 'Balance unknown' : seat.notice ? 'No reading' : 'Not connected'}</div>
          {:else if seat.quota}
            {@const left = Math.max(0, 100 - seat.quota.used_percent)}
            <div class="hero" class:blocked={seat.verdict === 'blocked'}>{Math.floor(left)}% left</div>
            <div class="faint small">{seat.quota.text || `${seat.quota.label}${seat.quota.resets_at ? `; renews ${day(seat.quota.resets_at)}` : ''}`}</div>
            <div class="meter" role="meter" aria-valuemin="0" aria-valuemax="100" aria-valuenow={left} aria-label={`${seat.label}: quota left`}>
              <span class:low={left < 15} style:width={`${left}%`}></span>
            </div>
            <div class="faint small">{seat.tokens ? `${tokens(seat.tokens)} tokens in ${days} days` : `no calls in ${days} days`}</div>
          {:else}
            <div class="hero verdict {seat.verdict}">{seat.verdict === 'usable' ? 'Usable' : seat.verdict === 'blocked' ? 'Out of quota' : 'Unknown'}</div>
            <div class="faint small">{seat.tokens ? `${tokens(seat.tokens)} tokens in ${days} days` : `no calls in ${days} days`}</div>
          {/if}
          {#if seat.notice && !seat.quota && !seat.credit}<div class="seat-notice small">{seat.notice}</div>{/if}
          {#if seat.login === 'alibaba-cli'}
            <!-- The plan's own usage needs Alibaba's CLI signed in (on the
                 hub when the seat is read there); an AccessKey reads only
                 Team Edition seats, so it steps back. -->
            <div class="connect">
              <span class="faint small">Alibaba's CLI is signed out{seat.login_host ? ` on ${seat.login_host}` : ''}, so the plan's usage is unknown.</span>
              <button class="btn small primary" data-cmd="sign-in-alibaba" onclick={() => (signingIn = seat)}>Sign in</button>
            </div>
          {/if}
          {#each (seat.credentials ?? []).filter((n) => CONNECTORS[n]) as name (name)}
            {@const c = CONNECTORS[name]}
            {@const st = creds[name]}
            <div class="connect">
              {#if c.setting}
                <button class="btn small fits" class:primary={!st?.present} class:ghost={st?.present} data-cmd={c.cmd}
                  onclick={() => (connecting = { name, mode: 'connect' })}>{st?.present ? 'Update the balance' : 'Enter the balance'}</button>
              {:else if st?.present}
                <span class="faint small">{c.short}: connected{credsHost ? ` on ${credsHost}` : ''} <span class="mono">{st.last4}</span>{st.source === 'env' ? ' (environment)' : ''}</span>
                {#if st.source !== 'env'}
                  <span class="connect-acts">
                    <button class="btn ghost small" data-cmd={c.cmd} onclick={() => (connecting = { name, mode: 'connect' })}>Replace</button>
                    <button class="btn ghost small" data-keys="none" onclick={() => (connecting = { name, mode: 'remove' })}>Remove</button>
                  </span>
                {/if}
              {:else if st || !credsNote}
                {@const teamOnly = name === 'alibaba-accesskey' && (seat.login || seat.quota)}
                <!-- Once the CLI reads the plan (or can), a key adds only a
                     Team Edition seat's exact Credits. -->
                <button class="btn small fits" class:ghost={teamOnly} data-cmd={c.cmd} onclick={() => (connecting = { name, mode: 'connect' })}>{teamOnly ? 'Team Edition? Connect an AccessKey' : `Connect ${c.short}`}</button>
              {:else}
                <span class="faint small">{credsNote}</span>
              {/if}
            </div>
          {/each}
        </div>
      {/each}
      <div class="tile">
        <div class="tile-label">Through OpenCode, {days} days</div>
        <div class="hero">{moneyTenth(total)}</div>
        <div class="faint small">{tokens(m.days.reduce((s, d) => s + d.tokens, 0))} tokens in {m.days.reduce((s, d) => s + d.calls, 0)} calls</div>
      </div>
    </div>

    {#each charts as { key, title, c } (key)}
      <figure class="chart">
        <figcaption>
          <span class="chart-title">{title}</span>
          {#if key === 'tokens'}<span class="faint small">input, cache and output; flat-rate plans show here</span>{/if}
        </figcaption>
        {#if m.sources.length}
          <ul class="sources faint small" aria-label="Sources">
            {#each m.sources.filter((s) => key === 'tokens' || s.wide || m.series.some((x) => x.cost > 0 && x.key.startsWith(s.provider + '/'))) as s (s.provider)}
              <li>{s.text}</li>
            {/each}
          </ul>
        {/if}
        {#if c}
          <ul class="legend">
            {#each c.series as s (s.key)}
              <li><span class="swatch" style:background={`var(--series-${s.slot})`}></span>{s.label}</li>
            {/each}
          </ul>
          <div class="plot" bind:clientWidth={width}>
            <svg width="100%" height={H} role="img" aria-label={`${title}, stacked by model`}>
              {#each c.axis as t (t)}
                <line class="grid" x1={PAD_L} x2={width - PAD_R} y1={c.y(t)} y2={c.y(t)} />
                <text class="tick" x={PAD_L - 6} y={c.y(t) + 4} text-anchor="end">{fmt[key](t, true)}</text>
              {/each}
              {#each c.cols as col (col.i)}
                <g class:dim={hover && hover.chart === key && hover.i !== col.i}>
                  {#each col.segs as seg, j (seg.s.key)}
                    <path d={segPath(col.x, seg.y, c.barW, seg.h, j === col.segs.length - 1)} style:fill={`var(--series-${seg.s.slot})`}
                      class="seg" />
                  {/each}
                </g>
                <!-- The hit target is the whole day column, wider than the bar. -->
                <rect class="hit" x={col.cx - col.slot / 2} y={PAD_T} width={col.slot} height={H - PAD_T - PAD_B}
                  role="presentation"
                  onpointerenter={() => (hover = { chart: key, i: col.i })}
                  onpointerleave={() => (hover = null)}
                  onclick={() => (hover = hover?.chart === key && hover.i === col.i ? null : { chart: key, i: col.i })} />
              {/each}
              {#each c.labels as col (col.i)}
                <text class="tick" x={col.cx} y={H - 8} text-anchor="middle">{col.d.short}</text>
              {/each}
            </svg>
            {#if hover?.chart === key}
              {@const col = c.cols[hover.i]}
              <div class="tip" style:left={`${Math.min(Math.max(col.cx, 90), width - 90)}px`}>
                <div class="tip-head">{col.d.long} · <b>{fmt[key](col.total)}</b></div>
                {#each [...col.segs].reverse() as seg (seg.s.key)}
                  <div class="tip-row"><span class="swatch" style:background={`var(--series-${seg.s.slot})`}></span>
                    <span class="tip-name">{seg.s.label}</span><b>{fmt[key](seg.v)}</b></div>
                {:else}
                  <div class="faint">nothing that day</div>
                {/each}
              </div>
            {/if}
          </div>
        {:else}
          <p class="faint">No {key === 'cost' ? 'paid calls' : 'calls'} in these {days} days.</p>
        {/if}
      </figure>
    {/each}

    <details class="table-view" ontoggle={(e) => (showTable = e.currentTarget.open)}>
      <summary data-cmd="spend-table">Table</summary>
      {#if showTable}
        <div class="table-scroll">
          <table>
            <thead><tr><th>Day</th><th>Seat</th><th>Model</th><th class="num">Calls</th><th class="num">Cost</th><th class="num">Tokens</th></tr></thead>
            <tbody>
              {#each m.rows as r (r.date + r.provider + r.model)}
                <tr><td>{r.date}</td><td>{r.seat}</td><td>{r.model}</td><td class="num">{r.calls}</td><td class="num">{money(r.cost)}</td><td class="num">{tokens(r.tokens)}</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </details>
    <p class="faint small foot">
      {doc.timezone} days since {doc.since}, except where a source above says UTC.
      {#if m.sources.some((s) => s.wide)}OpenRouter's bars cover the whole account.{:else}Calls made outside OpenCode are not in the charts; the credit and "spent" figures above are the whole account's. An OpenRouter management key (Connect, on its tile) would cover the whole account.{/if}
    </p>
  {/if}
</section>

{#if signingIn}
  <LoginDialog agent={{ provider: 'alibaba-cli', host: signingIn.login_host ?? '' }} remote={!!signingIn.login_host} resumable={false}
    title="Sign in Alibaba's CLI"
    lead={`A Token Plan's usage (the share used, and when it renews) shows only to a console login. This signs in Alibaba's CLI (bl) on ${signingIn.login_host || 'this Mac'} with your Alibaba Cloud account; agent-quotas reads the plan through it, and bl renews the session itself.`}
    onclose={() => { signingIn = null; load(); }} />
{/if}
{#if connecting && CONNECTORS[connecting.name]}
  <ConnectDialog connector={CONNECTORS[connecting.name]} status={creds[connecting.name] ?? null} mode={connecting.mode} host={credsHost}
    onclose={() => (connecting = null)} onchange={connected} />
{/if}

<style>
  .spend-page {
    /* Categorical slots in fixed order (dataviz reference palette, validated
       against this page's panel surface in both modes). */
    --series-1: #257de0; --series-2: #f47230; --series-3: #00b894; --series-4: #f2a600;
    --series-5: #ee7fac; --series-6: #008a17; --series-7: #6a4ce2; --series-8: #8a8a96;
    padding: 12px 16px 40px;
    max-width: 960px;
    min-width: 0;
    box-sizing: border-box;
  }
  @media (prefers-color-scheme: dark) {
    .spend-page {
      --series-1: #338ced; --series-2: #e76624; --series-3: #00a888; --series-4: #d28e05;
      --series-5: #e24d8b; --series-6: #0aac23; --series-7: #9887ef; --series-8: #70707c;
    }
  }
  h1 { margin: 4px 0 2px; font-size: 22px; }
  .lede { margin: 0 0 12px; }
  .small { font-size: 12px; }
  .filters { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; margin-bottom: 14px; }
  .chip {
    font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 999px; cursor: pointer;
    border: 1px solid var(--line-strong); background: var(--panel); color: var(--muted);
  }
  .chip.on { background: var(--text); color: var(--panel); border-color: var(--text); }
  .banner { padding: 8px 12px; border-radius: 8px; background: var(--blocked-soft); color: var(--blocked); margin-bottom: 12px; }
  .tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr)); gap: 10px; margin-bottom: 16px; }
  .tile { min-width: 0; background: var(--panel); border: 1px solid var(--line); border-radius: var(--radius); padding: 12px 14px; }
  .notice { padding: 8px 12px; border-radius: 8px; background: var(--sunken); color: var(--muted); margin-bottom: 12px; font-size: 13px; }
  .from { margin-left: 8px; font-weight: 500; text-transform: none; letter-spacing: 0; color: var(--muted); }
  .tile-label { font-size: 12px; color: var(--muted); font-weight: 600; text-transform: uppercase; letter-spacing: 0.03em; }
  .hero { font-size: 30px; font-weight: 700; letter-spacing: -0.01em; font-variant-numeric: tabular-nums; margin: 2px 0; }
  .hero.verdict { font-size: 22px; }
  .hero.usable { color: var(--ok); }
  .hero.blocked { color: var(--blocked); }
  .seat-notice { margin-top: 6px; color: var(--muted); line-height: 1.4; overflow-wrap: anywhere; }
  .meter { height: 6px; border-radius: 3px; background: var(--sunken); margin: 8px 0; overflow: hidden; }
  .meter span { display: block; height: 100%; background: var(--ok); border-radius: 3px; }
  .meter span.low { background: var(--blocked); }
  .connect { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; margin-top: 10px; padding-top: 8px; border-top: 1px solid var(--line); }
  .connect-acts { display: flex; gap: 4px; margin-left: auto; }
  /* A long label wraps inside a narrow tile instead of running out of it. */
  .connect .fits { height: auto; min-height: 32px; max-width: 100%; padding-block: 6px; white-space: normal; text-align: left; line-height: 1.3; }
  .mono { font-family: var(--mono); }
  .spent { display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 13px; color: var(--muted); }
  .spent b { color: var(--text); font-variant-numeric: tabular-nums; }
  .chart { min-width: 0; margin: 0 0 18px; background: var(--panel); border: 1px solid var(--line); border-radius: var(--radius); padding: 12px 12px 6px; }
  figcaption { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; margin-bottom: 6px; }
  .chart-title { font-weight: 650; }
  .legend { display: flex; flex-wrap: wrap; gap: 4px 14px; list-style: none; margin: 0 0 6px; padding: 0; font-size: 12px; color: var(--text); }
  .legend li { display: flex; align-items: center; gap: 6px; min-width: 0; overflow-wrap: anywhere; }
  .swatch { width: 10px; height: 10px; border-radius: 3px; display: inline-block; flex: none; }
  .plot { position: relative; min-width: 0; }
  svg { display: block; overflow: visible; }
  .grid { stroke: var(--line); stroke-width: 1; }
  .tick { fill: var(--muted); font-size: 11px; font-variant-numeric: tabular-nums; }
  /* 2px surface gap between stacked segments. */
  .seg { stroke: var(--panel); stroke-width: 2px; paint-order: stroke; transition: opacity 0.12s; }
  .dim { opacity: 0.35; }
  .hit { fill: transparent; cursor: pointer; }
  .tip {
    position: absolute; top: 4px; transform: translateX(-50%); pointer-events: none; z-index: 2;
    min-width: 170px; max-width: 260px; padding: 8px 10px; border-radius: 8px; font-size: 12px;
    background: var(--panel); color: var(--text); border: 1px solid var(--line-strong); box-shadow: var(--shadow);
  }
  .tip-head { margin-bottom: 4px; color: var(--muted); }
  .tip-head b { color: var(--text); }
  .tip-row { display: flex; align-items: center; gap: 6px; }
  .tip-name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tip-row b { font-variant-numeric: tabular-nums; }
  .table-view summary { cursor: pointer; color: var(--muted); margin: 4px 0 8px; }
  .table-scroll { overflow-x: auto; }
  table { border-collapse: collapse; width: 100%; font-size: 13px; }
  th, td { text-align: left; padding: 4px 8px; border-bottom: 1px solid var(--line); white-space: nowrap; }
  th { color: var(--muted); font-weight: 600; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .foot { margin-top: 12px; }
  .sources { list-style: none; margin: 0 0 6px; padding: 0; }
  @media (max-width: 600px) {
    .spend-page { padding: 10px 10px 32px; }
    .hero { font-size: 26px; }
    .tiles { grid-template-columns: 1fr; }
  }
</style>
