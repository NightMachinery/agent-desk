<script>
  // A text box's voice buttons (lib/voicebox.svelte.js): Record voice, which
  // starts or stops the microphone (voice-toggle, M-'), and Recordings, which
  // opens the sheet to insert an earlier recording's transcript
  // (voice-recordings). why: more [condition, reason] pairs that disable the
  // microphone (lib/why.js). node: where the recordings go, and whose the
  // sheet lists ('' for every node).
  import LazyPanel from './LazyPanel.svelte';
  import Icon from './Icon.svelte';
  import Sheet from './Sheet.svelte';
  import { tip } from '../lib/shortcuts.js';
  import { off } from '../lib/why.js';

  let { voice, node = '', why = [], what = 'a voice message' } = $props();
</script>

<button type="button" data-cmd="voice-toggle" class="btn ghost small voice" class:recording={!!voice.capture} aria-label={voice.capture ? 'Stop recording' : 'Record voice'}
  {...off(tip(voice.capture ? 'Stop recording' : `Record ${what}`, 'voice-toggle'), ...why, [voice.busy, 'Wait: the recorder is starting or stopping'])} onclick={() => voice.toggle()}>
  <Icon name={voice.capture ? 'stop' : 'mic'} size={14} /><span class="lbl">{voice.capture ? 'Stop recording' : 'Record voice'}</span>
</button>
<button type="button" data-cmd="voice-recordings" class="btn ghost small voice" aria-label="Recordings" title={tip("Your recordings: insert one's transcript here", 'voice-recordings')} onclick={() => (voice.bin = true)}>
  <Icon name="tape" size={14} /><span class="lbl">Recordings</span>
</button>

<Sheet bind:open={voice.bin} title="Recordings">
  {#if voice.bin}<LazyPanel view={import('./Recordings.svelte')} {node} insert={(rec) => voice.insert(rec)} forget={(rec) => voice.forget(rec)} />{/if}
</Sheet>

<style>
  .voice {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--muted);
  }
  .voice.recording {
    color: var(--blocked);
  }
  /* A narrow box shows them as icons (their tooltips name them). */
  @container (max-width: 640px) {
    .lbl {
      display: none;
    }
    .voice {
      padding: 0 8px;
    }
  }
</style>
