// Run in the protected release-signing job, after final artifacts are reviewed.
// Usage: node scripts/sign-release-trust.mjs VERSION HOST_EXE INSTALLER_EXE OUTPUT [--revoked]
import { createHash, createPrivateKey, createPublicKey, sign } from 'node:crypto'
import { readFileSync, writeFileSync, statSync } from 'node:fs'
const [version, host, installer, output, flag] = process.argv.slice(2)
if (!/^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(?:-(?:rc|mvp|beta)\.[1-9]\d*)?$/.test(version ?? '') || !host || !installer || !output || (flag && flag !== '--revoked')) throw new Error('Invalid arguments')
const key = createPrivateKey(process.env.CROCCOC_UPDATE_SIGNING_KEY ?? '')
const pin = readFileSync(new URL('../backend/updater/public-key.hex', import.meta.url), 'utf8').trim()
if (key.asymmetricKeyType !== 'ed25519' || createPublicKey(key).export({ format: 'der', type: 'spki' }).subarray(-32).toString('hex') !== pin) throw new Error('Signing key does not match embedded public pin')
function digest(path) {
  const info = statSync(path)
  if (!info.isFile() || info.size <= 0 || info.size > 512 * 1024 * 1024) throw new Error('Invalid artifact')
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}
const now = new Date()
const payload = Buffer.from(JSON.stringify({ schema: 1, version, platform: 'windows-amd64', hostSha256: digest(host), installerSha256: digest(installer), revoked: flag === '--revoked', issuedAt: now.toISOString(), expiresAt: new Date(now.getTime() + 30 * 86400000).toISOString() }))
const signature = sign(null, Buffer.concat([Buffer.from('CrocCoc release trust v1\0'), payload]), key).toString('hex')
writeFileSync(output, JSON.stringify({ payload: payload.toString('base64'), signature }) + '\n', { flag: 'wx' })
console.log('Created signed release trust manifest for v' + version)
