import { createHash, createPublicKey, verify } from 'node:crypto'
import { readFileSync, statSync } from 'node:fs'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const VERSION = /^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-(?:rc|mvp|beta)\.[1-9][0-9]*)?$/
const DIGEST = /^[0-9a-f]{64}$/
const DOMAIN = Buffer.from('CrocCoc release trust v1\0')
const MAX_ARTIFACT = 512 * 1024 * 1024
const MAX_MANIFEST = 32768
const ENVELOPE_KEYS = ['payload', 'signature']
const MANIFEST_KEYS = ['expiresAt', 'hostSha256', 'installerSha256', 'issuedAt', 'platform', 'revoked', 'schema', 'version']

function exactKeys(value, expected) {
  return value && typeof value === 'object' && !Array.isArray(value) &&
    Object.keys(value).sort().join(',') === expected.slice().sort().join(',')
}
function sha256(path) {
  const info = statSync(path)
  if (!info.isFile() || info.size <= 0 || info.size > MAX_ARTIFACT) throw new Error('Invalid release artifact size or type: ' + path)
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function verifyReleaseTrust({ version, hostPath, installerPath, manifestPath, publicKeyHex, now = Date.now() }) {
  if (!VERSION.test(version ?? '') || !hostPath || !installerPath || !manifestPath) throw new Error('Invalid verification arguments.')
  const raw = readFileSync(manifestPath)
  if (raw.length > MAX_MANIFEST) throw new Error('Trust manifest exceeds size limit.')
  const envelope = JSON.parse(raw.toString('utf8'))
  if (!exactKeys(envelope, ENVELOPE_KEYS) || typeof envelope.payload !== 'string' ||
      !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(envelope.payload) ||
      typeof envelope.signature !== 'string' || !/^[0-9a-f]{128}$/i.test(envelope.signature)) {
    throw new Error('Invalid trust envelope.')
  }
  const payload = Buffer.from(envelope.payload, 'base64')
  if (payload.toString('base64') !== envelope.payload) throw new Error('Non-canonical trust payload.')
  const keyBytes = Buffer.from((publicKeyHex ?? '').trim(), 'hex')
  if (keyBytes.length !== 32 || (publicKeyHex ?? '').trim() !== keyBytes.toString('hex')) throw new Error('Invalid pinned public key.')
  const publicKey = createPublicKey({
    key: Buffer.concat([Buffer.from('302a300506032b6570032100', 'hex'), keyBytes]),
    format: 'der',
    type: 'spki',
  })
  if (!verify(null, Buffer.concat([DOMAIN, payload]), publicKey, Buffer.from(envelope.signature, 'hex'))) {
    throw new Error('Release trust signature is invalid.')
  }
  const manifest = JSON.parse(payload.toString('utf8'))
  if (!exactKeys(manifest, MANIFEST_KEYS) || manifest.schema !== 1 || manifest.version !== version ||
      manifest.platform !== 'windows-amd64' || typeof manifest.revoked !== 'boolean' ||
      !DIGEST.test(manifest.hostSha256) || !DIGEST.test(manifest.installerSha256)) {
    throw new Error('Release trust manifest does not match the requested release.')
  }
  const issued = Date.parse(manifest.issuedAt)
  const expires = Date.parse(manifest.expiresAt)
  if (!Number.isFinite(issued) || !Number.isFinite(expires) || issued > now + 300000 ||
      expires <= issued || expires - issued > 31 * 86400000 || now >= expires) {
    throw new Error('Release trust manifest is expired or has an invalid validity window.')
  }
  if (manifest.revoked) throw new Error('Release has been revoked.')
  if (sha256(hostPath) !== manifest.hostSha256 || sha256(installerPath) !== manifest.installerSha256) {
    throw new Error('Release artifact SHA-256 does not match the signed manifest.')
  }
  return manifest
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const [version, hostPath, installerPath, manifestPath] = process.argv.slice(2)
  const publicKeyHex = readFileSync(new URL('../backend/updater/public-key.hex', import.meta.url), 'utf8')
  const manifest = verifyReleaseTrust({ version, hostPath, installerPath, manifestPath, publicKeyHex })
  console.log('Verified CrocCoc web trust v' + manifest.version + '; host and installer hashes match.')
}
