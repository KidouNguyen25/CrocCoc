import test from 'node:test'
import assert from 'node:assert/strict'
import { checkLatestRelease, isNewerStableVersion } from './utils/releaseCheck.ts'

const stable = (tag_name, extra = {}) => ({ tag_name, draft: false, prerelease: false, ...extra })
const respond = (body, status = 200) => async () => new Response(JSON.stringify(body), { status })

test('stable versions compare numerically and reject malformed or prerelease values', () => {
  assert.equal(isNewerStableVersion('v0.10.0', '0.9.9'), true)
  assert.equal(isNewerStableVersion('v0.1.0', '0.1.0'), false)
  assert.equal(isNewerStableVersion('0.1.0', '0.2.0'), false)
  for (const value of ['0.2.0-rc.1', '0.02.0', 'v9999999999.0.0', '2.0', 'latest']) {
    assert.throws(() => isNewerStableVersion(value, '0.1.0'))
  }
})

test('release check uses only fixed official endpoint and never returns remote URLs', async () => {
  const result = await checkLatestRelease('0.1.0', async (url, options) => {
    assert.equal(url, 'https://api.github.com/repos/KidouNguyen25/CrocCoc/releases/latest')
    assert.equal(options.credentials, 'omit')
    assert.equal(options.redirect, 'error')
    assert.equal(options.referrerPolicy, 'no-referrer')
    assert.ok(options.signal)
    return new Response(JSON.stringify(stable('v0.2.0', { html_url: 'https://untrusted.invalid', assets: [{ browser_download_url: 'https://untrusted.invalid' }] })))
  })
  assert.deepEqual(result, { state: 'available', version: '0.2.0' })
  assert.deepEqual(await checkLatestRelease('0.2.0', respond(stable('v0.1.0'))), { state: 'current', version: '0.1.0' })
  assert.deepEqual(await checkLatestRelease('0.1.0', respond({}, 404)), { state: 'unpublished' })
})

test('rejects draft, prerelease, malformed metadata and HTTP errors', async () => {
  for (const data of [null, {}, stable('v0.2.0', { draft: true }), stable('v0.2.0-rc.1', { prerelease: true }), stable('v0.2.0', { prerelease: true })]) {
    await assert.rejects(checkLatestRelease('0.1.0', respond(data)))
  }
  await assert.rejects(checkLatestRelease('0.1.0', respond({}, 429)))
  await assert.rejects(checkLatestRelease('0.1.0', async () => { throw new Error('offline') }))
})
