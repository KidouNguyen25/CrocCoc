// Run locally once, using the authenticated maintainer's GitHub CLI.
// Private material never enters stdout, command-line arguments, or the repo.
import { generateKeyPairSync } from 'node:crypto'
import { spawnSync } from 'node:child_process'
import { readFileSync, writeFileSync, existsSync } from 'node:fs'
const repo = 'KidouNguyen25/CrocCoc'
const name = 'CROCCOC_UPDATE_SIGNING_KEY'
const pinPath = new URL('../backend/updater/public-key.hex', import.meta.url)
const gh = (args, input) => {
  const result = spawnSync('gh', args, { input, encoding: 'utf8', windowsHide: true })
  if (result.status !== 0) throw new Error('GitHub operation failed; inspect gh login/permissions locally')
  return result.stdout.trim()
}
const secrets = JSON.parse(gh(['secret', 'list', '--repo', repo, '--json', 'name']))
if (secrets.some(s => s.name === name)) {
  throw new Error('Signing secret already exists. Do not rotate it automatically.')
}
if (existsSync(pinPath) && readFileSync(pinPath, 'utf8').trim()) throw new Error('Public key already pinned.')
const { publicKey, privateKey } = generateKeyPairSync('ed25519')
const pub = publicKey.export({ format: 'der', type: 'spki' }).subarray(-32).toString('hex')
const secret = privateKey.export({ format: 'pem', type: 'pkcs8' })
gh(['secret', 'set', name, '--repo', repo], secret)
writeFileSync(pinPath, pub + '\n', { flag: 'w' })
console.log('Registered GitHub Actions signing secret: ' + name)
console.log('Public Ed25519 key: ' + pub)
