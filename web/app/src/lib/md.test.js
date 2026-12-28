import { test } from 'node:test';
import assert from 'node:assert/strict';
import { markdown, inlineAttachments, placeImages } from './md.js';

const media = [
  { kind: 'image', url: 'media/a.png', name: 'layouts-portrait.png', caption: 'Portrait' },
  { kind: 'audio', url: 'media/b.mp3', name: 'b.mp3', caption: 'b' },
  { kind: 'video', url: 'media/c.mp4', name: 'c.mp4', caption: 'c' },
  { kind: 'image', url: '', name: 'gone.png', caption: 'gone' },
];

test('an att: HTML report opens as a page', () => {
  const html = markdown('![the guide](att:1)', { media: [{ kind: 'file', url: 'api/media/a.bin?name=g.html', page: 'page/a/g.html', name: 'g.html', caption: 'g' }] });
  assert.match(html, /<a class="att-inline file" href="\.\/page\/a\/g\.html" target="_blank" rel="noopener">the guide<\/a>/);
});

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

test('a Markdown option shows cuts and additions in place', () => {
  const o = { mode: 'edits' };
  assert.equal(markdown('We ran ~~five~~ **six** seeds.', o), '<p>We ran <del>five</del> <strong>six</strong> seeds.</p>\n');
  // Beside punctuation and inside a word, where CommonMark gives up.
  assert.equal(markdown('However**,** it~~, too,~~ ran~~s~~ f~~(x)~~**[y]**z', o), '<p>However<strong>,</strong> it<del>, too,</del> ran<del>s</del> f<del>(x)</del><strong>[y]</strong>z</p>\n');
  assert.equal(markdown('~~One **bold** cut.~~\n\n**New *text*.**', o), '<p><del>One <strong>bold</strong> cut.</del></p>\n<p><strong>New <em>text</em>.</strong></p>\n');
  // Code and a lone marker stay as written.
  assert.match(markdown('`a/**/~~b~~.py` ~/x 2 ** 3', o), /<code>a\/\*\*\/~~b~~\.py<\/code> ~\/x 2 \*\* 3/);
});

test('a Markdown option takes no HTML, script link or outside image', () => {
  for (const mode of ['edits', 'edits-inline']) {
    const html = markdown('<img src=x onerror=alert(1)> [x](javascript:alert(1)) ![y](https://example.com/y.png)', { mode, media });
    assert.doesNotMatch(html, /<img|<a |src="http/);
    assert.match(markdown('**new** ![p](att:1)', { mode, media }), /<strong>new<\/strong> <a class="att-inline"[^>]*><img src="\.\/media\/a\.png"/);
    assert.match(markdown('[t](https://e.org)', { mode }), /<a href="https:\/\/e\.org" target="_blank" rel="noopener noreferrer">t<\/a>/);
  }
});

test('a Markdown label stays on one line; a plain one keeps its marks', () => {
  assert.equal(markdown('# Keep ~~five~~ **six**', { mode: 'edits-inline' }), '# Keep <del>five</del> <strong>six</strong>');
  assert.equal(markdown('~~a~~ **b** `c` *.py', { literalText: true }), '~~a~~ **b** `c` *.py');
});

const pics = [
  { kind: 'image', url: 'media/n.png', name: 'now.png', caption: 'Today, at $x^2$ <b>' },
  { kind: 'file', url: 'media/r.pdf', name: 'r.pdf', caption: 'r' },
  { kind: 'image', url: 'media/p.png', name: 'proposed.png', caption: 'Proposed' },
];

test('images the author did not place go after the block that mentions them', () => {
  const body = '**1. The setup:** see the two pictures.\nOne change.\n\n**2. Next.**';
  const out = placeImages(body, pics);
  assert.equal(out, '**1. The setup:** see the two pictures.\nOne change.\n\n![](att:1 "caption")\n\n\n![](att:3 "caption")\n\n\n**2. Next.**');
  assert.deepEqual([...inlineAttachments([out], pics)], [0, 2]);
  const html = markdown(out, { media: pics });
  assert.match(html, /pictures\.<br>\s*One change\.<\/p>\s*<p><a class="att-inline"[^>]*><img [^>]*data-att="0"><\/a><span class="att-caption">Today, at .*&lt;b&gt;<\/span><\/p>\s*<p><a.*data-att="2".*Proposed<\/span><\/p>\s*<p><strong>2\. Next/s);
});

test('an image goes where its file is named, whatever else mentions a picture', () => {
  assert.equal(placeImages('A chart.\n\nThen `proposed.png`.\n\nEnd', pics), 'A chart.\n\n![](att:1 "caption")\n\n\nThen `proposed.png`.\n\n![](att:3 "caption")\n\n\nEnd');
});

test('text that speaks of no picture, or places one itself, is left alone', () => {
  for (const body of ['', 'Done.', 'The big picture: figure out the Docker image.', 'Run `image ls`.', '```\nthe picture\n\nnow.png\n```', 'See the picture:\n\n![now](att:1)']) {
    assert.equal(placeImages(body, pics), body);
  }
  assert.equal(placeImages('Which picture?', pics, ['![a](att:1)']), 'Which picture?');
  assert.equal(placeImages('See the picture.', [{ kind: 'image', url: '', name: 'gone.png' }]), 'See the picture.');
});

test('a placed image splits no list item, code block or choice marker', () => {
  const one = [pics[2]];
  assert.equal(placeImages('- See the picture.\n\n    more\n\nEnd', one), '- See the picture.\n\n    more\n\n![](att:1 "caption")\n\n\nEnd');
  assert.equal(placeImages('The picture:\n[[choice 1]]\nEnd', one), 'The picture:\n\n![](att:1 "caption")\n\n[[choice 1]]\nEnd');
});
