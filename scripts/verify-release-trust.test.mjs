import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash, generateKeyPairSync, sign } from 'node:crypto'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { verifyReleaseTrust } from './verify-release-trust.mjs'

const DOMAIN = Buffer.from('CrocCoc release trust v1\0')
const { publicKey, privateKey } = generateKeyPairSync('ed25519')
const publicKeyHex = publicKey.export({ format: 'der', type: 'spki' }).subarray(-32).toString('hex')
const host = Buffer.from('official CrocCoc host')
const installer = Buffer.from('official CrocCoc installer')
const digest = bytes => createHash('sha256').update(bytes).digest('hex')

function fixture(change = {}, tamper = false) {
  const dir = mkdtempSync(join(tmpdir(), 'croccoc-trust-test-'))
  const hostPath = join(dir, 'CrocCoc.exe')
  const installerPath = join(dir, 'CrocCoc-setup.exe')
  const manifestPath = join(dir, 'trust.json')
  writeFileSync(hostPath, host)
  writeFileSync(installerPath, installer)
  const now = Date.now()
  const payload = Buffer.from(JSON.stringify({
    schema: 1, version: '0.1.0-mvp.4', platform: 'windows-amd64',
    hostSha256: digest(host), installerSha256: digest(installer), revoked: false,
    issuedAt: new Date(now - 60000).toISOString(),
    expiresAt: new Date(now + 30 * 86400000).toISOString(),
    ...change,
  }))
  const signature = sign(null, Buffer.concat([DOMAIN, payload]), privateKey).toString('hex')
  if (tamper) payload[0] ^= 1
  writeFileSync(manifestPath, JSON.stringify({ payload: payload.toString('base64'), signature }))
  return { dir, hostPath, installerPath, manifestPath, now }
}
function verify(f) {
  return verifyReleaseTrust({ ...f, version: '0.1.0-mvp.4', publicKeyHex, now: f.now })
}
test('verifies signed prerelease host and installer hashes', () => {
  const f = fixture()
  try { assert.equal(verify(f).version, '0.1.0-mvp.4') } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects modified host bytes', () => {
  const f = fixture()
  try { writeFileSync(f.hostPath, 'modified'); assert.throws(() => verify(f), /SHA-256/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects modified installer bytes', () => {
  const f = fixture()
  try { writeFileSync(f.installerPath, 'modified'); assert.throws(() => verify(f), /SHA-256/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects modified signed payload', () => {
  const f = fixture({}, true)
  try { assert.throws(() => verify(f), /signature is invalid/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects revoked releases', () => {
  const f = fixture({ revoked: true })
  try { assert.throws(() => verify(f), /revoked/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects expired manifests', () => {
  const f = fixture({ expiresAt: new Date(Date.now() - 1000).toISOString() })
  try { assert.throws(() => verify(f), /expired/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
test('rejects a manifest for another version', () => {
  const f = fixture({ version: '0.1.0-mvp.3' })
  try { assert.throws(() => verify(f), /does not match/) } finally { rmSync(f.dir, { recursive: true, force: true }) }
})
