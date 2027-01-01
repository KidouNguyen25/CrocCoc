import test from 'node:test'
import assert from 'node:assert/strict'
import { HISTORY_KEY, HISTORY_LIMIT, isFinishedState, loadHistory, saveHistory } from './history.ts'

function memoryStorage(initial = {}) {
  const data = new Map(Object.entries(initial))
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => { data.set(key, String(value)) },
    removeItem: (key) => { data.delete(key) },
  }
}

const good = { id: 'abc123', direction: 'send', label: 'Gửi 2 mục', at: '2026-12-15T01:00:00.000Z', status: 'COMPLETED' }

test('history round-trips valid entries', () => {
  const storage = memoryStorage()
  saveHistory(storage, [good])
  assert.deepEqual(loadHistory(storage), [good])
})

test('saving an empty list removes the key', () => {
  const storage = memoryStorage({ [HISTORY_KEY]: JSON.stringify([good]) })
  saveHistory(storage, [])
  assert.equal(storage.getItem(HISTORY_KEY), null)
})

test('tampered entries are dropped, including extra private fields', () => {
  const storage = memoryStorage({ [HISTORY_KEY]: JSON.stringify([
    good,
    { ...good, id: '../etc' },
    { ...good, direction: 'sideways' },
    { ...good, status: 'HACKED' },
    { ...good, at: 'not a date' },
    { ...good, label: 'x'.repeat(81) },
    'string', null, 7,
  ]) })
  assert.deepEqual(loadHistory(storage), [good])
})

test('private fields are stripped on both load and save', () => {
  const privateEntry = { ...good, path: 'private.txt', code: 'secret' }
  const storage = memoryStorage({ [HISTORY_KEY]: JSON.stringify([privateEntry]) })
  assert.deepEqual(loadHistory(storage), [good])
  saveHistory(storage, [privateEntry])
  assert.deepEqual(JSON.parse(storage.getItem(HISTORY_KEY)), [good])
})

test('corrupt, oversized or non-array data gives an empty list', () => {
  assert.deepEqual(loadHistory(memoryStorage({ [HISTORY_KEY]: '{not json' })), [])
  assert.deepEqual(loadHistory(memoryStorage({ [HISTORY_KEY]: '{"a":1}' })), [])
  assert.deepEqual(loadHistory(memoryStorage({ [HISTORY_KEY]: 'x'.repeat(70 * 1024) })), [])
})

test('blocked storage never throws', () => {
  const blocked = {
    getItem() { throw new Error('blocked') },
    setItem() { throw new Error('blocked') },
    removeItem() { throw new Error('blocked') },
  }
  assert.deepEqual(loadHistory(blocked), [])
  assert.doesNotThrow(() => saveHistory(blocked, [good]))
})

test('history is bounded', () => {
  const many = Array.from({ length: HISTORY_LIMIT + 20 }, (_, i) => ({ ...good, id: i.toString(16) }))
  const storage = memoryStorage()
  saveHistory(storage, many)
  assert.equal(loadHistory(storage).length, HISTORY_LIMIT)
})

test('only terminal states count as finished', () => {
  assert.ok(isFinishedState('COMPLETED') && isFinishedState('FAILED') && isFinishedState('CANCELLED'))
  assert.ok(!isFinishedState('TRANSFERRING') && !isFinishedState('WAITING_FOR_PEER'))
})
