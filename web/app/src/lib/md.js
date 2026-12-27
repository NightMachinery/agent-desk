// Markdown for what agents write: bodies, slots, thread entries, linked .md
// files. Raw HTML stays text (html: false), so a body cannot inject markup;
// markdown-it also refuses javascript: and similar link targets. An image
// may only show one of the item's own attachments, `![caption](att:2)` (the
// second file) or `![caption](att:plot.png)` (by name), shown where it is
// written: an image, audio or video plays there, another file is a link. Any
// other image source stays text, so nothing loads from wherever an agent
// pointed it.
import MarkdownIt from 'markdown-it';
import { idLinks } from './idlinks.js';
import { math } from './math.js';

// A single newline is ambiguous on the desk. Agents hard-wrap prose at about
// 72 columns, where it must flow; older bodies and slots are plain lines
// ("Raise it.\nB. Keep it.", one path per line), where it must stay. So a
// newline is a soft wrap only mid-sentence: the line ends in a letter, digit
// or comma and the next starts with a lowercase letter. Anything else is a
// line break.
function lastText(children, i) {
  for (let k = i - 1; k >= 0; k--) {
    const t = children[k];
    if (t.type === 'text' || t.type === 'code_inline') return t.content;
    if (t.type === 'softbreak' || t.type === 'hardbreak') return '';
  }
  return '';
}
function nextText(children, i) {
  for (let k = i + 1; k < children.length; k++) {
    const t = children[k];
    if (t.type === 'text' || t.type === 'code_inline') return t.type === 'text' ? t.content : '`';
    if (t.type === 'softbreak' || t.type === 'hardbreak') return '';
  }
  return '';
}
function smartBreaks(state) {
  for (const block of state.tokens) {
    if (block.type !== 'inline' || !block.children) continue;
    const ch = block.children;
    ch.forEach((t, i) => {
      if (t.type !== 'softbreak') return;
      if (ch[i - 1]?.type === 'math_display' || ch[i + 1]?.type === 'math_display') {
        t.type = 'text'; // Display math already occupies a line.
        return;
      }
      const flows = /[\p{L}\p{N},]$/u.test(lastText(ch, i)) && /^\p{Ll}/u.test(nextText(ch, i));
      if (!flows) t.type = 'hardbreak';
    });
  }
}

const escapeHTML = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);

/** The attachment an `att:` reference names in media (1-based position, or
 * file name), with its index; null if none does. */
export function attachmentOf(ref, media) {
  const m = /^att:(.+)$/.exec(String(ref ?? '').trim());
  if (!m || !media?.length) return null;
  let name = m[1];
  try {
    name = decodeURIComponent(name);
  } catch {
    // keep it as written
  }
  const i = /^\d+$/.test(name) ? Number(name) - 1 : media.findIndex((x) => x.name === name);
  return i >= 0 && i < media.length ? { m: media[i], i } : null;
}

/** The indexes in media of the attachments texts show inline. */
export function inlineAttachments(texts, media) {
  const out = new Set();
  for (const t of texts) {
    for (const [, ref] of String(t ?? '').matchAll(/!\[[^\]]*\]\((att:[^)\s]+)\)/g)) {
      const a = attachmentOf(ref, media);
      if (a && a.m.url) out.add(a.i);
    }
  }
  return out;
}

function inlineMedia(tokens, i, opts, env) {
  const t = tokens[i];
  const alt = t.children?.length ? t.children.map((c) => c.content).join('') : t.content;
  const a = attachmentOf(t.attrGet('src'), env.media);
  if (!a || !a.m.url) return escapeHTML(alt ? `[${alt}]` : '');
  const { m, i: at } = a;
  const url = escapeHTML('./' + m.url);
  const label = escapeHTML(alt || m.caption || m.name);
  switch (m.kind) {
    case 'image':
      return `<a class="att-inline" href="${url}" target="_blank" rel="noopener"><img src="${url}" alt="${label}" title="${label}" loading="lazy" data-att="${at}"></a>`;
    case 'audio':
      return `<audio class="att-inline" controls preload="metadata" src="${url}" title="${label}"></audio>`;
    case 'video':
      return `<video class="att-inline" controls preload="metadata" src="${url}" title="${label}"></video>`;
  }
  if (m.page) return `<a class="att-inline file" href="${escapeHTML('./' + m.page)}" target="_blank" rel="noopener">${label}</a>`;
  return `<a class="att-inline file" href="${url}" download="${escapeHTML(m.name)}">${label}</a>`;
}

// A link to a file on disk, `[Appendix B](file:///Users/x/paper.pdf#page=7)`.
// No browser opens file: links from a page, and markdown-it refuses them, so
// they showed as their raw source. A PDF under a home folder becomes a
// sioyek:// link to that page, opened in sioyek on either Mac (the
// agent-desk-deliver-pdf skill's scheme, which opens only an existing PDF
// under ~). Any other file shows its link text, with the path on hover and a
// click that copies it (Markdown.svelte).
const pctStrict = (s) => encodeURIComponent(s).replace(/%2F/g, '/').replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase());

/** What a file: link becomes: { path, sioyek } for a PDF under /Users/<name>/,
 * { path } for any other file; null for a link that is not file:. */
export function fileLink(href) {
  let u;
  try {
    u = new URL(String(href ?? ''));
  } catch {
    return null;
  }
  if (u.protocol !== 'file:') return null;
  let path = u.pathname;
  try {
    path = decodeURIComponent(path);
  } catch {
    // keep it encoded
  }
  const home = /^\/Users\/[^/]+\/(.+)$/.exec(path);
  if (!home || !/\.pdf$/i.test(path)) return { path };
  const page = /(?:^|&)page=(\d+)/.exec(u.hash.slice(1))?.[1];
  return { path, sioyek: `sioyek://open?path=~/${pctStrict(home[1])}` + (page ? `&page=${page}` : '') };
}

function fileLinks(state) {
  for (const block of state.tokens) {
    if (block.type !== 'inline' || !block.children) continue;
    let inert = false;
    for (const t of block.children) {
      if (t.type === 'link_close' && inert) {
        t.tag = 'span';
        inert = false;
      }
      if (t.type !== 'link_open') continue;
      const f = fileLink(t.attrGet('href'));
      if (!f) continue;
      t.meta = { ...t.meta, fileLink: true };
      if (f.sioyek) {
        t.attrSet('href', f.sioyek);
        t.attrSet('title', `Open in sioyek: ${f.path}`);
      } else {
        t.tag = 'span';
        t.attrs = [['class', 'file-link'], ['title', `${f.path} (click to copy)`], ['data-copy-path', f.path]];
        inert = true;
      }
    }
  }
}

const COPY = '<button type="button" class="code-copy" data-keys="none" title="Copy the code" aria-label="Copy the code">Copy</button>';

function make(links, images = false) {
  const md = new MarkdownIt({ html: false, linkify: links, breaks: false, typographer: false });
  math(md);
  md.core.ruler.push('smart_breaks', smartBreaks);
  if (links) {
    const valid = md.validateLink.bind(md);
    md.validateLink = (url) => /^file:/i.test(url.trim()) || valid(url);
    md.core.ruler.push('file_links', fileLinks);
    md.core.ruler.push('id_links', idLinks);
  }
  if (images) md.renderer.rules.image = inlineMedia;
  else md.disable(['image']);
  if (!links) md.disable(['link', 'autolink']);
  // A code block carries a Copy button (Markdown.svelte copies the block's
  // text). Not in the plain renderer: its text sits inside a link.
  if (links) {
    for (const rule of ['fence', 'code_block']) {
      const base = md.renderer.rules[rule];
      md.renderer.rules[rule] = (...a) => `<div class="code">${base(...a).trimEnd()}${COPY}</div>\n`;
    }
  }
  const open = md.renderer.rules.link_open || ((t, i, o, e, self) => self.renderToken(t, i, o));
  md.renderer.rules.link_open = (tokens, i, opts, env, self) => {
    // An id link navigates inside the dashboard; a file link opens sioyek
    // (a new tab would stay empty) or is no link; others open a new tab.
    if (!tokens[i].meta?.deskId && !tokens[i].meta?.fileLink) {
      tokens[i].attrSet('target', '_blank');
      tokens[i].attrSet('rel', 'noopener noreferrer');
    }
    return open(tokens, i, opts, env, self);
  };
  return md;
}

const full = make(true);
const fullMedia = make(true, true);
// For text shown inside a link (a slot card): nested links are invalid HTML.
const plain = make(false);

// Edits: the Markdown of a choice's options (a question with `markdown`),
// where a diff is written as ~~cut~~ **added**. CommonMark leaves a marker as
// text between a word and punctuation (`word**,** next`), which is what a
// one-comma edit looks like, so here a double marker only has to touch its
// text. A cut is a <del>.
function makeEdits(images) {
  const md = make(true, images);
  const Base = /** @type {any} */ (md.inline.State);
  md.inline.State = class extends Base {
    scanDelims(start, canSplitWord) {
      const d = super.scanDelims(start, canSplitWord);
      const mark = this.src[start];
      if (d.length < 2 || (mark !== '*' && mark !== '~')) return d;
      const touches = (c) => c !== undefined && !/\s/.test(c);
      return { ...d, can_open: touches(this.src[start + d.length]), can_close: touches(this.src[start - 1]) };
    }
  };
  md.renderer.rules.s_open = () => '<del>';
  md.renderer.rules.s_close = () => '</del>';
  return md;
}
const edits = makeEdits(false);
const editsMedia = makeEdits(true);

// Choice labels and captions keep their plain-text formatting.
const literal = new MarkdownIt('zero', { html: false });
math(literal, { literal: true });
// Choice options may show attachments too.
const literalMedia = new MarkdownIt('zero', { html: false });
math(literalMedia, { literal: true });
literalMedia.enable(['image']);
literalMedia.renderer.rules.image = inlineMedia;

/** mode: 'edits' for a choice's detail, 'edits-inline' for its label (one
 * line: no lists or headings). */
export function parseMarkdown(text, { links = true, refs = null, literalText = false, mode = '', media = null } = {}) {
  const withMedia = !!media?.length;
  const md = mode ? (withMedia ? editsMedia : edits) : literalText ? (withMedia ? literalMedia : literal) : links ? (withMedia ? fullMedia : full) : plain;
  const env = { refs, hasMath: false, media };
  const tokens = literalText || mode === 'edits-inline' ? md.parseInline(text || '', env) : md.parse(text || '', env);
  return {
    hasMath: env.hasMath,
    render: (renderMath = null) => md.renderer.render(tokens, md.options, { ...env, renderMath }),
  };
}

export function markdown(text, options) {
  return parseMarkdown(text, options).render();
}
