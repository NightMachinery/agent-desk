// Files attached to a text box other than the message box (which has its
// own, with drafts): pasted into it, dropped on it, or picked with its clip
// button (AttachChips). Each uploads at once; `refs` is what a request sends
// as `media`. An image keeps a local preview (blob) until the desk's own
// copy (view) is known.
import { upload } from './api.js';

export const MAX_FILES = 8;

export class Uploads {
  files = $state(/** @type {any[]} */ ([]));
  #seq = 0;

  get uploading() {
    return this.files.some((f) => f.status === 'uploading');
  }
  get refs() {
    return this.files.filter((f) => f.status === 'ready').map((f) => $state.snapshot(f.ref));
  }
  get full() {
    return this.files.length >= MAX_FILES;
  }

  /** @param {File[]} list */
  async add(list) {
    for (const f of list) {
      const key = ++this.#seq;
      if (this.full) {
        this.files.push({ key, name: f.name, status: 'error', error: `at most ${MAX_FILES} files` });
        break;
      }
      const blob = f.type?.startsWith('image/') ? URL.createObjectURL(f) : '';
      this.files.push({ key, name: f.name || 'pasted-file', status: 'uploading', blob });
      try {
        const res = await upload(f);
        const x = this.files.find((y) => y.key === key);
        const view = res.view?.kind === 'image' && res.view.url ? './' + res.view.url : '';
        if (x) Object.assign(x, { status: 'ready', ref: res.ref, name: res.ref.name, view });
      } catch (err) {
        const x = this.files.find((y) => y.key === key);
        if (x) Object.assign(x, { status: 'error', error: err?.message || String(err) });
      }
    }
  }

  remove(key) {
    const i = this.files.findIndex((f) => f.key === key);
    if (i < 0) return;
    if (this.files[i].blob) URL.revokeObjectURL(this.files[i].blob);
    this.files.splice(i, 1);
  }

  clear() {
    for (const f of this.files) if (f.blob) URL.revokeObjectURL(f.blob);
    this.files = [];
  }

  /** A paste handler: files pasted are attached, text pastes as usual. */
  paste = (/** @type {ClipboardEvent} */ e) => {
    const list = [...(e.clipboardData?.files ?? [])];
    if (!list.length) return false;
    e.preventDefault();
    void this.add(list);
    return true;
  };

  /** A drop handler: files dropped on the box are attached. */
  drop = (/** @type {DragEvent} */ e) => {
    const list = [...(e.dataTransfer?.files ?? [])];
    if (!list.length) return;
    e.preventDefault();
    void this.add(list);
  };
}

