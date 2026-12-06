import { test } from 'node:test';
import assert from 'node:assert/strict';
import { brief } from './brief.js';

test('the request log never keeps a secret or a key', () => {
  assert.equal(brief({ action: 'give', id: 'q-1', value: 'hunter2' }, 'secret'), '{"action":"give","id":"q-1","value":"[hidden]"}');
  assert.equal(brief({ name: 'openrouter', values: { key: 'sk-x' } }, 'credentials'), '{"name":"openrouter","values":"[hidden]"}');
  assert.equal(brief({ value: 'shown' }, 'pref'), '{"value":"shown"}');
  assert.equal(brief({ text: 'x'.repeat(90) }), `{"text":"${'x'.repeat(80)}…"}`);
});
