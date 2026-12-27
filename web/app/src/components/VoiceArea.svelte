<script>
  // A multi-line text box with voice input, as the message box has
  // (Composer): Record voice puts a token at the caret that becomes the
  // transcript ("speech-to-text" block) once it is ready, and Recordings
  // inserts an earlier one. The token is part of the text, so a box whose
  // text is a draft keeps it, and the transcript lands when the draft is
  // opened again. pending (bindable) says the text still waits on a
  // recording: its form should not send it yet (WAIT_VOICE). It has no
  // fallback, so it may be bound to an array slot not filled yet (Choices).
  // node: where the recordings go ('' for none: the desk's own node).
  // inline puts the buttons beside the box, as icons; el (bindable) is the
  // textarea. Other props go to the textarea. "@@" in it inserts an agent's
  // id (AgentMention).
  import { onDestroy, untrack } from 'svelte';
  import { VoiceBox } from '../lib/voicebox.svelte.js';
  import AgentMention from './AgentMention.svelte';
  import VoiceButtons from './VoiceButtons.svelte';
  import VoiceNotes from './VoiceNotes.svelte';

  let { value = $bindable(''), node = '', pending = $bindable(), el = $bindable(), disabled = false, inline = false, onpaste = null, ...rest } = $props();

  const voice = new VoiceBox({ get: () => value, set: (v) => (value = v), el: () => el, node: () => node });
  // A draft loaded into the box may hold tokens of recordings still running.
  $effect(() => {
    void value;
    untrack(() => voice.adopt());
  });
  $effect(() => voice.watch());
  $effect(() => {
    pending = voice.pending(value);
  });
  onDestroy(() => voice.destroy());

  function paste(e) {
    onpaste?.(e);
    if (!e.defaultPrevented) voice.paste(e);
  }
</script>

<div class="voice-area" class:inline data-scope>
  <div class="row">
    <textarea bind:this={el} bind:value {disabled} {...rest} onbeforeinput={voice.beforeinput} oncut={voice.oncut} onpaste={paste}></textarea>
    <AgentMention {el} {node} />
    {#if inline}<span class="btns"><VoiceButtons {voice} {node} why={[[disabled, 'Not now']]} what="your words here" /></span>{/if}
  </div>
  <VoiceNotes {voice} text={value} />
  {#if !inline}<div class="btns"><VoiceButtons {voice} {node} why={[[disabled, 'Not now']]} what="your words here" /></div>{/if}
</div>

<style>
  .voice-area {
    display: flex;
    flex-direction: column;
    gap: 4px;
    container-type: inline-size;
  }
  .row {
    display: flex;
    gap: 4px;
    align-items: flex-start;
  }
  .row > textarea {
    flex: 1;
    min-width: 0;
    width: 100%;
    box-sizing: border-box;
  }
  .btns {
    display: flex;
    gap: 4px;
    flex-wrap: wrap;
  }
  .inline .btns :global(.lbl) {
    display: none;
  }
</style>
