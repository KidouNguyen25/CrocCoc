import { TRANSFER_UPDATE } from '../transfer.ts'
import type { CrocInfo, PathSelectionKind, ResumeSessionSummary, ShareChannel, TransferClient, TransferUpdate } from '../transfer.ts'

interface WailsApp {
  GetCrocInfo(): Promise<CrocInfo>
  GetLANDiscovery?(): Promise<import('../transfer.ts').LANDiscoverySnapshot>
  SetLANDiscoveryEnabled?(enabled: boolean): Promise<void>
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
    getLANDiscovery: binding.GetLANDiscovery ? () => binding.GetLANDiscovery!() : undefined,
    setLANDiscoveryEnabled: binding.SetLANDiscoveryEnabled ? enabled => binding.SetLANDiscoveryEnabled!(enabled) : undefined,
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
      runtime.OnFileDrop!((_x, _y, paths) => {
        if (active && validPaths(paths)) handler(paths)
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