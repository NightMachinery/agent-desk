import { test } from 'node:test';
import assert from 'node:assert/strict';
import { foldTargets } from './collapse.js';

// A minimal stand-in for the list's DOM: a group heading, then a .rows box
// of .wrap rows, each holding an anchor with data-item.
function el(cls, attrs = {}) {
  return { cls: new Set(cls.split(' ').filter(Boolean)), attrs, children: [], parentElement: null, previousElementSibling: null,
    get classList() { return { contains: (c) => this.cls.has(c) }; } };
}
function list(groups) {
  const anchors = [];
  for (const g of groups) {
    const head = el('group-line');
    const box = el('rows', g.stays ? { 'data-stays': '' } : {});
    box.previousElementSibling = head;
    for (const id of g.ids) {
      const wrap = el('wrap');
      wrap.parentElement = box;
      box.children.push(wrap);
      const a = { dataset: { item: id }, closest: (sel) => (sel === '.wrap' ? wrap : sel === '[data-stays]' && g.stays ? box : null) };
      anchors.push(a);
    }
    g.head = head;
    g.box = box;
  }
  return { querySelectorAll: () => anchors };
}

test('folds the rows read, and a group they empty with its heading', () => {
  const gs = [{ ids: ['t-1', 't-2'] }, { ids: ['t-3', 't-4'] }, { ids: ['t-1'], stays: true }];
  const out = foldTargets(list(gs), ['t-1', 't-2', 't-3']);
  assert.equal(out.length, 5);
  assert.ok(out.includes(gs[0].box) && out.includes(gs[0].head), 'the emptied group folds');
  assert.ok(!out.includes(gs[1].box) && !out.includes(gs[1].head), 'a group with a row left stays');
  assert.ok(!out.some((x) => x.parentElement === gs[2].box), 'pinned rows stay');
});
