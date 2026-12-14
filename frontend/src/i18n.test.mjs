import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { LANGUAGE_KEY, loadLanguage, setLanguage, tr } from './i18n.ts'
import { EN } from './i18n.en.ts'
import { describeTransferError } from './utils/transferErrors.ts'

const here = path.dirname(fileURLToPath(import.meta.url))

function sourceKeys() {
  const files = ['App.tsx', ...fs.readdirSync(path.join(here, 'components')).map((f) => `components/${f}`)]
  const keys = new Set()
  for (const rel of files) {
    const text = fs.readFileSync(path.join(here, rel), 'utf8')
    for (const m of text.matchAll(/\btr\(\s*'((?:[^'\\]|\\.)*)'\s*\)/g)) keys.add(m[1].replace(/\\'/g, "'"))
    for (const m of text.matchAll(/\btr\(\s*`([^`]*)`\s*\)/g)) {
      let n = 0
      keys.add(m[1].replace(/\$\{(?:[^{}]|\{[^{}]*\})*\}/g, () => `{${n++}}`))
    }
  }
  return keys
}

test('every text wrapped with tr() has an English entry', () => {
  const missing = [...sourceKeys()].filter((key) => !(key in EN))
  assert.deepEqual(missing, [])
})

test('English entries keep the same placeholders as the Vietnamese key', () => {
  for (const [vi, en] of Object.entries(EN)) {
    const placeholders = (text) => (text.match(/\{\d+\}/g) ?? []).sort().join(',')
    assert.equal(placeholders(en), placeholders(vi), vi)
    assert.notEqual(en.trim(), '', vi)
  }
})

test('Vietnamese mode returns the text unchanged', () => {
  setLanguage('vi')
  assert.equal(tr('Gửi tệp'), 'Gửi tệp')
  assert.equal(tr('Gửi 3 mục'), 'Gửi 3 mục')
})

test('English mode translates exact texts and patterns, and leaves unknown text alone', () => {
  setLanguage('en')
  try {
    assert.equal(tr('Gửi tệp'), 'Send files')
    assert.equal(tr('Gửi 3 mục'), 'Send 3 items')
    assert.equal(tr('3 mục'), '3 items')
    assert.equal(tr('3 mục / 12 MB'), '3 items / 12 MB')
    assert.equal(tr('Đã chọn 2/5 mục • 1 MB'), '2/5 items selected • 1 MB')
    assert.equal(tr('Văn bản chưa có bản dịch'), 'Văn bản chưa có bản dịch')
    assert.equal(tr(''), '')
    assert.equal(tr('Already English'), 'Already English')
  } finally {
    setLanguage('vi')
  }
})

test('transfer errors follow the chosen language', () => {
  setLanguage('en')
  try {
    assert.match(describeTransferError('BUSY: x'), /transfer is active/)
    assert.match(describeTransferError(undefined), /action failed/)
  } finally {
    setLanguage('vi')
  }
  assert.match(describeTransferError('BUSY: x'), /Đang có phiên truyền/)
})

test('saved language only accepts known values and tolerates blocked storage', () => {
  assert.equal(loadLanguage({ getItem: () => 'en' }), 'en')
  assert.equal(loadLanguage({ getItem: () => 'vi' }), 'vi')
  assert.equal(loadLanguage({ getItem: () => 'fr' }), 'vi')
  assert.equal(loadLanguage({ getItem: () => null }), 'vi')
  assert.equal(loadLanguage({ getItem: () => { throw new Error('blocked') } }), 'vi')
})

test('choosing a language stores it, and a bad value is ignored', () => {
  const saved = {}
  const storage = { getItem: () => null, setItem: (key, value) => { saved[key] = value } }
  setLanguage('en', storage)
  assert.equal(saved[LANGUAGE_KEY], 'en')
  setLanguage('xx', storage)
  assert.equal(saved[LANGUAGE_KEY], 'en')
  setLanguage('vi', storage)
  assert.equal(saved[LANGUAGE_KEY], 'vi')
})
