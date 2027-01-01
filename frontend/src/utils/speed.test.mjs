import test from 'node:test'
import assert from 'node:assert/strict'
import { estimateSpeed, pushSpeedSample, toSafeBytes } from './speed.ts'

test('speed needs at least one second of samples', () => {
  let samples = pushSpeedSample([], 0, 0)
  assert.equal(estimateSpeed(samples), undefined)
  samples = pushSpeedSample(samples, 500, 1000)
  assert.equal(estimateSpeed(samples), undefined)
  samples = pushSpeedSample(samples, 2000, 4000)
  assert.equal(estimateSpeed(samples), 2000)
})

test('window drops samples older than eight seconds', () => {
  let samples = []
  for (let i = 0; i <= 20; i += 1) samples = pushSpeedSample(samples, i * 1000, i * 100)
  assert.ok(samples.length <= 9)
  assert.equal(estimateSpeed(samples), 100)
})

test('a counter that goes backwards restarts the estimate', () => {
  let samples = pushSpeedSample([], 0, 5000)
  samples = pushSpeedSample(samples, 2000, 9000)
  samples = pushSpeedSample(samples, 3000, 100)
  assert.equal(samples.length, 1)
  assert.equal(estimateSpeed(samples), undefined)
})

test('stalled transfer reports no speed instead of zero or negative', () => {
  let samples = pushSpeedSample([], 0, 1000)
  samples = pushSpeedSample(samples, 3000, 1000)
  assert.equal(estimateSpeed(samples), undefined)
})

test('burst sampling stays bounded without losing the rate window', () => {
  let samples = []
  for (let i = 0; i <= 2000; i++) samples = pushSpeedSample(samples, i, i * 2)
  assert.ok(samples.length <= 256)
  assert.equal(estimateSpeed(samples), 2000)
})

test('invalid samples cannot poison the rate', () => {
  const samples = pushSpeedSample([], 0, 0)
  for (const [t, bytes] of [[NaN, 1], [Infinity, 1], [-1, 1], [1000, Infinity], [1000, -1], [1000, 0.5]]) {
    assert.deepEqual(pushSpeedSample(samples, t, bytes), samples)
  }
  assert.equal(estimateSpeed([{ t: 0, bytes: 0 }, { t: 1000, bytes: Infinity }]), undefined)
})

test('toSafeBytes rejects hostile or malformed values', () => {
  assert.equal(toSafeBytes('123'), 123)
  assert.equal(toSafeBytes(45), 45)
  for (const bad of [undefined, null, '-1', 'abc', NaN, 1.5, '9007199254740993', {}, '', ' ', '0x10', '1e3', '1.0', '+1']) {
    assert.equal(toSafeBytes(bad), undefined)
  }
})
