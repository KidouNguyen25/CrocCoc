import test from 'node:test'
import assert from 'node:assert/strict'
import { scheduleUpdateChecks, UPDATE_CHECK_INTERVAL_MS, UPDATE_CHECK_START_DELAY_MS, readUpdatePreference, saveUpdatePreference } from './updateSchedule.ts'

test('automatic checks run at startup and six hours after settlement, then stop on cleanup', async () => {
  const jobs = []
  const schedule = (callback, delay) => {
    const job = { callback, delay, cancelled: false }
    jobs.push(job)
    return () => { job.cancelled = true }
  }
  let calls = 0
  const stop = scheduleUpdateChecks(async () => { calls++ }, schedule)
  assert.equal(jobs[0].delay, UPDATE_CHECK_START_DELAY_MS)
  jobs[0].callback()
  await Promise.resolve()
  assert.equal(calls, 1)
  assert.equal(jobs[1].delay, UPDATE_CHECK_INTERVAL_MS)
  stop()
  assert.equal(jobs[1].cancelled, true)
  jobs[1].callback()
  assert.equal(calls, 1)
})

test('failed checks retry and an in-flight check cannot reschedule after disposal', async () => {
  const jobs = []
  let finish
  let calls = 0
  const stop = scheduleUpdateChecks(async () => {
    if (++calls === 1) throw new Error('offline')
    await new Promise(resolve => { finish = resolve })
  }, (callback, delay) => { jobs.push({ callback, delay }); return () => {} })
  jobs[0].callback()
  await Promise.resolve()
  assert.equal(jobs[1].delay, UPDATE_CHECK_INTERVAL_MS)
  jobs[1].callback()
  stop()
  finish()
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(jobs.length, 2)
})

test('update preferences are enabled by default, persisted and tolerate blocked storage', () => {
  const data = new Map()
  const storage = { getItem: k => data.get(k) ?? null, setItem: (k, v) => data.set(k, v) }
  assert.equal(readUpdatePreference(storage, 'auto'), true)
  saveUpdatePreference(storage, 'auto', false)
  assert.equal(readUpdatePreference(storage, 'auto'), false)
  assert.equal(readUpdatePreference({ getItem: () => { throw new Error() } }, 'auto'), true)
  assert.doesNotThrow(() => saveUpdatePreference({ setItem: () => { throw new Error() } }, 'auto', true))
})
