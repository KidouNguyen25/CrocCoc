import type {
  DesktopEvents,
  DeviceIdentity,
  DeviceView,
  InboxItem,
  LANDiscoverySnapshot,
  QueueItem,
  RuntimePolicy,
  StatsDay,
  TransferClient,
  TransferUpdate,
  TrustedPeer,
  VisibilityMode,
} from './transfer.ts'
import { isDangerousFileName, parseManualPeerAddress } from './utils/safety.ts'

export const SAMPLE_CODE = 'demo-only-sample-code'
type Schedule = (callback: () => void, delay: number) => () => void
type Session = { id: string; stopTimers: Array<() => void> }

const scheduleAfter: Schedule = (callback, delay) => {
  const timer = setTimeout(callback, delay)
  return () => clearTimeout(timer)
}

export function createMockTransferClient(schedule: Schedule = scheduleAfter): TransferClient {
  const listeners = new Set<(update: TransferUpdate) => void>()
  let active: Session | undefined
  let sequence = 0

  let identity: DeviceIdentity = {
    deviceID: 'cc9f2a81d4001122',
    displayName: 'DESKTOP-PREVIEW',
    label: 'CC-9F2A-81D4',
    publicKey: 'demo-ed25519-public-key',
    keyVersion: 1,
    visibility: 'everyone',
    createdAt: new Date().toISOString(),
  }

  let lanEnabled = true
  let peers: TrustedPeer[] = [
    {
      deviceID: 'a1b2c3d4e5f60102',
      displayName: 'Pixel 9 của An',
      label: 'CC-A1B2-C3D4',
      publicKey: 'demo-peer-key-pixel9',
      closeFriend: true,
      permissions: { autoReceive: true, clipboardSync: true, maxAutoBytes: 0 },
      blocked: false,
      requiresRevalidation: false,
      identityChanged: false,
      pairedAt: new Date().toISOString(),
      lastSeenAt: new Date().toISOString(),
      platform: 'android',
      lastHost: '192.168.1.24',
    },
    {
      deviceID: 'f0e1d2c3b4a50304',
      displayName: 'Laptop của Minh',
      label: 'CC-F0E1-D2C3',
      publicKey: 'demo-peer-key-macbook',
      closeFriend: false,
      permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 },
      blocked: false,
      requiresRevalidation: false,
      identityChanged: false,
      pairedAt: new Date().toISOString(),
      lastSeenAt: new Date(Date.now() - 5_400_000).toISOString(),
      platform: 'windows',
      lastHost: '192.168.1.31',
    },
  ]
  let inbox: InboxItem[] = [{
    id: 'demo-text', peerID: 'a1b2c3d4e5f60102', peerName: 'Pixel 9 của An', kind: 'url',
    body: 'https://github.com/KidouNguyen25/CrocCoc', receivedAt: new Date().toISOString(),
  }]
  const eventHandlers = new Map<string, Set<(payload: never) => void>>()
  const emit = <K extends keyof DesktopEvents>(name: K, payload: DesktopEvents[K]) =>
    eventHandlers.get(name)?.forEach(handler => handler(payload as never))
  const devices = (): DeviceView[] => peers.map((peer, index) => ({ ...peer, online: index === 0 && !peer.blocked, busy: false }))
  const demoDays = (): StatsDay[] => Array.from({ length: 14 }, (_, index) => {
    const day = new Date(Date.now() - (13 - index) * 86_400_000)
    const wave = (index * 37) % 11
    return {
      date: day.toISOString().slice(0, 10), sentBytes: wave * 180_000_000, receivedBytes: ((wave + 4) % 9) * 120_000_000,
      sentCount: wave, receivedCount: (wave + 4) % 9, failedCount: index % 6 === 5 ? 1 : 0,
    }
  })

  let policy: RuntimePolicy = {
    version: 1,
    defaultReceiveDir: 'Downloads\\CrocCoc',
    collisionPolicy: 'rename',
    powerMode: 'balanced',
    routeMode: 'auto',
    maxConcurrency: 4,
    uploadLimitKBps: 0,
    downloadLimitKBps: 0,
    allowMobileData: false,
    autoDiscovery: true,
    historyRetentionDays: 30,
    historyMaxItems: 100,
    crashReportingOptIn: false,
    notifications: {
      enabled: true,
      incoming: true,
      completed: true,
      failed: true,
      cancelled: true,
    },
    quietHours: { enabled: false, from: '22:00', to: '07:00' },
    organizeMode: 'none',
    keepAwake: true,
    finishAction: 'none',
    smartZip: false,
    watchDir: '',
    watchPeerID: '',
    lanDirect: true,
  }

  let queue: QueueItem[] = []
  let queueSeq = 0
  let relayMode: 'default' | 'private' = 'default'
  let relayAddress = ''

  const publish = (update: TransferUpdate) => {
    for (const listener of listeners) listener(update)
  }

  const start = async (direction: 'send' | 'receive') => {
    if (active) throw new Error('Đang có một phiên mô phỏng chạy.')
    const id = `mock-${++sequence}`
    const session: Session = { id, stopTimers: [] }
    active = session
    const steps: Array<[number, Omit<TransferUpdate, 'transferID'>]> = [
      [0, { state: 'PREPARING' }],
      [250, { state: 'WAITING_FOR_PEER', ...(direction === 'send' ? { connectionCode: SAMPLE_CODE } : {}) }],
      [1000, { state: 'TRANSFERRING' }],
      [2100, { state: 'COMPLETED' }],
    ]
    for (const [delay, update] of steps) {
      session.stopTimers.push(schedule(() => {
        if (active !== session) return
        if (update.state === 'COMPLETED') active = undefined
        publish({ transferID: id, ...update })
      }, delay))
    }
    return id
  }

  return {
    listDevices: async () => devices(),
    sendToDevices: async (deviceIDs, paths) => {
      if (!deviceIDs.length || !paths.length) throw new Error('INVALID_INPUT')
      const now = new Date().toISOString()
      const item: QueueItem = {
        id: `mq-${++queueSeq}`, kind: 'file', label: paths[0].split(/[\\/]/).pop() || paths[0], sourceRefs: paths, keepCopy: false,
        recipients: deviceIDs.map(id => ({ deviceID: id, label: peers.find(p => p.deviceID === id)?.displayName ?? id, state: 'pending' })),
        priority: 1, state: 'pending', attempts: 0, nextAttemptAt: now, createdAt: now, updatedAt: now,
        expiresAt: new Date(Date.now() + 7 * 86_400_000).toISOString(),
      }
      queue = [item, ...queue]
      emit('queue:update', queue)
      return item
    },
    sendTextToDevice: async () => undefined,
    findDevice: async () => undefined,
    stopFinding: async () => undefined,
    getInbox: async () => [...inbox],
    clearInbox: async (id) => {
      inbox = id ? inbox.filter(item => item.id !== id) : []
      return [...inbox]
    },
    pairFromPayload: async (payload) => {
      const parsed = JSON.parse(payload) as { deviceID?: string; displayName?: string; publicKey?: string }
      if (!parsed.deviceID || !parsed.displayName || !parsed.publicKey) throw new Error('INVALID_INPUT')
      const peer: TrustedPeer = {
        deviceID: parsed.deviceID, displayName: parsed.displayName, label: `CC-${parsed.deviceID.slice(0, 4).toUpperCase()}`,
        publicKey: parsed.publicKey, closeFriend: false, permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 },
        blocked: false, requiresRevalidation: false, identityChanged: false,
        pairedAt: new Date().toISOString(), lastSeenAt: new Date().toISOString(),
      }
      peers = [...peers.filter(p => p.deviceID !== peer.deviceID), peer]
      return { peer, mutual: true }
    },
    setPeerAddress: async () => undefined,
    getStartedTransfers: async () => [],
    getTransferStats: async () => {
      const days = demoDays()
      const total = days.reduce((sum, day) => ({
        date: '', sentBytes: sum.sentBytes + day.sentBytes, receivedBytes: sum.receivedBytes + day.receivedBytes,
        sentCount: sum.sentCount + day.sentCount, receivedCount: sum.receivedCount + day.receivedCount, failedCount: sum.failedCount + day.failedCount,
      }))
      return { days, today: days[days.length - 1], total: { ...total, date: '' }, bestBytesPerSec: 48_300_000 }
    },
    resetTransferStats: async () => undefined,
    runDiagnostics: async () => [
      { id: 'engine', level: 'ok', detail: 'Croc 11.6.4' },
      { id: 'relay', level: 'ok', detail: 'croc.schollz.com:9009 · 184 ms' },
      { id: 'network', level: 'ok', detail: '192.168.1.12' },
      { id: 'ring', level: 'ok', detail: 'TCP 47920' },
      { id: 'lanRelay', level: 'ok', detail: 'TCP 47921' },
      { id: 'devices', level: 'ok', detail: '1/2' },
      { id: 'receiveDir', level: 'ok', detail: 'Downloads\\CrocCoc' },
    ],
    countJunk: async () => ({ entries: 3, bytes: 418_000_000 }),
    prepareSmartZip: async paths => ({ path: `${paths[0]}.zip` }),
    cancelFinishAction: async () => undefined,
    getReceiveDir: async () => 'Downloads\\CrocCoc',
    subscribeEvent: (name, handler) => {
      const handlers = eventHandlers.get(name) ?? new Set()
      eventHandlers.set(name, handlers)
      handlers.add(handler as (payload: never) => void)
      return () => { handlers.delete(handler as (payload: never) => void) }
    },
    getCrocInfo: async () => ({
      available: false,
      relayLabel: relayMode === 'private' && relayAddress ? `Relay riêng: ${relayAddress}` : 'Relay mô phỏng (cục bộ)',
      message: 'Đang dùng dịch vụ mô phỏng.',
    }),
    getRelaySettings: async () => ({
      mode: relayMode,
      address: relayMode === 'private' ? relayAddress : undefined,
      locked: false,
    }),
    setRelaySettings: async (mode, address) => {
      relayMode = mode
      relayAddress = mode === 'private' ? address.trim() : ''
    },
    getLANDiscovery: async (): Promise<LANDiscoverySnapshot> => ({
      enabled: lanEnabled && identity.visibility !== 'hidden',
      visibility: identity.visibility,
      localLabel: identity.label,
      peers: lanEnabled && identity.visibility !== 'hidden'
        ? [{ label: 'CrocCoc-7F4A-9B2C' }]
        : [],
    }),
    setLANDiscoveryEnabled: async (enabled) => {
      lanEnabled = identity.visibility !== 'hidden' ? enabled : false
    },
    getDeviceIdentity: async () => ({ ...identity }),
    setDeviceName: async (name) => {
      const clean = name.trim().slice(0, 48)
      if (!clean) throw new Error('INVALID_INPUT')
      identity = { ...identity, displayName: clean }
      return { ...identity }
    },
    setVisibilityMode: async (mode: VisibilityMode) => {
      identity = { ...identity, visibility: mode }
      if (mode === 'hidden') lanEnabled = false
      return { ...identity }
    },
    rotateDeviceIdentity: async () => {
      identity = { ...identity, keyVersion: identity.keyVersion + 1 }
      peers = peers.map(p => ({ ...p, requiresRevalidation: true, permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 } }))
      return { ...identity }
    },
    createPairingChallenge: async () => ({
      version: 1,
      deviceID: identity.deviceID,
      displayName: identity.displayName,
      publicKey: identity.publicKey,
      nonce: '0123456789abcdef0123456789abcdef',
      issuedAtMs: Date.now(),
      expiresAtMs: Date.now() + 120_000,
      hosts: ['192.168.1.12'],
      signature: 'demo-signature',
    }),
    verifyAndPairPeer: async (challengeJSON) => {
      const parsed = JSON.parse(challengeJSON) as { deviceID?: string; displayName?: string; publicKey?: string }
      if (!parsed.deviceID || !parsed.displayName || !parsed.publicKey) throw new Error('INVALID_INPUT')
      const next: TrustedPeer = {
        deviceID: parsed.deviceID,
        displayName: parsed.displayName,
        label: `CC-${parsed.deviceID.slice(0, 4).toUpperCase()}-${parsed.deviceID.slice(4, 8).toUpperCase()}`,
        publicKey: parsed.publicKey,
        closeFriend: false,
        permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 },
        blocked: false,
        requiresRevalidation: false,
        identityChanged: false,
        pairedAt: new Date().toISOString(),
        lastSeenAt: new Date().toISOString(),
      }
      peers = [...peers.filter(p => p.deviceID !== next.deviceID), next]
      return next
    },
    listPeers: async () => peers.map(p => ({ ...p, permissions: { ...p.permissions } })),
    setPeerTrust: async (deviceID, closeFriend, perms) => {
      const idx = peers.findIndex(p => p.deviceID === deviceID)
      if (idx < 0) throw new Error('INVALID_INPUT')
      peers[idx] = {
        ...peers[idx],
        closeFriend,
        permissions: closeFriend ? { ...perms } : { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 },
      }
      return { ...peers[idx] }
    },
    setPeerBlocked: async (deviceID, blocked) => {
      const idx = peers.findIndex(p => p.deviceID === deviceID)
      if (idx < 0) throw new Error('INVALID_INPUT')
      peers[idx] = {
        ...peers[idx],
        blocked,
        ...(blocked ? { closeFriend: false, permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 } } : {}),
      }
      return { ...peers[idx] }
    },
    removePeer: async (deviceID) => {
      peers = peers.filter(p => p.deviceID !== deviceID)
    },
    exportSettingsBundle: async () => JSON.stringify({
      version: 1,
      displayName: identity.displayName,
      visibility: identity.visibility,
      peers: peers.filter(p => !p.blocked).map(p => ({
        deviceID: p.deviceID,
        displayName: p.displayName,
        publicKey: p.publicKey,
        closeFriend: p.closeFriend,
      })),
    }, null, 2),
    importSettingsBundle: async (rawJSON) => {
      const parsed = JSON.parse(rawJSON) as { peers?: Array<{ deviceID: string; displayName: string; publicKey: string; closeFriend?: boolean }> }
      const incoming = parsed.peers ?? []
      incoming.forEach(p => {
        if (!peers.some(existing => existing.deviceID === p.deviceID)) {
          peers.push({
            deviceID: p.deviceID,
            displayName: p.displayName,
            label: `CC-${p.deviceID.slice(0, 4).toUpperCase()}`,
            publicKey: p.publicKey,
            closeFriend: Boolean(p.closeFriend),
            permissions: { autoReceive: false, clipboardSync: false, maxAutoBytes: 0 },
            blocked: false,
            requiresRevalidation: true,
            identityChanged: false,
            pairedAt: new Date().toISOString(),
            lastSeenAt: new Date().toISOString(),
          })
        }
      })
      return incoming.length
    },
    getRuntimePolicy: async () => ({ ...policy, notifications: { ...policy.notifications } }),
    setRuntimePolicy: async (next) => {
      policy = { ...next, notifications: { ...next.notifications } }
      return { ...policy, notifications: { ...policy.notifications } }
    },
    getSendQueue: async () => queue.map(item => ({ ...item })),
    enqueueTextPayload: async (kind, title, body, recipients, priority) => {
      const now = new Date()
      const item: QueueItem = {
        id: `mq-${++queueSeq}`,
        kind,
        label: title.trim() || body.trim().slice(0, 40),
        sourceRefs: [],
        keepCopy: true,
        recipients,
        priority,
        state: 'pending',
        attempts: 0,
        nextAttemptAt: now.toISOString(),
        createdAt: now.toISOString(),
        expiresAt: new Date(now.getTime() + 7 * 86_400_000).toISOString(),
        updatedAt: now.toISOString(),
      }
      queue = [item, ...queue]
      emit('queue:update', queue)
      return item
    },
    updateQueueItem: async (id, action, priority) => {
      if (action === 'delete') {
        const found = queue.find(q => q.id === id)
        queue = queue.filter(q => q.id !== id)
        if (!found) throw new Error('INVALID_INPUT')
        emit('queue:update', queue)
        return found
      }
      const idx = queue.findIndex(q => q.id === id)
      if (idx < 0) throw new Error('INVALID_INPUT')
      const cur = queue[idx]
      const next: QueueItem = {
        ...cur,
        state: action === 'pause' ? 'paused' : (action === 'resume' || action === 'retry_now') ? 'pending' : action === 'cancel' ? 'cancelled' : cur.state,
        priority: action === 'priority' ? priority : cur.priority,
        updatedAt: new Date().toISOString(),
      }
      queue = queue.map(item => item.id === id ? next : item)
      emit('queue:update', queue)
      return next
    },
    pruneSendQueue: async () => {
      const before = queue.length
      queue = queue.filter(q => q.state !== 'expired' && q.state !== 'cancelled')
      emit('queue:update', queue)
      return before - queue.length
    },
    sendTextPayload: async () => start('send'),
    checkDangerousFile: async (name) => ({ name, dangerous: isDangerousFileName(name) }),
    validateManualPeer: async (address) => {
      const parsed = parseManualPeerAddress(address)
      if (!parsed) throw new Error('INVALID_INPUT')
      return parsed
    },
    startSend: async (paths) => {
      if (paths.length === 0 || paths.some((path) => !path.trim())) {
        throw new Error('Cần ít nhất một đường dẫn mẫu hợp lệ.')
      }
      return start('send')
    },
    startReceive: async (code, outputDir) => {
      if (code.trim() !== SAMPLE_CODE || !outputDir.trim()) {
        throw new Error('Cần mã mô phỏng và thư mục đích mẫu.')
      }
      return start('receive')
    },
    cancelTransfer: async (transferID) => {
      if (!active || active.id !== transferID) return false
      const { stopTimers } = active
      active = undefined
      for (const stop of stopTimers) stop()
      publish({ transferID, state: 'CANCELLED' })
      return true
    },
    subscribe: (listener) => {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
  }
}
