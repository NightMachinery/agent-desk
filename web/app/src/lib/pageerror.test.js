import { test } from 'node:test';
import assert from 'node:assert/strict';
import { pageError, stackTop } from './pageerror.js';

test("the page's own bugs are reported; noise is not", () => {
  assert.equal(pageError(new TypeError('x is undefined')).message, 'x is undefined');
  assert.equal(pageError('plain text').message, 'plain text');
  assert.equal(pageError(Object.assign(new Error('gone'), { name: 'AbortError' })), null);
  assert.equal(pageError(new Error('ResizeObserver loop completed with undelivered notifications.')), null);
  assert.equal(pageError(new Error('x'), 'chrome-extension://abc/content.js'), null);
  assert.equal(pageError(Object.assign(new Error('422'), { request: {} })), null);
  assert.equal(pageError(null), null);
});

test('stackTop: the first frames, for the report', () => {
  const e = new TypeError("Cannot read properties of undefined (reading 'host')");
  e.stack = "TypeError: Cannot read properties of undefined (reading 'host')\n    at Ht (https://x/assets/Detail-a.js:1:2345)\n    at async Gt (https://x/assets/Detail-a.js:1:999)";
  assert.equal(stackTop(e), 'at Ht (https://x/assets/Detail-a.js:1:2345)\nat async Gt (https://x/assets/Detail-a.js:1:999)');
  assert.equal(stackTop({}), '');
});
