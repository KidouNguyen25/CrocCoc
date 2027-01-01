import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isDangerousFileName, parseManualPeerAddress } from './safety.ts'

test('isDangerousFileName flags executables, scripts, installers, APKs and macro docs', () => {
  assert.equal(isDangerousFileName('patch.bat'), true)
  assert.equal(isDangerousFileName('folder/report.pdf.exe'), true)
  assert.equal(isDangerousFileName('setup.APK '), true)
  assert.equal(isDangerousFileName('script.ps1.'), true)
  assert.equal(isDangerousFileName('invoice.docm'), true)
  assert.equal(isDangerousFileName('report.pdf'), false)
  assert.equal(isDangerousFileName('photo.jpg'), false)
  assert.equal(isDangerousFileName('README'), false)
})

test('parseManualPeerAddress validates LAN/hotspot host:port endpoints', () => {
  assert.deepEqual(parseManualPeerAddress('192.168.43.1:9009'), { host: '192.168.43.1', port: 9009 })
  assert.deepEqual(parseManualPeerAddress('[fe80::1]:9009'), { host: 'fe80::1', port: 9009 })
  assert.deepEqual(parseManualPeerAddress('laptop.local:9010'), { host: 'laptop.local', port: 9010 })
  assert.equal(parseManualPeerAddress('0.0.0.0:9009'), undefined)
  assert.equal(parseManualPeerAddress('192.168.1.1:70000'), undefined)
  assert.equal(parseManualPeerAddress('bad host:9009'), undefined)
  assert.equal(parseManualPeerAddress('192.168.1.1'), undefined)
})
