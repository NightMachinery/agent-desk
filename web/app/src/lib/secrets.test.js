import { test } from 'node:test';
import assert from 'node:assert/strict';
import { secretUntil, SECRET_LIVES, SECRET_DEFAULT_LIFE } from './secrets.js';

test('a secret says when it ends', () => {
  assert.equal(secretUntil({ revoked: true, revoked_by: 'user' }), 'revoked by you');
  assert.equal(secretUntil({ revoked: true, revoked_by: 'agent' }), 'revoked by its agent');
  assert.equal(secretUntil({ revoked: true, revoked_by: 'expired' }), 'expired');
  assert.equal(secretUntil({ expired: true }), 'expired');
  assert.equal(secretUntil({}), 'until revoked');
  assert.match(secretUntil({ expires: new Date(Date.now() + 3 * 864e5).toISOString() }), /^until /);
});

test('the default lifetime is one of the choices: 7 days', () => {
  assert.equal(SECRET_DEFAULT_LIFE, '168h');
  assert.ok(SECRET_LIVES.some(([ttl]) => ttl === SECRET_DEFAULT_LIFE));
});
