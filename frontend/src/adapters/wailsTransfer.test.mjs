import assert from 'node:assert/strict'
import { test } from 'node:test'
import { getDesktopClient, resolveRuntimeMode } from './wailsTransfer.ts'

test('browser preview has no desktop client', () => {
  assert.equal(getDesktopClient({}), undefined)
})

test('desktop adapter preserves binding arguments and transfer event', async () => {
  const calls = []
  let handler
  const host = {
    go: { main: { App: {
      GetCrocInfo: async () => ({ available: true }),
      StartSend: async (paths) => { calls.push(paths); return 'send-id' },
      StartReceive: async (...args) => { calls.push(args); return 'receive-id' },
      CancelTransfer: async (id) => { calls.push(id); return true },
    } } },
    runtime: {
      EventsOn(event, callback) {
        calls.push(event)
        handler = callback
        return () => { handler = undefined }
      },
    },
  }
  const client = getDesktopClient(host)
  assert.deepEqual(await client.getCrocInfo(), { available: true })
  assert.equal(await client.startSend(['file with space.txt']), 'send-id')
  assert.equal(await client.startReceive('sample-code', 'Downloads'), 'receive-id')
  assert.equal(await client.cancelTransfer('receive-id'), true)
  const events = []
  const unsub = client.subscribe((update) => events.push(update))
  const update = { transferID: 'receive-id', state: 'CANCELLED' }
  handler(update)
  unsub()
  assert.equal(handler, undefined)
  assert.deepEqual(events, [update])
  assert.deepEqual(calls, [['file with space.txt'], ['sample-code', 'Downloads'], 'receive-id', 'transfer:update'])
})

test('desktop path selection uses the native Wails binding', async () => {
  const kinds = []
  const host = {
    go: { main: { App: {
      GetCrocInfo: async () => ({ available: true }),
      StartSend: async () => 'id',
      StartReceive: async () => 'id',
      CancelTransfer: async () => true,
      SelectPaths: async (kind) => {
        kinds.push(kind)
        return kind === 'sendFiles' ? ['C:\\data\\report.txt'] : ['C:\\data']
      },
    } } },
    runtime: { EventsOn: () => () => {} },
  }
  const client = getDesktopClient(host)
  assert.deepEqual(await client.selectPaths('sendFiles'), ['C:\\data\\report.txt'])
  assert.deepEqual(await client.selectPaths('sendDirectory'), ['C:\\data'])
  assert.deepEqual(await client.selectPaths('receiveDirectory'), ['C:\\data'])
  assert.deepEqual(kinds, ['sendFiles', 'sendDirectory', 'receiveDirectory'])
})

test('desktop adapter delegates CopySendCode and GetTransferSnapshot', async () => {
  const copied = []
  const host = {
    go: { main: { App: {
      GetCrocInfo: async () => ({ available: true }),
      StartSend: async () => 'id',
      StartReceive: async () => 'id',
      CancelTransfer: async () => true,
      CopySendCode: async (id) => { copied.push(id) },
      GetTransferSnapshot: async (id) => (id === 'send-1' ? { transferID: 'send-1', revision: 2, state: 'WAITING_FOR_PEER' } : null),
    } } },
    runtime: { EventsOn: () => () => {} },
  }
  const client = getDesktopClient(host)
  await client.copySendCode('send-1')
  assert.deepEqual(copied, ['send-1'])
  assert.deepEqual(await client.getTransferSnapshot('send-1'), { transferID: 'send-1', revision: 2, state: 'WAITING_FOR_PEER' })
  assert.equal(await client.getTransferSnapshot('missing'), null)
})

test('share delegates only the active transfer ID and selected channel', async () => {
  const calls = []
  const client = getDesktopClient({
    go: { main: { App: { ShareSendCode: async (...args) => { calls.push(args) } } } },
    runtime: { EventsOn: () => () => {} },
  })
  for (const channel of ['email', 'zalo', 'messenger']) await client.shareSendCode('send-1', channel)
  assert.deepEqual(calls, [['send-1', 'email'], ['send-1', 'zalo'], ['send-1', 'messenger']])
  const missing = getDesktopClient({go: { main: { App: {} } }, runtime: { EventsOn: () => () => {} }})
  await assert.rejects(() => missing.shareSendCode('send-1', 'email'), /ShareSendCode/)
})

test('selective receive delegates exact paths and never falls back to accept-all', async () => {
  const calls = []
  const client = getDesktopClient({
    go: { main: { App: {
      DecideReceiveSelected: async (...args) => { calls.push(args); return true },
      DecideReceive: async () => { throw new Error('unexpected accept-all') },
    } } },
    runtime: { EventsOn: () => () => {} },
  })
  assert.equal(await client.decideReceiveSelected('recv-1', 'offer-1', ['docs/a.txt', 'empty']), true)
  assert.deepEqual(calls, [['recv-1', 'offer-1', ['docs/a.txt', 'empty']]])
  const oldClient = getDesktopClient({
    go: { main: { App: { DecideReceive: async () => true } } },
    runtime: { EventsOn: () => () => {} },
  })
  assert.equal(oldClient.decideReceiveSelected, undefined)
})

test('desktop adapter fails loudly when required Wails bindings are missing', async () => {
  const host = {
    go: { main: { App: {
      GetCrocInfo: async () => ({ available: true }),
      StartSend: async () => 'id',
      StartReceive: async () => 'id',
      CancelTransfer: async () => true,
    } } },
    runtime: { EventsOn: () => () => {} },
  }
  const client = getDesktopClient(host)
  await assert.rejects(() => client.selectPaths('sendFiles'), /SelectPaths/)
  await assert.rejects(() => client.copySendCode('id'), /CopySendCode/)
  await assert.rejects(() => client.getTransferSnapshot('id'), /GetTransferSnapshot/)
  await assert.rejects(() => client.decideReceive('id', 'offer', true), /DecideReceive/)
})

test('desktop adapter GetCrocInfo preserves relayLabel and strips unexpected fields', async () => {
  const host = {
    go: { main: { App: {
      GetCrocInfo: async () => ({
        available: true,
        version: '11.6.4',
        relayLabel: 'Relay công cộng: croc.schollz.com:9009',
        relayPassword: 'should-never-cross-ipc',
      }),
      StartSend: async () => 'id',
      StartReceive: async () => 'id',
      CancelTransfer: async () => true,
    } } },
    runtime: { EventsOn: () => () => {} },
  }
  const client = getDesktopClient(host)
  const info = await client.getCrocInfo()
  assert.deepEqual(info, {
    available: true,
    version: '11.6.4',
    relayLabel: 'Relay công cộng: croc.schollz.com:9009',
  })
  assert.equal('relayPassword' in info, false)
})

test('release never falls back to mock even when native IPC is missing', () => {
  for (const nativeHostPresent of [false, true]) {
    for (const mockRequested of [false, true]) {
      assert.equal(resolveRuntimeMode(false, nativeHostPresent, false, mockRequested), 'unavailable')
      assert.equal(resolveRuntimeMode(true, nativeHostPresent, false, mockRequested), 'desktop')
    }
  }
})

test('development permits explicit desktop mock and browser preview, not partial Wails IPC', () => {
  assert.equal(resolveRuntimeMode(false, false, true, false), 'mock')
  assert.equal(resolveRuntimeMode(false, true, true, false), 'unavailable')
  assert.equal(resolveRuntimeMode(false, true, true, true), 'unavailable')
  assert.equal(resolveRuntimeMode(true, true, true, false), 'desktop')
  assert.equal(resolveRuntimeMode(true, true, true, true), 'mock')
})

test('native file drop uses actual paths, ignores invalid and late events, and unsubscribes', async () => {
  let drop, off = 0, dropTarget
  const paths = ['C:\\data\\file.txt', 'C:\\data\\folder']
  const client = getDesktopClient({
    go: { main: { App: { InspectDroppedPaths: async (p) => p.map(path => ({ path })) } } },
    runtime: {
      EventsOn: () => () => {},
      OnFileDrop: (fn, target) => { drop = fn; dropTarget = target },
      OnFileDropOff: () => { off++ },
    },
  })
  const received = []
  const unsubscribe = client.subscribeFileDrop(p => received.push(p))
  assert.equal(dropTarget, true)
  drop(10, 20, paths)
  drop(10, 20, [false])
  drop(10, 20, [])
  unsubscribe()
  drop(10, 20, paths)
  assert.deepEqual(received, [paths])
  assert.equal(off, 1)
  assert.deepEqual(await client.inspectDroppedPaths(paths), paths.map(path => ({ path })))
})

test('Explorer context menu paths are pulled once, validated and stop after unsubscribe', async () => {
  let pending = ['C:\\data\\file.txt']
  const handlers = new Map()
  const client = getDesktopClient({
    go: { main: { App: { TakePendingShellSend: async () => { const out = pending; pending = []; return out } } } },
    runtime: {
      EventsOn: (event, fn) => { handlers.set(event, fn); return () => handlers.delete(event) },
      OnFileDrop: () => {},
      OnFileDropOff: () => {},
    },
  })
  const received = []
  const unsubscribe = client.subscribeFileDrop(p => received.push(p))
  await new Promise(resolve => setTimeout(resolve, 0))
  assert.deepEqual(received, [['C:\\data\\file.txt']])

  pending = [42]
  handlers.get('croccoc:shell-send')()
  await new Promise(resolve => setTimeout(resolve, 0))
  assert.equal(received.length, 1, 'non-string paths are ignored')

  pending = ['D:\\more']
  handlers.get('croccoc:shell-send')()
  await new Promise(resolve => setTimeout(resolve, 0))
  assert.deepEqual(received[1], ['D:\\more'])

  unsubscribe()
  assert.equal(handlers.has('croccoc:shell-send'), false)

  let notified = 0
  const stop = client.subscribeShellSend(() => { notified++ })
  handlers.get('croccoc:shell-send')()
  assert.equal(notified, 1)
  stop()
})

test('without the host binding the context menu subscription is not offered', () => {
  const client = getDesktopClient({
    go: { main: { App: {} } },
    runtime: { EventsOn: () => () => {}, OnFileDrop: () => {}, OnFileDropOff: () => {} },
  })
  assert.equal(client.subscribeShellSend, undefined)
})

test('relay settings expose only public config and pass an explicit save', async () => {
  const calls = []
  const client = getDesktopClient({
    go: { main: { App: {
      GetRelaySettings: async () => ({mode:'private',address:'relay.local:9009',locked:false,password:'must-not-return'}),
      SetRelaySettings: async (...args) => {calls.push(args)},
      SetNotificationsEnabled: async enabled => {calls.push(enabled);return true},
    } } },
    runtime: { EventsOn: () => () => {} },
  })
  assert.deepEqual(await client.getRelaySettings(), {mode:'private',address:'relay.local:9009',locked:false})
  await client.setRelaySettings('private','relay.local:9009','test-only')
  assert.equal(await client.setNotificationsEnabled(false),true)
  assert.deepEqual(calls,[['private','relay.local:9009','test-only'],false])
})
