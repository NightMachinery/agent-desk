// A request's arguments as the request log (api.js) keeps them.

// Arguments never logged: a secret given to an agent, a key for agent-quotas,
// the code (or address) a sign-in page gave back.
const HIDDEN = { secret: ['value'], credentials: ['values'], quota: ['text'] };

// A request's arguments for the log, long strings cut short.
/** @param {any} v @param {string} [name] the API it went to */
export const brief = (v, name = '') => {
  const hide = HIDDEN[name] ?? [];
  try {
    return JSON.stringify(v, (k, x) => (hide.includes(k) ? '[hidden]' : typeof x === 'string' && x.length > 80 ? x.slice(0, 80) + '…' : x)) ?? '';
  } catch {
    return '';
  }
};
