import { test } from 'node:test';
import assert from 'node:assert/strict';
import { markdown, inlineAttachments } from './md.js';

const media = [
  { kind: 'image', url: 'media/a.png', name: 'layouts-portrait.png', caption: 'Portrait' },
  { kind: 'audio', url: 'media/b.mp3', name: 'b.mp3', caption: 'b' },
  { kind: 'video', url: 'media/c.mp4', name: 'c.mp4', caption: 'c' },
  { kind: 'image', url: '', name: 'gone.png', caption: 'gone' },
];

test('an att: image shows the attachment it names, by place or by name', () => {
  const html = markdown('A ![the portrait](att:1) B ![](att:b.mp3) C ![v](att:3)', { media });
  assert.match(html, /<img src="\.\/media\/a\.png" alt="the portrait"[^>]* data-att="0">/);
  assert.match(html, /<audio class="att-inline" controls preload="metadata" src="\.\/media\/b\.mp3"/);
  assert.match(html, /<video class="att-inline" controls preload="metadata" src="\.\/media\/c\.mp4"/);
});

test('any other image source, or a missing attachment, stays text', () => {
  const html = markdown('![x](https://example.com/x.png) ![y](att:9) ![z](att:4)', { media });
  assert.doesNotMatch(html, /<img|example\.com/);
  assert.match(html, /\[x\] \[y\] \[z\]/);
});

test('without attachments, images stay off', () => {
  assert.doesNotMatch(markdown('![x](att:1)'), /<img/);
});

test('choice labels show attachments too', () => {
  assert.match(markdown('Portrait ![p](att:layouts-portrait.png)', { media, literalText: true }), /<img src="\.\/media\/a\.png"/);
});

test('alt text is escaped', () => {
  assert.match(markdown('![a "quoted" <b>](att:1)', { media }), /alt="a &quot;quoted&quot; &lt;b&gt;"/);
});

test('inlineAttachments names what the texts show, leaving out files not here', () => {
  assert.deepEqual([...inlineAttachments(['![a](att:2)', '![](att:layouts-portrait.png) ![](att:4)', null], media)].sort(), [0, 1]);
});

test('a code block carries a Copy button; inline code and link-free text do not', () => {
  const html = markdown('Run:\n\n```sh\necho hi\n```\n\n    indented\n\nand `x`.');
  assert.equal(html.match(/class="code-copy"/g)?.length, 2);
  assert.match(html, /<div class="code"><pre><code class="language-sh">echo hi\n<\/code><\/pre><button/);
  assert.doesNotMatch(markdown('```\nx\n```', { links: false }), /code-copy/);
});

test('a file: link to a PDF under a home folder opens sioyek at its page', () => {
  const html = markdown('See [Appendix B](file:///Users/someone/code/my%20paper/Lin_ICML.pdf#page=7).');
  assert.match(html, /<a href="sioyek:\/\/open\?path=~\/code\/my%20paper\/Lin_ICML\.pdf&amp;page=7" title="Open in sioyek: \/Users\/someone\/code\/my paper\/Lin_ICML\.pdf">Appendix B<\/a>/);
  assert.doesNotMatch(html, /target=|file:/);
  assert.match(markdown('[p](file:///Users/x/a.PDF)'), /href="sioyek:\/\/open\?path=~\/a\.PDF"/);
});

test('any other file: link is its text, with the path to copy', () => {
  for (const src of ['[notes](file:///Users/x/notes.org)', '[p](file:///tmp/a.pdf#page=2)']) {
    const html = markdown(src);
    assert.match(html, /<span class="file-link" title="[^"]+ \(click to copy\)" data-copy-path="\/[^"]+">(notes|p)<\/span>/);
    assert.doesNotMatch(html, /<a |file:/);
  }
});

test('javascript: and data: links are still refused', () => {
  assert.doesNotMatch(markdown('[x](javascript:alert(1)) [y](data:text/html,hi)'), /<a /);
});
