// Run only after scripts/verify-release.ps1 -RequireSigned succeeds for the
// final stable package. The private key is supplied by a protected CI secret.
import { createHash, createPrivateKey, createPublicKey, sign } from 'node:crypto'
import { readFileSync, writeFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
const version = process.argv[2]
if (!/^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/.test(version ?? '')) throw new Error('Stable version required')
const key = createPrivateKey(process.env.CROCCOC_UPDATE_SIGNING_KEY ?? '')
if (key.asymmetricKeyType !== 'ed25519') throw new Error('Invalid signing key')
const pin = readFileSync(new URL('../backend/updater/public-key.hex', import.meta.url), 'utf8').trim()
if (createPublicKey(key).export({ format: 'der', type: 'spki' }).subarray(-32).toString('hex') !== pin) throw new Error('Signing key does not match embedded public pin')
const filename = 'CrocCoc-' + version + '-win64.zip'
const path = join('release', filename)
const size = statSync(path).size
if (size <= 0 || size > 512 * 1024 * 1024) throw new Error('Invalid package size')
const raw = Buffer.from(JSON.stringify({ version, platform: 'windows-amd64', filename, size, sha256: createHash('sha256').update(readFileSync(path)).digest('hex') }) + '\n')
writeFileSync(join('release', 'update-windows-amd64.json'), raw)
writeFileSync(join('release', 'update-windows-amd64.sig'), sign(null, raw, key).toString('hex') + '\n')
console.log('Signed update descriptor for v' + version)
