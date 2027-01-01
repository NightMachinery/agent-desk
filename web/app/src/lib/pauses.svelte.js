// The paused agents of every machine (api/pauses), for whatever shows them:
// the Paused agents section, the Pause button, the marks on tasks. App reads
// them, when the desk changes and every minute.
import { get, post } from './api.js';
import { toast } from './toast.svelte.js';
import { failed } from './errors.svelte.js';

export const pauses = $state({ list: /** @type {any[]} */ ([]), host: '', loaded: false, busy: '' });

/** The agent the Pause dialog is open for: {paseo, title, host}, or null. */
export const pauseDialog = $state({ agent: /** @type {{paseo: string, title?: string, host?: string} | null} */ (null) });
export const openPause = (agent) => (pauseDialog.agent = agent);

export const pauseOf = (id) => pauses.list.find((p) => p.paseo === id);

let seq = 0;
export async function loadPauses() {
  const mine = ++seq;
  try {
    const res = await get('pauses', {});
    if (mine !== seq) return;
    pauses.list = res.paused ?? [];
    pauses.host = res.host;
    pauses.loaded = true;
  } catch {
    // Keep the last list while the connection recovers.
  }
}

/** After an action: now, and once another machine has sent its list again. */
export function pausesChanged() {
  loadPauses();
  setTimeout(loadPauses, 4000);
}

/** Pauses an agent again as it was: {paseo, host, until}. */
export async function pauseAgain({ paseo, host, until }) {
  try {
    const res = await post('pauses', { action: 'pause', targets: [paseo], host, until: until.window ? { window: until.window } : { at: until.at } });
    toast(res.note, 'ok', 6000);
  } catch (err) {
    failed(err);
  }
  pausesChanged();
}

/** Ends the pauses of agents, parents first, telling each to carry on
 * (resume) or nothing. They are paused, so the order they wake in is kept. */
export async function endPauses(agents, resume) {
  if (pauses.busy) return;
  pauses.busy = agents[0].paseo;
  let note = '';
  try {
    for (const a of agents) {
      const res = await post('pauses', { action: resume ? 'unpause' : 'release', id: a.paseo, host: a.host });
      note = res.note;
      seq++; // a list asked for before this is out of date
      pauses.list = pauses.list.filter((p) => p.paseo !== a.paseo);
    }
    toast(agents.length > 1 ? `Told ${agents.length} agents to carry on.` : note, 'ok', 6000);
  } catch (err) {
    failed(err);
  } finally {
    pauses.busy = '';
    pausesChanged();
  }
}
