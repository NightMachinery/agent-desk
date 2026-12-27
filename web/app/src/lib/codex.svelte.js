// The Codex page (components/Codex.svelte): the accounts on every machine,
// what stays free of each, the programs on another machine, and the shared
// settings. Opened by the commands codex-accounts and codex-gate and by the
// buttons that name them.
import { go } from './route.svelte.js';

/** @param {'top' | 'accounts' | 'free' | 'gate' | 'settings'} part what to show first */
export function openCodex(part = 'top') {
  go({ item: '', codex: true });
  showCodexPart(part);
}

// The page and what it reads arrive in pieces, each pushing the rest down,
// so the part is held in place until the page has settled or the user moves.
export function showCodexPart(part) {
  const until = Date.now() + 4000;
  let last = NaN;
  let still = 0;
  const stop = new AbortController();
  for (const type of ['wheel', 'touchstart', 'keydown', 'pointerdown'])
    window.addEventListener(type, () => stop.abort(), { capture: true, passive: true, signal: stop.signal });
  const step = () => {
    if (stop.signal.aborted) return;
    const el = document.getElementById(`codex-${part}`);
    if (el) {
      el.scrollIntoView({ block: 'start' });
      const height = document.querySelector('.codex-page')?.scrollHeight ?? 0;
      still = height === last ? still + 1 : 0;
      last = height;
    }
    if (Date.now() < until && still < 12) setTimeout(step, 100);
    else stop.abort();
  };
  setTimeout(step, 0);
}
