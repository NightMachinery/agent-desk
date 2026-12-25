import { test } from 'node:test';
import assert from 'node:assert/strict';
import { CONNECTORS, ALIBABA_POLICY, amountShaped, byCmd, fieldReady, keyShaped } from './connect.js';

test('the Alibaba policy allows only reading Token Plan seats', () => {
  const p = JSON.parse(ALIBABA_POLICY);
  assert.deepEqual(p.Statement, [{ Effect: 'Allow', Action: ['modelstudio:GetSubscriptionSeatDetails'], Resource: '*' }]);
});

test('each connector opens an https page and has a command', () => {
  for (const c of Object.values(CONNECTORS)) {
    assert.match(c.url, /^https:\/\//);
    assert.equal(byCmd(c.cmd), c);
    assert.ok(c.fields.length > 0);
  }
  assert.equal(CONNECTORS['alibaba-accesskey'].fields.length, 2, 'both halves of the AccessKey');
});

test('the OpenAI balance is a typed amount, its key a secret', () => {
  for (const ok of ['42.5', ' $42.50 ', '1,250.00', '7.', '0']) assert.ok(amountShaped(ok), ok);
  for (const bad of ['', '$', '42,50', '-3', '1e3', 'abc', '.5']) assert.ok(!amountShaped(bad), bad);
  const [balance] = CONNECTORS['openai-balance'].fields, [key] = CONNECTORS['openai-admin'].fields;
  assert.ok(fieldReady(balance, '42'));
  assert.ok(!key.plain && !fieldReady(key, '42'));
});

test('a pasted value must look like a key', () => {
  assert.ok(keyShaped(' sk-or-v1-abcdef123456 '));
  assert.ok(!keyShaped('two words'));
  assert.ok(!keyShaped('short'));
});
