import assert from 'node:assert/strict'
import { test } from 'node:test'
import { normalizeReceiveCode } from './receiveCode.ts'

const code = '0123456789abcdef0123456789abcdef'
test('accepts raw Croc codes and the CrocCoc share envelope', () => {
  assert.equal(normalizeReceiveCode('  ' + code + '  '), code)
  assert.equal(normalizeReceiveCode('Mã CrocCoc của tôi đây nhé: ' + code), code)
  assert.equal(normalizeReceiveCode('  Mã CrocCoc của tôi đây nhé: ' + code + '\n'), code)
  assert.equal(normalizeReceiveCode('demo-only-sample-code'), 'demo-only-sample-code')
})
test('rejects malformed share envelopes without guessing a secret', () => {
  for (const value of ['', 'hello', code + ' extra', code + '\n' + code]) {
    assert.equal(normalizeReceiveCode('Mã CrocCoc của tôi đây nhé: ' + value), '')
  }
})
