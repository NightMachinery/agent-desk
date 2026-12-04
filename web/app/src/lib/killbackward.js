// M-DEL (Alt/Option+Backspace) in a text box: Doom's
// kill-whitespace-or-word-backward. It deletes one unit before the cursor and
// never crosses the start of the line:
//
//   after blanks       only the blanks         "foo bar   |" -> "foo bar|"
//   after a newline    only the newline        "foo\n|"      -> "foo|"
//   otherwise          the run of word         "foo.bar|"    -> "foo.|"
//                      characters (letters,    "foo..|"      -> "foo|"
//                      digits, marks) or of
//                      punctuation it ends in
//
// A selection is deleted as Backspace would. The clipboard is left alone.
// From the evilify skill's templates/kill-backward.js; keys.edn binds it in
// :insert.

const BLANK = /[ \t]/;
const WORD = /[\p{L}\p{N}\p{M}]/u;

/** @param {string} ch */
const kind = (ch) => (ch === '\n' ? 'newline' : BLANK.test(ch) ? 'blank' : WORD.test(ch) ? 'word' : 'punct');

/**
 * Where M-DEL's deletion starts for a cursor at pos in text.
 * @param {string} text
 * @param {number} pos
 */
export function killBackwardStart(text, pos) {
  if (pos <= 0) return 0;
  const k = kind(text[pos - 1]);
  if (k === 'newline') return pos - 1;
  let i = pos - 1;
  while (i > 0 && kind(text[i - 1]) === k) i--;
  return i;
}

/**
 * Runs M-DEL in el. Deletes through the browser's editing path
 * (execCommand), so undo works and frameworks see an input event.
 * Returns false when el is not a text box it can edit; leave the key to the
 * browser then.
 * @param {Element | null} el
 */
export function killBackward(el) {
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) {
    const { selectionStart: s, selectionEnd: e } = el;
    if (s == null || e == null || el.readOnly || el.disabled) return false; // email, number: no selection API
    const start = s === e ? killBackwardStart(el.value, s) : s;
    if (start === e) return true;
    el.setSelectionRange(start, e);
    if (!document.execCommand('delete')) {
      el.setRangeText('', start, e, 'end');
      el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'deleteWordBackward' }));
    }
    return true;
  }
  if (el instanceof HTMLElement && el.isContentEditable) {
    // A rich editor has no plain text to scan: approximate with the
    // browser's own word step. Prefer the editor's API where it has one.
    const sel = getSelection();
    if (!sel) return false;
    if (sel.isCollapsed) sel.modify('extend', 'backward', 'word');
    return document.execCommand('delete');
  }
  return false;
}
