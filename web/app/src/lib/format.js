export function from(event) {
  return event?.meta?.from || {};
}

/** The id the session filter takes for an event's session. */
export function sessionOf(event) {
  const f = from(event);
  return f.paseo || f.session || '';
}

export function short(id) {
  return id ? id.slice(0, 8) : '';
}

export function agentName(a) {
  return { claude: 'Claude', codex: 'Codex', agy: 'Antigravity' }[a] || a || 'agent';
}

const upperWords = new Set(['gpt', 'ai', 'oss']);

/** A model id as people say it: claude-opus-5-5 is "Opus 5.5", gpt-6.1-terra
 * "GPT 6.1 Terra". A trailing date (claude-haiku-4-5-20251001) is dropped. */
export function modelName(id) {
  if (!id) return '';
  const words = [];
  for (const t of id.replace(/^claude-/, '').split(/[-_\s]+/).filter(Boolean)) {
    const prev = words[words.length - 1];
    if (/^\d{8}$/.test(t)) continue;
    if (/^\d+$/.test(t) && prev && /^\d+(\.\d+)*$/.test(prev)) words[words.length - 1] = `${prev}.${t}`;
    else if (/^\d/.test(t)) words.push(t);
    else words.push(upperWords.has(t.toLowerCase()) ? t.toUpperCase() : t[0].toUpperCase() + t.slice(1));
  }
  return words.join(' ');
}

/** A reasoning effort as a label: xhigh is "XHigh", medium "Medium". */
export function effortName(e) {
  if (!e) return '';
  return /^x/i.test(e) && e.length > 1 ? 'X' + e[1].toUpperCase() + e.slice(2) : e[0].toUpperCase() + e.slice(1);
}

/** Who filed an item, as its header shows it: "Opus 5.5 XHigh" when the
 * desk knows the model, else the agent ("Claude"). */
export function senderName(from) {
  const m = modelName(from?.model);
  return m ? [m, effortName(from.effort)].filter(Boolean).join(' ') : agentName(from?.agent);
}

export function kindOf(item) {
  const e = item.event;
  // A deliverable stays one when it responds: it has its own section.
  if (e.kind === 'deliverable') return 'deliverable';
  if (item.response && e.kind !== 'ask') return 'response';
  if (e.kind === 'ask') return e.level === 'blocked' ? 'blocked' : 'default';
  if (e.kind === 'tell') return 'notice';
  if (e.kind === 'done') return 'done';
  if (e.kind === 'set' || e.kind === 'link' || e.kind === 'clear') return 'slot';
  return e.kind;
}

export const kindLabel = {
  blocked: 'Blocked',
  default: 'Has default',
  notice: 'Notice',
  response: 'Response',
  deliverable: 'Deliverable',
  done: 'Done',
  slot: 'Slot',
  answer: 'Answer',
  reply: 'Your message',
  task: 'Task',
  instruction: 'Your instruction',
};

/** Where a deliverable is: its URL's host and path, else its files. */
export function deliverableWhere(event) {
  const url = event?.meta?.url;
  if (url) {
    if (!isWebURL(url)) return url;
    const u = new URL(url);
    return (u.host + u.pathname).replace(/\/$/, '');
  }
  const files = event?.meta?.media ?? [];
  if (!files.length) return '';
  return (files[0].name || 'a file') + (files.length > 1 ? ` and ${files.length - 1} more` : '');
}

// The schemes markdown-it refuses as link targets; the CLI refuses them for
// --url too (openableURL). Checked again here: items come from other hosts
// and older versions.
const unsafeSchemes = ['javascript:', 'vbscript:', 'file:', 'data:'];

/** Whether url is an http or https address with a host. */
export function isWebURL(url) {
  try {
    const u = new URL(url);
    return ['http:', 'https:'].includes(u.protocol) && u.host !== '';
  } catch {
    return false;
  }
}

/** A deliverable's link: a web address, or an app link (myapp://open?x=1)
 * the browser hands to the app that registered its scheme. '' for anything
 * relative or unsafe. */
export function deliverableURL(event) {
  const url = event?.meta?.url;
  if (!url || typeof url !== 'string') return '';
  if (isWebURL(url)) return url;
  try {
    const u = new URL(url);
    return ['http:', 'https:', ...unsafeSchemes].includes(u.protocol) ? '' : url;
  } catch {
    return '';
  }
}

/** The target and rel of a link to url: a web address opens in a new tab;
 * an app link stays in this one, as a new tab would be left empty behind
 * the app. */
export function openTarget(url) {
  return isWebURL(url) ? { target: '_blank', rel: 'noopener noreferrer' } : {};
}

/** The Open button's label after "Open": a web address's host, or "in"
 * and an app link's scheme. */
export function openLabel(url) {
  try {
    const u = new URL(url);
    return isWebURL(url) ? u.host : 'in ' + u.protocol.replace(/:$/, '');
  } catch {
    return '';
  }
}

export function slotName(event) {
  return event.path.slice(event.path.lastIndexOf('/') + 1);
}

export function titleOf(item) {
  const e = item.event;
  if (kindOf(item) === 'slot') return slotName(e);
  return e.title || item.display_id;
}

export function stateClass(state) {
  return { 'waiting on you': 'waiting', active: 'active', quiet: 'quiet', finished: 'finished' }[state] || 'quiet';
}

export function viaText(t) {
  if (!t) return '';
  switch (t.via) {
    case 'paseo':
      return 'Sent through Paseo.';
    case 'tmux':
      return 'Typed into its tmux pane, if the pane still runs it.';
    case 'command':
      return 'Handed to your deliver_command.';
    case 'merge':
      return t.pushed ? `Its session is on ${t.host}; pushed there at once.` : `Its session is on ${t.host}; delivered there after the next merge.`;
    default:
      return 'This session cannot be reached now; the message is kept and sent when it can be.';
  }
}

export async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // The clipboard API is missing (plain HTTP) or refused: the older copy
    // command, from a hidden text box, still works inside a click.
    const box = document.createElement('textarea');
    box.value = text;
    box.setAttribute('readonly', '');
    box.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none';
    const focused = /** @type {HTMLElement | null} */ (document.activeElement);
    document.body.append(box);
    box.select();
    let ok = false;
    try {
      ok = document.execCommand('copy');
    } catch {
      // stays false
    }
    box.remove();
    focused?.focus?.({ preventScroll: true });
    return ok;
  }
}

// Behaviours, as the composer offers them.
export const behaviorLabel = { steer: 'Send', queue: 'Send after its turn', interrupt: 'Stop and send' };
export const behaviorHelp = {
  steer: 'Joins the running turn at its next step; starts a turn if the agent is idle.',
  queue: 'Waits for the running turn to end, then starts the next one.',
  interrupt: 'Cancels the running turn, losing its work in progress, then sends.',
};

/** What a delivery receipt says happened to a message. */
export function dispositionText(d) {
  if (!d) return '';
  const words = {
    turn_started: 'started a new turn',
    steered: 'joined the running turn',
    interrupted: 'interrupted the turn',
    out_of_band: 'answered without a turn',
    typed: 'typed into its pane',
    command: 'handed to deliver_command',
    handled: 'handled by its command',
  };
  let t = d.disposition === 'queued' ? `queued${d.queue_position ? `, position ${d.queue_position}` : ''}` : words[d.disposition] || '';
  if (!t) t = d.via === 'tmux' ? 'typed into its pane' : 'delivered';
  if (d.voice_audio) t += d.voice_audio > 1 ? ` · ${d.voice_audio} recordings as audio` : ' · as a recording';
  if (d.revived) t += ' · revived the session';
  if (d.on_answer && d.on_answer.exit !== 0) t += ` · its command exited ${d.on_answer.exit} and passed it on`;
  return t;
}

/** The hover text of a delivery chip. */
export function deliveryTitle(d) {
  let t = `Delivered ${d.age} ago via ${d.via}`;
  if (d.on_answer) t += `\nIts on-answer command exited ${d.on_answer.exit}` + (d.on_answer.output ? `:\n${d.on_answer.output}` : '');
  return t;
}

/** A notify.desktop value in words. */
export function desktopText(v) {
  if (!v || v === 'none') return 'no desktop notification';
  if (v === 'origin') return 'on the machine it ran on';
  if (v === 'all') return 'on every machine';
  return 'on ' + v.split(',').map((h) => (h === 'origin' ? 'its machine' : h)).join(', ');
}

/** A notify.remote value in words, for a sentence; label names the remote
 * channel ("no Telegram", "by Telegram when you are away"). */
export function remoteText(v, label = '') {
  const on = label ? `by ${label}` : 'on your phone';
  return { off: label ? `no ${label}` : 'not on your phone', away: `${on} when you are away`, always: on }[v] || v || '';
}

/** A notify.remote or notify.push value as a choice under a heading that
 * names the channel. */
export function awayChoice(v) {
  return { off: 'Off', away: 'When you are away', always: 'Always' }[v] || v || '';
}

/** A notify.push value in words. */
export function pushText(v) {
  return { off: 'not pushed', away: 'pushed when you are away', always: 'pushed' }[v] || v || '';
}

/** An auto-continue.* value in words. */
export function autoContinueText(v) {
  return { on: 'on: resumes when its quota returns', off: 'off: stays stopped' }[v] || v || '';
}

/** Where a resolved setting comes from, seen from path. */
export function originText(o, path) {
  if (!o) return '';
  const cls = o.class && o.class !== '*' ? ` for ${o.class}` : '';
  if (o.source === 'pref') {
    if ((o.scope || '') === (path || '')) return `set here${cls}`;
    return `inherited from ${o.scope || 'the global setting'}${cls}`;
  }
  if (o.source === 'config') return `config default${cls}`;
  return 'built in';
}

// The first meaningful line of a body, without its markdown markers, for a
// one-line preview.
export function previewLine(text) {
  const line = (text || '').split('\n').find((l) => l.trim()) || '';
  return line
    .replace(/^\s{0,3}(#{1,6}\s+|>\s*|[-*+]\s+(\[[ xX]\]\s+)?|\d+[.)]\s+)/, '')
    .replace(/\*\*(.+?)\*\*|__(.+?)__/g, '$1$2')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .trim();
}

/** How long before now (ms) ts was, to the second while under a minute:
 * "12 s", "4 min", "3 h", "2 d"; '' for no time. The Sync page's ages. */
export function ageText(ts, now) {
  const t = Date.parse(ts);
  if (!ts || Number.isNaN(t)) return '';
  const s = Math.max(0, Math.floor((now - t) / 1000));
  const m = Math.floor(s / 60);
  const h = Math.floor(m / 60);
  return s < 60 ? `${s} s` : m < 60 ? `${m} min` : h < 48 ? `${h} h` : `${Math.floor(h / 24)} d`;
}
