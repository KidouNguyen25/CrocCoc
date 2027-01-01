export const TRANSFER_UPDATE = 'transfer:update'
export const MAX_SNAPSHOT_RETRIES = 3
export const SNAPSHOT_POLL_INTERVAL_MS = 5000
export const SNAPSHOT_LOST_TRACKING_MESSAGE =
  'Mất theo dõi trạng thái phiên truyền sau nhiều lần đồng bộ snapshot thất bại.'

export type TransferState =
  | 'IDLE'
  | 'PREPARING'
  | 'WAITING_FOR_PEER'
  | 'AWAITING_ACCEPTANCE'
  | 'TRANSFERRING'
  | 'FINALIZING'
  | 'CANCELLING'
  | 'COMPLETED'
  | 'FAILED'
  | 'CANCELLED'

export interface CrocInfo {
  available: boolean
  version?: string
  relayLabel?: string
  message?: string
}

export interface OfferItem {
  path: string
  type: 'file' | 'directory' | string
  sizeBytes?: string
}

export interface ReceiveOffer {
  offerID: string
  selective?: boolean
  items: OfferItem[]
  fileCount: number
  totalBytes: string
  expiresAt: string
}

export interface TransferError {
  code: string
  message: string
}

export interface TransferUpdate {
  transferID: string
  revision?: number
  state: TransferState
  currentFile?: string
  bytesTransferred?: string | number
  bytesTotal?: string | number
  bytesPerSecond?: number
  progress?: number
  message?: string
  connectionCode?: string
  receiveOffer?: ReceiveOffer
  error?: TransferError
  partialOutput?: boolean
  cleanupPending?: boolean
}

export type PathSelectionKind = 'sendFiles' | 'sendDirectory' | 'receiveDirectory'

export type ShareChannel = 'email' | 'zalo' | 'messenger'

export type UpdatePreparation = { state: 'ready' | 'busy' | 'unconfigured' | 'managed_by_store'; version?: string; canInstall?: boolean }

export type DroppedSource = { path: string; name: string; size: number; isDirectory: boolean }
export type RelayConfiguration = { mode: 'default' | 'private' | 'invalid' | 'unsupported'; address?: string; locked: boolean }
export type ResumeSessionSummary = {
  transferID: string
  role: 'send' | 'receive'
  expiresAt: string
  fileCount: number
  totalBytes: string
}
export type LANDiscoverySnapshot = { enabled: boolean; visibility?: string; localLabel?: string; peers: {label: string}[] }
export type VisibilityMode = 'everyone' | 'trusted' | 'hidden'
export type DeviceIdentity = {
  deviceID: string
  displayName: string
  label: string
  publicKey: string
  keyVersion: number
  visibility: VisibilityMode
  createdAt: string
}
export type PeerPermissions = { autoReceive: boolean; clipboardSync: boolean; maxAutoBytes: number }
export type TrustedPeer = {
  deviceID: string
  displayName: string
  label: string
  publicKey: string
  closeFriend: boolean
  permissions: PeerPermissions
  blocked: boolean
  requiresRevalidation: boolean
  identityChanged: boolean
  pairedAt: string
  lastSeenAt: string
  platform?: string
  lastHost?: string
}
/** A paired device with its real network state. */
export type DeviceView = TrustedPeer & { online: boolean; busy: boolean }
export type PairResult = { peer: TrustedPeer; mutual: boolean }
export type InboxItem = {
  id: string
  peerID: string
  peerName: string
  kind: 'text' | 'url' | 'clipboard'
  body: string
  receivedAt: string
}
/** A transfer between paired devices that did not start from a form. */
export type StartedTransfer = {
  transferID: string
  direction: 'send' | 'receive'
  peerID: string
  peerName: string
  route: 'sender' | 'receiver' | 'default'
  label: string
}
export type StatsDay = {
  date: string
  sentBytes: number
  receivedBytes: number
  sentCount: number
  receivedCount: number
  failedCount: number
}
export type TransferStats = { days: StatsDay[]; today: StatsDay; total: StatsDay; bestBytesPerSec: number }
export type DiagnosticCheck = {
  id: 'engine' | 'relay' | 'network' | 'ring' | 'lanRelay' | 'devices' | 'receiveDir'
  level: 'ok' | 'warn' | 'fail'
  detail: string
}
export type JunkResult = { entries: number; bytes: number }
export type FinishCountdown = { active: boolean; action?: 'sleep' | 'shutdown'; seconds?: number }
/** Events that the desktop host sends, with their payloads. */
export interface DesktopEvents {
  'devices:update': DeviceView[]
  'inbox:text': InboxItem
  'transfer:started': StartedTransfer
  'queue:update': QueueItem[]
  'find:ring': { active: boolean; name?: string }
  'finish:countdown': FinishCountdown
  'watch:queued': QueueItem
  'watch:failed': string
}
export type PairingChallenge = {
  version: number
  deviceID: string
  displayName: string
  publicKey: string
  nonce: string
  issuedAtMs: number
  expiresAtMs: number
  signature: string
  hosts?: string[]
}
export type NotificationPrefs = {
  enabled: boolean
  incoming: boolean
  completed: boolean
  failed: boolean
  cancelled: boolean
}
export type RuntimePolicy = {
  version: number
  defaultReceiveDir: string
  collisionPolicy: 'rename' | 'reject'
  powerMode: 'maximum' | 'balanced' | 'battery_saver'
  routeMode: 'auto' | 'p2p_only'
  maxConcurrency: number
  uploadLimitKBps: number
  downloadLimitKBps: number
  allowMobileData: boolean
  autoDiscovery: boolean
  historyRetentionDays: number
  historyMaxItems: number
  crashReportingOptIn: boolean
  notifications: NotificationPrefs
  quietHours: { enabled: boolean; from: string; to: string }
  organizeMode: 'none' | 'date' | 'device'
  keepAwake: boolean
  finishAction: 'none' | 'sleep' | 'shutdown'
  smartZip: boolean
  watchDir: string
  watchPeerID: string
  lanDirect: boolean
}
export type QueueRecipient = { deviceID: string; label: string; state: string; lastError?: string }
export type QueueItem = {
  id: string
  kind: 'file' | 'folder' | 'text' | 'url' | 'contact'
  label: string
  sourceRefs: string[]
  keepCopy: boolean
  recipients: QueueRecipient[]
  priority: number
  state: 'pending' | 'paused' | 'sending' | 'completed' | 'failed' | 'cancelled' | 'expired'
  attempts: number
  lastError?: string
  nextAttemptAt: string
  createdAt: string
  expiresAt: string
  updatedAt: string
}
export type DangerCheckResult = { name: string; dangerous: boolean }
export type ManualPeerResult = { host: string; port: number }
export interface TransferClient {
  listDevices?(): Promise<DeviceView[]>
  sendToDevices?(deviceIDs: string[], paths: string[], zip: boolean): Promise<QueueItem>
  sendTextToDevice?(deviceID: string, kind: InboxItem['kind'], body: string): Promise<void>
  findDevice?(deviceID: string): Promise<void>
  stopFinding?(): Promise<void>
  getInbox?(): Promise<InboxItem[]>
  /** Removes one text, or all of them when the id is empty. */
  clearInbox?(id: string): Promise<InboxItem[]>
  pairFromPayload?(payload: string): Promise<PairResult>
  setPeerAddress?(deviceID: string, address: string): Promise<void>
  getStartedTransfers?(): Promise<StartedTransfer[]>
  getTransferStats?(): Promise<TransferStats>
  resetTransferStats?(): Promise<void>
  runDiagnostics?(): Promise<DiagnosticCheck[]>
  countJunk?(paths: string[]): Promise<JunkResult>
  prepareSmartZip?(paths: string[]): Promise<{ path: string }>
  stagePastedImage?(base64: string): Promise<string>
  /** Files and folders copied in Explorer. Call it only for a paste by the user. */
  pasteFiles?(): Promise<string[]>
  cancelFinishAction?(): Promise<void>
  getReceiveDir?(): Promise<string>
  openReceivedFolder?(transferID: string): Promise<void>
  subscribeEvent?<K extends keyof DesktopEvents>(name: K, handler: (payload: DesktopEvents[K]) => void): () => void
  getLANDiscovery?(): Promise<LANDiscoverySnapshot>
  setLANDiscoveryEnabled?(enabled: boolean): Promise<void>
  getDeviceIdentity?(): Promise<DeviceIdentity>
  setDeviceName?(name: string): Promise<DeviceIdentity>
  setVisibilityMode?(mode: VisibilityMode): Promise<DeviceIdentity>
  rotateDeviceIdentity?(): Promise<DeviceIdentity>
  createPairingChallenge?(): Promise<PairingChallenge>
  verifyAndPairPeer?(challengeJSON: string): Promise<TrustedPeer>
  revalidateAndRepairPeer?(challengeJSON: string): Promise<TrustedPeer>
  listPeers?(): Promise<TrustedPeer[]>
  setPeerTrust?(deviceID: string, closeFriend: boolean, perms: PeerPermissions): Promise<TrustedPeer>
  setPeerBlocked?(deviceID: string, blocked: boolean): Promise<TrustedPeer>
  removePeer?(deviceID: string): Promise<void>
  exportSettingsBundle?(): Promise<string>
  importSettingsBundle?(rawJSON: string): Promise<number>
  getRuntimePolicy?(): Promise<RuntimePolicy>
  setRuntimePolicy?(policy: RuntimePolicy): Promise<RuntimePolicy>
  getSendQueue?(): Promise<QueueItem[]>
  enqueueTextPayload?(kind: 'text' | 'url' | 'contact', title: string, body: string, recipients: QueueRecipient[], priority: number): Promise<QueueItem>
  updateQueueItem?(id: string, action: 'pause' | 'resume' | 'retry_now' | 'cancel' | 'priority' | 'delete', priority: number): Promise<QueueItem>
  pruneSendQueue?(): Promise<number>
  sendTextPayload?(kind: 'text' | 'url' | 'contact', title: string, body: string): Promise<string>
  checkDangerousFile?(name: string): Promise<DangerCheckResult>
  validateManualPeer?(address: string): Promise<ManualPeerResult>
  getRelaySettings?(): Promise<RelayConfiguration>
  setRelaySettings?(mode: 'default' | 'private', address: string, password: string): Promise<void>
  setNotificationsEnabled?(enabled: boolean): Promise<boolean>
  /** Keep running in the notification area when the window is closed. Resolves false when unavailable. */
  setRunInTray?(enabled: boolean, openLabel: string, quitLabel: string): Promise<boolean>
  inspectDroppedPaths?(paths: string[]): Promise<DroppedSource[]>
  /** x and y are missing for files that Explorer hands over through its menu. */
  subscribeFileDrop?(handler: (paths: string[], x?: number, y?: number) => void): () => void
  /** Called when Windows Explorer hands over files through the "Send with CrocCoc" menu. */
  subscribeShellSend?(handler: () => void): () => void
  prepareUpdate?(version: string): Promise<UpdatePreparation>
  applyUpdate?(version: string): Promise<void>
  getCrocInfo(): Promise<CrocInfo>
  startSend(paths: string[]): Promise<string>
  startReceive(code: string, outputDir: string): Promise<string>
  cancelTransfer(transferID: string): Promise<boolean>
  decideReceive?(transferID: string, offerID: string, accept: boolean): Promise<boolean>
  decideReceiveSelected?(transferID: string, offerID: string, paths: string[]): Promise<boolean>
  subscribe(handler: (update: TransferUpdate) => void): () => void
  selectPaths?(kind: PathSelectionKind): Promise<string[]>
  copySendCode?(transferID: string): Promise<void>
  shareSendCode?(transferID: string, channel: ShareChannel): Promise<void>
  getTransferSnapshot?(transferID: string): Promise<TransferUpdate | null>
  listResumeSessions?(): Promise<ResumeSessionSummary[]>
  resumeTransfer?(transferID: string): Promise<string>
}

export function preserveStartedTransferUpdate(
  current: TransferUpdate | undefined,
  transferID: string,
): TransferUpdate {
  return current?.transferID === transferID
    ? current
    : { transferID, state: 'PREPARING' }
}

// A delayed or duplicate event must never rewind a live session or its terminal state.
export function acceptTransferUpdate(
  current: TransferUpdate | undefined,
  next: TransferUpdate,
): TransferUpdate {
  if (!current) return next
  if (current.transferID !== next.transferID) return current
  const terminal: TransferState[] = ['COMPLETED', 'FAILED', 'CANCELLED']
  // A terminal state cannot change, but native cleanup/partial-output flags
  // may arrive later as a higher revision of that same terminal state.
  if (terminal.includes(current.state) && (next.state !== current.state || next.revision === undefined || current.revision === undefined)) return current
  if (current.revision !== undefined && (next.revision ?? 0) <= current.revision) return current
  return next
}

// Tracks active transfer identity across consecutive sessions so early native
// events arriving before Start* resolves are never dropped by a prior terminal session.
export interface TransferSessionTracker {
  beginStart(): void
  onEvent(event: TransferUpdate): TransferUpdate | undefined
  resolveStart(transferID: string): { update: TransferUpdate; hadBuffered: boolean }
  reconcileSnapshot(transferID: string, snapshot: TransferUpdate | null): TransferUpdate | undefined
  recordSnapshotFailure(
    transferID: string,
    maxRetries?: number,
  ): { failureCount: number; trackingLost: boolean }
  snapshotFailures(): number
  failStart(): void
  reset(): void
  current(): TransferUpdate | undefined
}

export function createTransferSessionTracker(): TransferSessionTracker {
  let activeID: string | undefined
  let awaitingStart = false
  let latest: TransferUpdate | undefined
  let failureCount = 0
  const earlyByID = new Map<string, TransferUpdate>()

  return {
    beginStart() {
      awaitingStart = true
      activeID = undefined
      latest = undefined
      failureCount = 0
      earlyByID.clear()
    },
    onEvent(event) {
      if (!event || !event.transferID) return undefined
      if (awaitingStart && !activeID) {
        earlyByID.set(
          event.transferID,
          acceptTransferUpdate(earlyByID.get(event.transferID), event),
        )
        return undefined
      }
      if (event.transferID !== activeID) return undefined
      const accepted = acceptTransferUpdate(latest, event)
      // Replayed or out-of-order events do not prove that IPC is healthy.
      // Keep the snapshot failure streak until a newer event is accepted.
      if (accepted === latest) return undefined
      failureCount = 0
      latest = accepted
      return accepted
    },
    resolveStart(transferID) {
      activeID = transferID
      awaitingStart = false
      failureCount = 0
      const buffered = earlyByID.get(transferID)
      earlyByID.clear()
      const initial = preserveStartedTransferUpdate(undefined, transferID)
      latest = buffered ? acceptTransferUpdate(initial, buffered) : initial
      return { update: latest, hadBuffered: Boolean(buffered) }
    },
    reconcileSnapshot(transferID, snapshot) {
      if (!snapshot || activeID !== transferID || snapshot.transferID !== transferID) {
        return undefined
      }
      // A stale snapshot with a lower revision than already observed does not prove
      // healthy IPC progress and must not clear the snapshot failure streak.
      if (
        latest &&
        latest.transferID === transferID &&
        latest.revision !== undefined &&
        (snapshot.revision ?? 0) < latest.revision
      ) {
        return undefined
      }
      failureCount = 0
      const accepted = acceptTransferUpdate(latest, snapshot)
      latest = accepted
      return accepted
    },
    recordSnapshotFailure(transferID, maxRetries = MAX_SNAPSHOT_RETRIES) {
      if (activeID !== transferID || !latest || !isRunning(latest.state)) {
        return { failureCount: 0, trackingLost: false }
      }
      failureCount += 1
      return {
        failureCount,
        trackingLost: failureCount >= maxRetries,
      }
    },
    snapshotFailures() {
      return failureCount
    },
    failStart() {
      awaitingStart = false
      failureCount = 0
      earlyByID.clear()
    },
    reset() {
      activeID = undefined
      awaitingStart = false
      latest = undefined
      failureCount = 0
      earlyByID.clear()
    },
    current() {
      return latest
    },
  }
}

export async function syncTransferSnapshot(
  tracker: TransferSessionTracker,
  client: Pick<TransferClient, 'getTransferSnapshot'>,
  transferID: string,
  maxRetries: number = MAX_SNAPSHOT_RETRIES,
): Promise<{ update?: TransferUpdate; trackingLost: boolean; failureCount: number; backendMissing?: boolean }> {
  if (!client.getTransferSnapshot) {
    return { update: tracker.current(), trackingLost: false, failureCount: 0 }
  }
  const before = tracker.current()
  if (before && before.transferID === transferID && !isRunning(before.state)) {
    return { update: before, trackingLost: false, failureCount: 0 }
  }

  let snapshot: TransferUpdate | null = null
  let callFailed = false
  try {
    snapshot = await client.getTransferSnapshot(transferID)
  } catch {
    callFailed = true
  }

  const after = tracker.current()
  if (!after || after.transferID !== transferID) {
    return { update: undefined, trackingLost: false, failureCount: 0 }
  }
  if (!isRunning(after.state)) {
    return { update: after, trackingLost: false, failureCount: 0 }
  }

  // A valid null response is not an IPC failure: the backend explicitly no
  // longer has this transfer in RAM. Offer a UI-only reset immediately.
  // If a fresh native event arrived during the call, prefer that newer proof.
  if (!callFailed && snapshot === null) {
    if (after !== before) {
      return { update: after, trackingLost: false, failureCount: 0 }
    }
    return {
      update: undefined,
      backendMissing: true,
      trackingLost: true,
      failureCount: tracker.snapshotFailures(),
    }
  }

  if (!callFailed && snapshot && snapshot.transferID === transferID) {
    const reconciled = tracker.reconcileSnapshot(transferID, snapshot)
    if (reconciled !== undefined) {
      return { update: reconciled, trackingLost: false, failureCount: 0 }
    }
    const currentFailures = tracker.snapshotFailures()
    return {
      update: undefined,
      trackingLost: currentFailures >= maxRetries,
      failureCount: currentFailures,
    }
  }

  const { failureCount, trackingLost } = tracker.recordSnapshotFailure(transferID, maxRetries)
  return { update: undefined, trackingLost, failureCount }
}

export function canToggleMockMode(pending: boolean, state: TransferState): boolean {
  return !pending && !isRunning(state)
}

export function isRunning(state: TransferState): boolean {
  return (
    state === 'PREPARING' ||
    state === 'WAITING_FOR_PEER' ||
    state === 'AWAITING_ACCEPTANCE' ||
    state === 'TRANSFERRING' ||
    state === 'FINALIZING' ||
    state === 'CANCELLING'
  )
}