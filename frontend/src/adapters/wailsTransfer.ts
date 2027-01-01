import { TRANSFER_UPDATE } from '../transfer.ts'
import type { CrocInfo, DesktopEvents, PathSelectionKind, ResumeSessionSummary, ShareChannel, TransferClient, TransferUpdate } from '../transfer.ts'

// Bindings that keep the name and arguments of the client method.
const DIRECT_BINDINGS = {
  listDevices: 'ListDevices',
  sendToDevices: 'SendToDevices',
  sendTextToDevice: 'SendTextToDevice',
  findDevice: 'FindDevice',
  stopFinding: 'StopFinding',
  getInbox: 'GetInbox',
  clearInbox: 'ClearInbox',
  pairFromPayload: 'PairFromPayload',
  setPeerAddress: 'SetPeerAddress',
  getStartedTransfers: 'GetStartedTransfers',
  getTransferStats: 'GetTransferStats',
  resetTransferStats: 'ResetTransferStats',
  runDiagnostics: 'RunDiagnostics',
  countJunk: 'CountJunk',
  prepareSmartZip: 'PrepareSmartZip',
  stagePastedImage: 'StagePastedImage',
  pasteFiles: 'PasteFiles',
  cancelFinishAction: 'CancelFinishAction',
  getReceiveDir: 'GetReceiveDir',
  openReceivedFolder: 'OpenReceivedFolder',
} as const

function directBindings(binding: object): Partial<TransferClient> {
  const source = binding as Record<string, ((...args: unknown[]) => Promise<unknown>) | undefined>
  return Object.fromEntries(Object.entries(DIRECT_BINDINGS)
    .filter(([, name]) => typeof source[name] === 'function')
    .map(([method, name]) => [method, (...args: unknown[]) => source[name]!(...args)])) as Partial<TransferClient>
}

interface WailsApp {
  GetCrocInfo(): Promise<CrocInfo>
  GetLANDiscovery?(): Promise<import('../transfer.ts').LANDiscoverySnapshot>
  SetLANDiscoveryEnabled?(enabled: boolean): Promise<void>
  GetDeviceIdentity?(): Promise<import('../transfer.ts').DeviceIdentity>
  SetDeviceName?(name: string): Promise<import('../transfer.ts').DeviceIdentity>
  SetVisibilityMode?(mode: import('../transfer.ts').VisibilityMode): Promise<import('../transfer.ts').DeviceIdentity>
  RotateDeviceIdentity?(): Promise<import('../transfer.ts').DeviceIdentity>
  CreatePairingChallenge?(): Promise<import('../transfer.ts').PairingChallenge>
  VerifyAndPairPeer?(challengeJSON: string): Promise<import('../transfer.ts').TrustedPeer>
  RevalidateAndRepairPeer?(challengeJSON: string): Promise<import('../transfer.ts').TrustedPeer>
  ListPeers?(): Promise<import('../transfer.ts').TrustedPeer[]>
  SetPeerTrust?(deviceID: string, closeFriend: boolean, perms: import('../transfer.ts').PeerPermissions): Promise<import('../transfer.ts').TrustedPeer>
  SetPeerBlocked?(deviceID: string, blocked: boolean): Promise<import('../transfer.ts').TrustedPeer>
  RemovePeer?(deviceID: string): Promise<void>
  ExportSettingsBundle?(): Promise<string>
  ImportSettingsBundle?(rawJSON: string): Promise<number>
  GetRuntimePolicy?(): Promise<import('../transfer.ts').RuntimePolicy>
  SetRuntimePolicy?(policy: import('../transfer.ts').RuntimePolicy): Promise<import('../transfer.ts').RuntimePolicy>
  GetSendQueue?(): Promise<import('../transfer.ts').QueueItem[]>
  EnqueueTextPayload?(kind: 'text' | 'url' | 'contact', title: string, body: string, recipients: import('../transfer.ts').QueueRecipient[], priority: number): Promise<import('../transfer.ts').QueueItem>
  UpdateQueueItem?(id: string, action: 'pause' | 'resume' | 'retry_now' | 'cancel' | 'priority' | 'delete', priority: number): Promise<import('../transfer.ts').QueueItem>
  PruneSendQueue?(): Promise<number>
  SendTextPayload?(kind: 'text' | 'url' | 'contact', title: string, body: string): Promise<string>
  CheckDangerousFile?(name: string): Promise<import('../transfer.ts').DangerCheckResult>
  ValidateManualPeer?(address: string): Promise<import('../transfer.ts').ManualPeerResult>
  GetRelaySettings?(): Promise<import('../transfer.ts').RelayConfiguration>
  SetRelaySettings?(mode: 'default' | 'private', address: string, password: string): Promise<void>
  SetNotificationsEnabled?(enabled: boolean): Promise<boolean>
  SetRunInTray?(enabled: boolean, openLabel: string, quitLabel: string): Promise<boolean>
  InspectDroppedPaths?(paths: string[]): Promise<import('../transfer.ts').DroppedSource[]>
  TakePendingShellSend?(): Promise<string[]>
  ApplyUpdate?(version: string): Promise<void>
  PrepareUpdate?(version: string): Promise<import('../transfer.ts').UpdatePreparation>
  StartSend(paths: string[]): Promise<string>
  StartReceive(code: string, outputDir: string): Promise<string>
  CancelTransfer(transferID: string): Promise<boolean>
  DecideReceive?(transferID: string, offerID: string, accept: boolean): Promise<boolean>
  DecideReceiveSelected?(transferID: string, offerID: string, paths: string[]): Promise<boolean>
  SelectPaths?(kind: PathSelectionKind): Promise<string[]>
  CopySendCode?(transferID: string): Promise<void>
  ShareSendCode?(transferID: string, channel: ShareChannel): Promise<void>
  GetTransferSnapshot?(transferID: string): Promise<TransferUpdate | null>
  ListResumeSessions?(): Promise<ResumeSessionSummary[]>
  ResumeTransfer?(transferID: string): Promise<string>
}

interface WailsHost {
  go?: { main?: { App?: WailsApp } }
  runtime?: {
    EventsOn?: (event: string, handler: (update: TransferUpdate) => void) => () => void
    OnFileDrop?: (handler: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean) => void
    OnFileDropOff?: () => void
  }
}

const SHELL_SEND_EVENT = 'croccoc:shell-send'

// Mocking is a development-only choice, never an implicit production fallback.
export function resolveRuntimeMode(
  desktopAvailable: boolean,
  nativeHostPresent: boolean,
  development: boolean,
  mockRequested: boolean,
): 'desktop' | 'mock' | 'unavailable' {
  if (desktopAvailable) return development && mockRequested ? 'mock' : 'desktop'
  return development && !nativeHostPresent ? 'mock' : 'unavailable'
}

function missingBinding(name: string): Promise<never> {
  return Promise.reject(new Error(`ENGINE_UNAVAILABLE: thiếu Wails binding ${name}.`))
}

export function getDesktopClient(host: WailsHost = window as Window & WailsHost): TransferClient | undefined {
  const binding = host.go?.main?.App
  const runtime = host.runtime
  const eventsOn = runtime?.EventsOn
  if (!binding || !eventsOn) return undefined

  return {
    ...directBindings(binding),
    subscribeEvent: <K extends keyof DesktopEvents>(name: K, handler: (payload: DesktopEvents[K]) => void) =>
      eventsOn.call(runtime, name, handler as unknown as (update: TransferUpdate) => void),
    getLANDiscovery: binding.GetLANDiscovery ? () => binding.GetLANDiscovery!() : undefined,
    setLANDiscoveryEnabled: binding.SetLANDiscoveryEnabled ? enabled => binding.SetLANDiscoveryEnabled!(enabled) : undefined,
    getDeviceIdentity: binding.GetDeviceIdentity ? () => binding.GetDeviceIdentity!() : undefined,
    setDeviceName: binding.SetDeviceName ? name => binding.SetDeviceName!(name) : undefined,
    setVisibilityMode: binding.SetVisibilityMode ? mode => binding.SetVisibilityMode!(mode) : undefined,
    rotateDeviceIdentity: binding.RotateDeviceIdentity ? () => binding.RotateDeviceIdentity!() : undefined,
    createPairingChallenge: binding.CreatePairingChallenge ? () => binding.CreatePairingChallenge!() : undefined,
    verifyAndPairPeer: binding.VerifyAndPairPeer ? ch => binding.VerifyAndPairPeer!(ch) : undefined,
    revalidateAndRepairPeer: binding.RevalidateAndRepairPeer ? ch => binding.RevalidateAndRepairPeer!(ch) : undefined,
    listPeers: binding.ListPeers ? () => binding.ListPeers!() : undefined,
    setPeerTrust: binding.SetPeerTrust ? (id, cf, perms) => binding.SetPeerTrust!(id, cf, perms) : undefined,
    setPeerBlocked: binding.SetPeerBlocked ? (id, blocked) => binding.SetPeerBlocked!(id, blocked) : undefined,
    removePeer: binding.RemovePeer ? id => binding.RemovePeer!(id) : undefined,
    exportSettingsBundle: binding.ExportSettingsBundle ? () => binding.ExportSettingsBundle!() : undefined,
    importSettingsBundle: binding.ImportSettingsBundle ? raw => binding.ImportSettingsBundle!(raw) : undefined,
    getRuntimePolicy: binding.GetRuntimePolicy ? () => binding.GetRuntimePolicy!() : undefined,
    setRuntimePolicy: binding.SetRuntimePolicy ? p => binding.SetRuntimePolicy!(p) : undefined,
    getSendQueue: binding.GetSendQueue ? () => binding.GetSendQueue!() : undefined,
    enqueueTextPayload: binding.EnqueueTextPayload ? (kind, title, body, rec, prio) => binding.EnqueueTextPayload!(kind, title, body, rec, prio) : undefined,
    updateQueueItem: binding.UpdateQueueItem ? (id, action, prio) => binding.UpdateQueueItem!(id, action, prio) : undefined,
    pruneSendQueue: binding.PruneSendQueue ? () => binding.PruneSendQueue!() : undefined,
    sendTextPayload: binding.SendTextPayload ? (kind, title, body) => binding.SendTextPayload!(kind, title, body) : undefined,
    checkDangerousFile: binding.CheckDangerousFile ? name => binding.CheckDangerousFile!(name) : undefined,
    validateManualPeer: binding.ValidateManualPeer ? addr => binding.ValidateManualPeer!(addr) : undefined,
    getRelaySettings: binding.GetRelaySettings ? async () => {
      const settings = await binding.GetRelaySettings!()
      return { mode: settings.mode, address: settings.address, locked: Boolean(settings.locked) }
    } : undefined,
    setRelaySettings: binding.SetRelaySettings ? (mode, address, password) => binding.SetRelaySettings!(mode, address, password) : undefined,
    setNotificationsEnabled: binding.SetNotificationsEnabled ? enabled => binding.SetNotificationsEnabled!(enabled) : undefined,
    setRunInTray: binding.SetRunInTray ? (enabled, openLabel, quitLabel) => binding.SetRunInTray!(enabled, openLabel, quitLabel) : undefined,
    inspectDroppedPaths: binding.InspectDroppedPaths ? paths => binding.InspectDroppedPaths!(paths) : undefined,
    subscribeFileDrop: runtime?.OnFileDrop && runtime.OnFileDropOff ? handler => {
      let active = true
      const validPaths = (paths: unknown): paths is string[] =>
        Array.isArray(paths) && paths.length > 0 && paths.every(p => typeof p === 'string')
      runtime.OnFileDrop!((x, y, paths) => {
        if (active && validPaths(paths)) handler(paths, x, y)
      }, true)
      // Paths from the Explorer context menu use the same preview and checks as a drop.
      const takePending = () => {
        if (!active || !binding.TakePendingShellSend) return
        void binding.TakePendingShellSend().then(paths => {
          if (active && validPaths(paths)) handler(paths)
        }).catch(() => undefined)
      }
      const stopShell = binding.TakePendingShellSend
        ? (eventsOn.call(runtime, SHELL_SEND_EVENT, takePending as unknown as (update: TransferUpdate) => void))
        : undefined
      takePending()
      return () => { active = false; stopShell?.(); runtime.OnFileDropOff!() }
    } : undefined,
    subscribeShellSend: binding.TakePendingShellSend
      ? handler => eventsOn.call(runtime, SHELL_SEND_EVENT, handler as unknown as (update: TransferUpdate) => void)
      : undefined,
    getCrocInfo: async () => {
      const info = await binding.GetCrocInfo()
      return {
        available: Boolean(info?.available),
        ...(info?.version ? { version: info.version } : {}),
        ...(info?.relayLabel ? { relayLabel: info.relayLabel } : {}),
        ...(info?.message ? { message: info.message } : {}),
      }
    },
    applyUpdate: binding.ApplyUpdate ? version => binding.ApplyUpdate!(version) : undefined,
    prepareUpdate: binding.PrepareUpdate ? version => binding.PrepareUpdate!(version) : undefined,
    startSend: (paths) => binding.StartSend(paths),
    startReceive: (code, outputDir) => binding.StartReceive(code, outputDir),
    cancelTransfer: (id) => binding.CancelTransfer(id),
    decideReceive: (transferID, offerID, accept) =>
      binding.DecideReceive ? binding.DecideReceive(transferID, offerID, accept) : missingBinding('DecideReceive'),
    decideReceiveSelected: binding.DecideReceiveSelected ? (id, offer, paths) => binding.DecideReceiveSelected!(id, offer, paths) : undefined,
    subscribe: (handler) => eventsOn.call(runtime, TRANSFER_UPDATE, handler),
    selectPaths: (kind) =>
      binding.SelectPaths ? binding.SelectPaths(kind) : missingBinding('SelectPaths'),
    copySendCode: (transferID) =>
      binding.CopySendCode ? binding.CopySendCode(transferID) : missingBinding('CopySendCode'),
    shareSendCode: (transferID, channel) =>
      binding.ShareSendCode ? binding.ShareSendCode(transferID, channel) : missingBinding('ShareSendCode'),
    getTransferSnapshot: (transferID) =>
      binding.GetTransferSnapshot
        ? binding.GetTransferSnapshot(transferID)
        : missingBinding('GetTransferSnapshot'),
    listResumeSessions: binding.ListResumeSessions ? () => binding.ListResumeSessions!() : undefined,
    resumeTransfer: binding.ResumeTransfer ? transferID => binding.ResumeTransfer!(transferID) : undefined,
  }
}