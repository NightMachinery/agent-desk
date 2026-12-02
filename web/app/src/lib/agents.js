// Archiving a Paseo agent from the desk (POST api/agent). Paseo interrupts
// it if it is running; messaging it from the desk later revives it.
import { post } from './api.js';
import { toast } from './toast.svelte.js';
import { failed } from './errors.svelte.js';

/** Asks, then archives, on its machine (host; empty for this one).
 * Resolves true once archived. */
export async function archiveAgent(paseo, title = '', host = '') {
  const name = title || paseo.slice(0, 8);
  if (!window.confirm(`Archive ${name}?\n\nPaseo stops it if it is running. Messaging it from the desk revives it.`)) return false;
  try {
    const res = await post('agent', { action: 'archive', id: paseo, host });
    toast(res.note || `Archived ${name}.`, 'ok', 6000);
    return true;
  } catch (err) {
    failed(err);
    return false;
  }
}
