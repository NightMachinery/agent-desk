// Choice markers: a line [[choice N]] in a question's body places question N
// of its choices there, beside the context it is about, instead of below the
// whole message. Questions without a marker stay at the bottom. A marker
// inside a code fence is text, and so is one naming no question or naming a
// question already placed. internal/desk/choices.go reads them the same way.

const MARK = /^[ \t]*\[\[choice[ \t]+(\d+)\]\][ \t]*$/i;
const FENCE = /^[ \t]*(```|~~~)/;

/** The body cut at its markers, for n questions: text parts and question
 * parts ({q: index}), in order, and the indexes placed.
 * @returns {{parts: ({text: string} | {q: number})[], placed: Set<number>}} */
export function splitChoices(body, n) {
  const parts = [];
  const placed = new Set();
  let text = [];
  let fence = '';
  const flush = () => {
    const t = text.join('\n');
    if (t.trim()) parts.push({ text: t });
    text = [];
  };
  for (const line of String(body ?? '').split('\n')) {
    const f = line.match(FENCE);
    if (f) fence = fence ? (fence === f[1] ? '' : fence) : f[1];
    const m = !fence && !f && line.match(MARK);
    const q = m ? Number(m[1]) - 1 : -1;
    if (q >= 0 && q < n && !placed.has(q)) {
      flush();
      parts.push({ q });
      placed.add(q);
    } else text.push(line);
  }
  flush();
  return { parts, placed };
}

/** Every text of a question's choices, which may show attachments. */
export const choiceTexts = (choices) => (choices?.questions ?? []).flatMap((q) => [q.text, ...(q.options ?? []).flatMap((o) => (typeof o === 'string' ? [o] : [o.label, o.detail]))]);

/** The body with each marker as a line naming its question, for where the
 * options are not shown beside it (an answered question). */
export function markersAsText(body, questions) {
  const { parts } = splitChoices(body, questions?.length ?? 0);
  if (!parts.some((p) => 'q' in p)) return String(body ?? '');
  return parts.map((p) => ('q' in p ? `→ **Question ${p.q + 1}:** ${questions[p.q].text}` : p.text)).join('\n\n');
}
