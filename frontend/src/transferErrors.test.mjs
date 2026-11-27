import test from 'node:test'
import assert from 'node:assert/strict'
import { describeTransferError } from './utils/transferErrors.ts'

test('all documented ICD codes have Vietnamese actionable text', () => {
  const codes = ['NOT_INTEGRATED','BUSY','INVALID_INPUT','ENGINE_UNAVAILABLE','UNSUPPORTED_DESTINATION','SOURCE_UNAVAILABLE','UNSAFE_OFFER','DESTINATION_CONFLICT','RESOURCE_LIMIT','PEER_TIMEOUT','OFFER_TIMEOUT','SOURCE_CHANGED','TRANSFER_FAILED','PUBLISH_FAILED','CLEANUP_FAILED','COPY_UNSAFE','OS_ACTION_FAILED']
  for (const code of codes) {
    const fromString = describeTransferError(code + ': private details', 'fallback')
    assert.notEqual(fromString, 'fallback', code)
    assert.equal(fromString, describeTransferError({ code, message: 'private details' }))
    assert.equal(fromString, describeTransferError(new Error(code + ': private details')))
    assert.ok(!fromString.includes('private details'))
  }
})

test('unknown or malformed rejections never echo arbitrary details', () => {
  for (const value of [null, undefined, 12, 'private path', 'UNKNOWN: secret', {code:'constructor', message:'secret'}, new Error('secret'), {code: 'INVALID_INPUT extra'}]) {
    assert.equal(describeTransferError(value, 'fallback'), 'fallback')
  }
})
