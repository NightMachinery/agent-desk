// The voice side of a text box, shared by the message box (Composer) and
// every other multi-line box (VoiceArea): the microphone, the token a
// recording leaves in the text while it runs, the transcript block that
// replaces it, the Recordings sheet's insert and forget, and keeping the
// tokens whole while the text around them is edited.
//
// The box owns its text; io reads and writes it: io.get() the text,
// io.set(text) replaces it, io.el() the textarea, io.node() where the
// recording goes ('' for no destination, see voiceNoNode on the server).
import { tick } from 'svelte';
import { get } from './api.js';
import { loadDraft, saveDraft } from './drafts.js';
import { captureVoice, placeBlock, transcriptBlock, voiceToken, voiceTokens } from './voice.js';
import { sortVoice } from './voicetext.js';

export class VoiceBox {
  capture = $state.raw(null);
  busy = $state(false); // the recorder is starting or stopping
  error = $state('');
  bin = $state(false); // the Recordings sheet is open
  /** The recordings this text has taken: {id, block?}; block once its
   * transcript is in the text. */
  entries = $state([]);
  status = $state({}); // id -> the recording's last known state
  /** Persists entries under 'voice:' + key when set (the message box). */
  key = null;
  gen = 0; // bumped when the box starts on other text: late updates are dropped
  closed = false;

  constructor(io) {
    this.io = io;
  }

  get has() {
    return this.entries.length > 0;
  }

  /** The states of the recordings whose tokens are in text. */
  preview(text) {
    return [...new Set(voiceTokens(text).map(({ id }) => id))].map((id) => this.status[id]).filter(Boolean);
  }

  /** Whether text still waits on a recording: a token in it, or the
   * microphone on. */
  pending(text) {
    return !!this.capture || voiceTokens(text).length > 0;
  }

  remember(entries) {
    this.entries = entries;
    if (this.key) saveDraft('voice:' + this.key, entries, !entries.length);
  }

  /** Starts on other text (another draft): stops the microphone and
   * forgets the old box's recordings; key, when given, loads its own. */
  open(key = null) {
    this.gen++;
    void this.capture?.stop();
    this.capture = null;
    this.status = {};
    this.error = '';
    this.key = key;
    this.entries = key ? (loadDraft('voice:' + key) ?? []) : [];
  }

  /** Takes on the tokens in the text that it does not know yet (a draft
   * loaded or picked up from another device), so their transcripts land. */
  adopt() {
    for (const { id } of voiceTokens(this.io.get())) {
      if (!this.entries.some((item) => item.id === id)) this.entries.push({ id });
    }
  }

  /** Replaces text[start:end] with value, keeping the caret where it was
   * relative to the text around it. */
  change(start, end, value) {
    const el = this.io.el();
    const from = el?.selectionStart ?? 0;
    const to = el?.selectionEnd ?? from;
    const text = this.io.get();
    const updated = text.slice(0, start) + value + text.slice(end);
    this.io.set(updated);
    const move = (position) => (position <= start ? position : position >= end ? position + value.length - (end - start) : start + value.length);
    if (el && el === document.activeElement) {
      const nextStart = move(from);
      const nextEnd = move(to);
      void tick().then(() => {
        if (this.io.get() === updated && el === document.activeElement) el.setSelectionRange(nextStart, nextEnd);
      });
    }
  }

  update(rec, gen) {
    if (this.closed || gen !== this.gen || !this.entries.some((item) => item.id === rec.id)) return;
    this.status[rec.id] = rec;
    const tokens = voiceTokens(this.io.get()).filter((token) => token.id === rec.id).reverse();
    if (rec.status === 'ready') {
      const block = transcriptBlock(rec.text);
      for (const token of tokens) this.change(token.start, token.end, placeBlock(this.io.get(), token.start, token.end, block));
      if (tokens.length) this.remember(this.entries.map((item) => (item.id === rec.id ? { id: rec.id, block } : item)));
    } else {
      const marker = voiceToken(rec);
      for (const token of tokens) if (token.token !== marker) this.change(token.start, token.end, marker);
    }
  }

  /** Follows the recordings still being transcribed until they are ready.
   * Call inside an $effect; it returns the effect's cleanup. */
  watch() {
    const gen = this.gen;
    const ids = this.entries.filter(({ block }) => !block).map(({ id }) => id);
    if (!ids.length) return;
    let stopped = false;
    let timer;
    const refresh = async () => {
      await Promise.allSettled(ids.map(async (id) => {
        try {
          const state = await get(`recordings/${id}`);
          if (!stopped) this.update(state, gen);
        } catch (err) {
          if (!stopped && err.message === 'Recording is unavailable') {
            this.status[id] = { id, status: 'failed', error: err.message };
          }
        }
      }));
      if (!stopped) timer = setTimeout(refresh, 750);
    };
    void refresh();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }

  /** Starts recording at the caret, or stops the recording. */
  async toggle() {
    if (this.capture) {
      const current = this.capture;
      this.busy = true;
      await current.stop();
      if (this.capture === current) this.capture = null;
      this.busy = false;
      return;
    }
    const gen = this.gen;
    const original = this.io.get();
    const start = this.io.el()?.selectionEnd ?? original.length;
    this.busy = true;
    this.error = '';
    try {
      const current = await captureVoice(this.io.node(), (rec) => this.update(rec, gen), (err) => {
        if (gen === this.gen && !this.closed) this.error = err.message;
      });
      if (this.closed || gen !== this.gen) {
        void current.stop();
        return;
      }
      this.capture = current;
      void current.ended.then(() => {
        if (this.capture === current) this.capture = null;
      });
      const rec = current.rec;
      this.remember([...this.entries, { id: rec.id }]);
      this.status[rec.id] = rec;
      const text = this.io.get();
      if (original === text) this.change(start, start, voiceToken(rec));
      else this.io.set(text + (text ? ' ' : '') + voiceToken(rec));
    } catch (err) {
      if (gen === this.gen && !this.closed) this.error = err.message;
    } finally {
      this.busy = false;
    }
  }

  /** Puts a recording's transcript at the caret (the Recordings sheet). */
  insert(rec) {
    const block = transcriptBlock(rec.text);
    const text = this.io.get();
    const el = this.io.el();
    const start = el?.selectionStart ?? text.length;
    const end = el?.selectionEnd ?? start;
    this.bin = false;
    // Its words can be there already, in a draft from another device: the
    // recording is still linked to the message.
    if (!text.includes(block)) this.change(start, end, placeBlock(text, start, end, block));
    this.remember([...this.entries.filter((item) => item.id !== rec.id), { id: rec.id, block }]);
  }

  /** A recording deleted under Recordings leaves no token behind. */
  forget(rec) {
    for (const token of voiceTokens(this.io.get()).filter((t) => t.id === rec.id).reverse()) {
      const space = this.io.get()[token.end] === ' ' ? 1 : 0;
      this.change(token.start, token.end + space, '');
    }
    this.remember(this.entries.filter((item) => item.id !== rec.id));
    delete this.status[rec.id];
  }

  /** The recordings to send with value, and the ones to ask about (see
   * sortVoice). */
  sort(value) {
    const status = Object.fromEntries(Object.entries(this.status).map(([id, rec]) => [id, rec.status]));
    return sortVoice(value, this.entries, status);
  }

  /** Puts back the recordings sort asked about, at the end of the text;
   * false if one is gone. */
  async restore(removed) {
    const gen = this.gen;
    const entries = await Promise.allSettled(removed.map(({ id }) => get(`recordings/${id}`)));
    if (this.closed || gen !== this.gen) return false;
    for (const entry of entries) {
      if (entry.status !== 'fulfilled') {
        this.error = 'A removed recording is no longer available.';
        continue;
      }
      const rec = entry.value;
      const text = this.io.get();
      if (rec.status === 'ready') {
        const block = transcriptBlock(rec.text);
        this.io.set(text + placeBlock(text, text.length, text.length, block));
        this.remember(this.entries.map((item) => (item.id === rec.id ? { id: rec.id, block } : item)));
      } else {
        this.io.set(text + (text ? '\n\n' : '') + voiceToken(rec));
        this.status[rec.id] = rec;
      }
    }
    return entries.every((entry) => entry.status === 'fulfilled');
  }

  // A token is edited as one piece: deleting into it deletes it whole, and
  // typing inside it types after it.
  #expand(start, end) {
    const intersect = voiceTokens(this.io.get()).filter((token) => token.start < end && start < token.end);
    if (intersect.length) {
      start = Math.min(start, intersect[0].start);
      end = Math.max(end, intersect.at(-1).end);
    }
    return [start, end];
  }

  beforeinput = (e) => {
    const el = e.currentTarget;
    const from = el.selectionStart;
    const to = el.selectionEnd;
    if (e.inputType.startsWith('delete') && e.inputType !== 'deleteByCut') {
      const [start, end] = this.#expand(
        from === to && e.inputType.endsWith('Backward') ? from - 1 : from,
        from === to && e.inputType.endsWith('Forward') ? to + 1 : to,
      );
      if ((start < from || end > to) && voiceTokens(this.io.get()).some((token) => token.start < end && start < token.end)) {
        e.preventDefault();
        this.change(start, end, '');
        void tick().then(() => el.setSelectionRange(start, start));
      }
    } else if (e.inputType.startsWith('insert')) {
      const [start, end] = this.#expand(from, to);
      if (start !== from || end !== to) {
        el.setSelectionRange(end, end);
        if (e.cancelable && e.data != null) {
          e.preventDefault();
          this.change(end, end, e.data);
          void tick().then(() => el.setSelectionRange(end + e.data.length, end + e.data.length));
        }
      }
    }
  };

  oncut = (e) => {
    const el = e.currentTarget;
    if (el.selectionStart !== el.selectionEnd) el.setSelectionRange(...this.#expand(el.selectionStart, el.selectionEnd));
  };

  /** Pasted text lands after a token it would have split. */
  paste(e) {
    const el = e.currentTarget;
    const [start, end] = this.#expand(el.selectionStart, el.selectionEnd);
    if (start !== el.selectionStart || end !== el.selectionEnd) el.setSelectionRange(end, end);
  }

  destroy() {
    this.closed = true;
    void this.capture?.stop();
  }
}
