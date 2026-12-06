import { test } from 'node:test';
import assert from 'node:assert/strict';
import { pickable } from './taskform.js';

const n = (path, ...children) => ({ path, children });

test('pickable: a parent with one leaf below gives way to the leaf', () => {
  const tree = [
    n('solo', n('solo/run', n('solo/run/coord'))),
    n('two', n('two/a', n('two/a/coord')), n('two/b')),
    n('_desk', n('_desk/quota')),
    n('bare'),
  ];
  const paths = (ns) => ns.map((x) => x.path);
  assert.deepEqual(paths(pickable(tree)), ['solo/run/coord', 'two', 'two/a/coord', 'two/b', 'bare']);
  assert.deepEqual(paths(pickable(tree, 'solo')), ['solo', 'solo/run/coord', 'two', 'two/a/coord', 'two/b', 'bare']);
});
