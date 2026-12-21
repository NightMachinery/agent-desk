// The answer lines of a question's choices: one per question, as the answer
// box sends them ("1. B: label. Note: ...", "2. Other: ...", "3. (no
// answer)"). s is that question's picks and text field, {picked, text}. A
// Markdown label is named by its plain form, which the desk made when the
// question was filed (internal/desk/plainlabel.go).

/** Question i's line. */
export function answerLine(q, s, i) {
  const text = s?.text?.trim() ?? '';
  if (!s?.picked?.length) return `${i + 1}. ${text ? 'Other: ' + text : '(no answer)'}`;
  const os = q.options.filter((o) => s.picked.includes(o.key));
  const out = `${i + 1}. ${os.map((o) => o.key).join(', ')}: ${os.map((o) => o.plain || o.label).join('; ')}`;
  return text ? `${out}. Note: ${text}` : out;
}

/** Whether s has a pick or a text. */
export const answered = (s) => !!s && (s.picked?.length > 0 || (s.text ?? '').trim() !== '');
