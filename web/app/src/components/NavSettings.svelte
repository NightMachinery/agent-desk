<script>
  // Auto-navigation's criteria, kinds and age (lib/moveon.js), inside
  // Settings' Auto-navigation card. Shared by every device.
  import OrderCards from './OrderCards.svelte';
  import { ui, setNav } from '../lib/ui.svelte.js';
  import { navCriteria, navCriterionNames, navKinds, navKindNames } from '../lib/moveon.js';

  const criterionAbout = {
    views: 'Opened least first, on any device',
    kind: 'As ordered below',
    near: 'Same node, run, project first',
    age: 'Newest or oldest, below',
  };
  const criterionTone = { views: 'var(--accent)', kind: 'var(--accent)', near: 'var(--accent)', age: 'var(--accent)' };
  // Age always breaks the remaining ties; the others can be turned off.
  const canOff = (c) => c !== 'age';
  const criterionTip = {
    views: 'Use fewer views first',
    kind: 'Use the kind order',
    near: 'Use nearness to the item just left',
  };

  const about = {
    blocked: 'The agent waits for your answer',
    default: 'The agent goes on with its default if you do not answer',
    deliverable: 'Deployments and packages to try',
    response: "Agents' answers to your messages",
    notice: 'Notices, reports and slots (New)',
  };
  const tone = {
    blocked: 'var(--blocked)',
    default: 'var(--default)',
    deliverable: 'var(--deliverable)',
    response: 'var(--response)',
    notice: 'var(--notice)',
  };
</script>

<OrderCards
  value={ui.nav.order}
  defaults={navCriteria}
  names={navCriterionNames}
  about={criterionAbout}
  tone={criterionTone}
  onsave={(order) => setNav({ order: order ?? navCriteria })}
  cmd="nav-criteria"
  resetCmd="nav-criteria-reset"
  foot="The first criterion decides; the next ones break its ties."
  off={(c) => canOff(c) && !ui.nav[c]}
>
  {#snippet extra(c)}
    {#if canOff(c)}
      <label class="on" title={criterionTip[c]}>
        <input type="checkbox" data-cmd={`nav-${c}`} aria-label={criterionTip[c]} checked={ui.nav[c]} onchange={(e) => setNav({ [c]: e.currentTarget.checked })} />
      </label>
    {/if}
  {/snippet}
</OrderCards>
<div class="sub">Kind order</div>
<OrderCards
  value={ui.nav.kinds}
  defaults={navKinds}
  names={navKindNames}
  {about}
  {tone}
  onsave={(kinds) => setNav({ kinds: kinds ?? navKinds })}
  cmd="nav-order"
  resetCmd="nav-order-reset"
  foot="Drag a card by its handle, or use the arrows."
/>
<label class="age">
  <span>Age</span>
  <select class="input" data-cmd="nav-age" value={ui.nav.age} onchange={(e) => setNav({ age: e.currentTarget.value === 'old' ? 'old' : 'new' })}>
    <option value="new">Newest first</option>
    <option value="old">Oldest first</option>
  </select>
</label>

<style>
  .age {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }
  .age select {
    width: auto;
  }
  .sub {
    margin-top: 6px;
    font-size: 13px;
    font-weight: 600;
  }
  .on {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    cursor: pointer;
  }
</style>
