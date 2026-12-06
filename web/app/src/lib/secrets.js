// Secrets agents ask for (ask --secret): how long one may last, as the
// server's durations (internal/cli/secrets.go), and how to say when one ends.

/** [ttl, label]; '' lasts until revoked. */
export const SECRET_LIVES = [
  ['1h', '1 hour'],
  ['8h', '8 hours'],
  ['24h', '1 day'],
  ['168h', '7 days'],
  ['720h', '30 days'],
  ['', 'Until I revoke it'],
];
export const SECRET_DEFAULT_LIFE = '168h';

/** When a secret ends, for the Secrets page and the toast. */
export function secretUntil(s, now = Date.now()) {
  if (s.revoked) return s.revoked_by === 'expired' ? 'expired' : `revoked by ${s.revoked_by === 'user' ? 'you' : 'its agent'}`;
  if (s.expired) return 'expired';
  if (!s.expires) return 'until revoked';
  const t = new Date(s.expires);
  const days = (t.getTime() - now) / 864e5;
  const at = days < 1 ? t.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : t.toLocaleDateString([], { weekday: 'short', day: 'numeric', month: 'short' });
  return `until ${at}`;
}
