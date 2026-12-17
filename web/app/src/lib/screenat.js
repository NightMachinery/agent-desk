// Times for Approve at… (components/ScreenApprove.svelte), read as the
// desk reads `screen grant --at HH:MM`: the next occurrence of that time.

/** The next time the clock shows hh:mm ("23:00") after now; null if it is not a time.
 * @param {string} hhmm @param {Date} now */
export function nextAt(hhmm, now) {
  const m = /^(\d{1,2}):(\d{2})$/.exec(hhmm ?? '');
  if (!m || +m[1] > 23 || +m[2] > 59) return null;
  const t = new Date(now);
  t.setHours(+m[1], +m[2], 0, 0);
  if (t <= now) t.setDate(t.getDate() + 1);
  return t;
}

/** "23:00" today, "tomorrow 09:30", else "Fri 09:30".
 * @param {Date} t @param {Date} now */
export function whenLabel(t, now) {
  const hm = t.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  const day = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((day(t) - day(now)) / 86_400_000);
  if (days === 0) return hm;
  if (days === 1) return `tomorrow ${hm}`;
  return `${t.toLocaleDateString([], { weekday: 'short' })} ${hm}`;
}
