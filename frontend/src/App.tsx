import { tr, locale, useLanguage } from './i18n.ts'
import { applyTheme, loadTheme, resolveTheme, saveTheme } from './utils/theme.ts'
import type { ThemeMode } from './utils/theme.ts'
import { scheduleUpdateChecks, readUpdatePreference, saveUpdatePreference, UPDATE_CHECK_SETTING, UPDATE_DOWNLOAD_SETTING } from './utils/updateSchedule.ts'
import { checkLatestRelease } from './utils/releaseCheck.ts'
import { describeTransferError } from './utils/transferErrors.ts'
import { useCallback, useEffect, useState, useRef, useMemo } from 'react'
import { getDesktopClient, resolveRuntimeMode } from './adapters/wailsTransfer.ts'
import { createMockTransferClient } from './mockTransfer.ts'
import {
  acceptTransferUpdate,
  canToggleMockMode,
  isRunning,
  MAX_SNAPSHOT_RETRIES,
  SNAPSHOT_POLL_INTERVAL_MS,
  SNAPSHOT_LOST_TRACKING_MESSAGE,
} from './transfer.ts'
import type {
  CrocInfo, DeviceIdentity, DeviceView, FinishCountdown, InboxItem, LANDiscoverySnapshot, QueueItem, ResumeSessionSummary,
  RuntimePolicy, StartedTransfer, TransferClient, TransferUpdate, VisibilityMode,
} from './transfer.ts'
import { Header } from './components/Header.tsx'
import { SidebarRail } from './components/ModeSwitcher.tsx'
import type { AppRoute } from './components/ModeSwitcher.tsx'
import { SendPanel } from './components/SendPanel.tsx'
import type { SendInput, TextKind } from './components/SendPanel.tsx'
import { HomePanel } from './components/HomePanel.tsx'
import { LANDiscovery } from './components/LANDiscovery.tsx'
import { RelaySettings } from './components/RelaySettings.tsx'
import { TrustedDevices } from './components/TrustedDevices.tsx'
import { openQueueItems, QueuePanel } from './components/QueuePanel.tsx'
import { ActiveTransfers } from './components/ActiveTransfers.tsx'
import type { TransferInfo } from './components/ActiveTransfers.tsx'
import { ActivityPanel } from './components/ActivityPanel.tsx'
import { DiagnosticsPanel } from './components/DiagnosticsPanel.tsx'
import { InboxPanel } from './components/InboxPanel.tsx'
import { Notices } from './components/Notices.tsx'
import { ReceiveOfferDialog } from './components/ReceiveOfferDialog.tsx'
import { SwitchRow } from './components/common.tsx'
import { NotificationSettings, RuntimePolicySettings } from './components/RuntimePolicySettings.tsx'
import { ReleaseTrustPanel, useReleaseTrust } from './components/ReleaseTrust.tsx'
import { StoreVerificationPanel, useStoreVerification } from './components/StoreVerification.tsx'
import { ReceivePanel } from './components/ReceivePanel.tsx'
import { STATE_LABELS } from './utils/formatters.ts'
import { loadHistory, saveHistory, isFinishedState } from './utils/history.ts'
import { findConnectionCode } from './utils/receiveCode.ts'
import { readBase64 } from './utils/base64.ts'
import packageInfo from '../package.json'

const RELEASES_URL = 'https://github.com/KidouNguyen25/CrocCoc/releases'
const PROJECT_URL = 'https://github.com/KidouNguyen25/CrocCoc'
const VERIFY_URL = 'https://croccoc.vercel.app/verify'
const STORE_LISTING_URL = 'https://apps.microsoft.com/detail/9NQRCVL8CWJ1'

type SnapshotProbeResult = { lost: boolean; backendMissing: boolean }

export interface SessionHistoryItem {
  id: string
  direction: 'send' | 'receive'
  mock: boolean
  label: string
  code: string
  timestamp: string
  status: string
  statusText: string
  /** ISO time the session was first seen, used to keep history between runs. */
  at?: string
  /** True for entries loaded from a previous run; they can no longer be opened or cancelled. */
  restored?: boolean
}

function restoreHistory(): SessionHistoryItem[] {
  return loadHistory(window.localStorage).map((item) => {
    const finished = isFinishedState(item.status)
    const at = new Date(item.at)
    return {
      id: item.id, direction: item.direction, mock: false, label: item.label, code: '',
      timestamp: at.toDateString() === new Date().toDateString()
        ? at.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
        : at.toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }),
      status: finished ? item.status : 'FAILED',
      statusText: finished ? (STATE_LABELS[item.status as keyof typeof STATE_LABELS] || item.status) : tr('Bị gián đoạn'),
      at: item.at, restored: true,
    }
  })
}

type SessionMeta = TransferInfo & { mock: boolean; destination?: string }

export function App() {
  const language = useLanguage()
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => loadTheme(window.localStorage))
  const resolvedTheme = resolveTheme(themeMode)
  useEffect(() => {
    document.documentElement.lang = language
  }, [language])
  useEffect(() => {
    applyTheme(themeMode)
    saveTheme(window.localStorage, themeMode)
    if (themeMode !== 'system' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia('(prefers-color-scheme: light)')
    const onChange = () => applyTheme('system')
    media.addEventListener('change', onChange)
    return () => media.removeEventListener('change', onChange)
  }, [themeMode])
  const [route, setRoute] = useState<AppRoute>('home')
  const [deviceIdentity, setDeviceIdentity] = useState<DeviceIdentity>()
  const [lanSnapshot, setLanSnapshot] = useState<LANDiscoverySnapshot>()
  const [devices, setDevices] = useState<DeviceView[]>([])
  const [runtimePolicy, setRuntimePolicy] = useState<RuntimePolicy>()
  const [queue, setQueue] = useState<QueueItem[]>([])
  const [inbox, setInbox] = useState<InboxItem[]>([])
  const [findingName, setFindingName] = useState<string>()
  const [countdown, setCountdown] = useState<FinishCountdown>()
  const [toast, setToast] = useState('')
  const [pairingRequested, setPairingRequested] = useState(false)
  const [defaultReceiveDir, setDefaultReceiveDir] = useState('')
  const [pendingHomeCode, setPendingHomeCode] = useState('')
  const [hasDesktopRuntime, setHasDesktopRuntime] = useState(false)
  const [isDesktop, setIsDesktop] = useState(false)
  const [useMock, setUseMock] = useState(false)
  const [runtimeReady, setRuntimeReady] = useState(false)
  const releaseTrust = useReleaseTrust(runtimeReady && isDesktop && !useMock)
  const storeVerification = useStoreVerification(isDesktop && !useMock)
  const isStorePackage = storeVerification.result?.channel === 'microsoft-store'
  const isPackagedApp = isStorePackage || storeVerification.result?.channel === 'other-package'
  const [receiveDirectory, setReceiveDirectory] = useState('')
  const [decisionPending, setDecisionPending] = useState(false)
  const [decisionError, setDecisionError] = useState('')
  const decisionInFlight = useRef(false)
  const pendingStartsRef = useRef(0)
  const selectedTransferIDRef = useRef<string | undefined>(undefined)
  const transferUpdatesRef = useRef(new Map<string, TransferUpdate>())
  const sessionMetaRef = useRef(new Map<string, SessionMeta>())
  const snapshotFailuresRef = useRef(new Map<string, number>())
  const [crocInfo, setCrocInfo] = useState<CrocInfo>()
  const [update, setUpdate] = useState<TransferUpdate>()
  const [transferUpdates, setTransferUpdates] = useState<Record<string, TransferUpdate>>({})
  const [selectedTransferID, setSelectedTransferID] = useState<string>()
  const [connectionCode, setConnectionCode] = useState('')
  const [pending, setPending] = useState(false)
  const [trackingLost, setTrackingLost] = useState(false)
  const [backendMissing, setBackendMissing] = useState(false)
  const [trackingError, setTrackingError] = useState('')
  const [forceResetAvailable, setForceResetAvailable] = useState(false)
  const [appError, setAppError] = useState('')
  const [sessions, setSessions] = useState<SessionHistoryItem[]>(restoreHistory)
  const [resumeSessions, setResumeSessions] = useState<ResumeSessionSummary[]>([])
  const [resumeError, setResumeError] = useState('')
  const [resumingTransferID, setResumingTransferID] = useState('')
  const [diagnosticsMessage, setDiagnosticsMessage] = useState('')
  const [releaseMessage, setReleaseMessage] = useState('')
  const [checkingRelease, setCheckingRelease] = useState(false)
  const [releaseAvailable, setReleaseAvailable] = useState(false)
  const releaseCheckInFlight = useRef(false)
  const [runInTray, setRunInTray] = useState(() => { try { return window.localStorage.getItem('croccoc.runInTray.v1') === 'true' } catch { return false } })
  const [trayStatus, setTrayStatus] = useState('')
  const [autoCheck, setAutoCheck] = useState(() => readUpdatePreference(window.localStorage, UPDATE_CHECK_SETTING))
  const [autoDownload, setAutoDownload] = useState(() => readUpdatePreference(window.localStorage, UPDATE_DOWNLOAD_SETTING))
  const [releaseVersion, setReleaseVersion] = useState('')
  const [releaseCheckEpoch, setReleaseCheckEpoch] = useState(0)
  const [dismissedVersion, setDismissedVersion] = useState('')
  const [updatePreparation, setUpdatePreparation] = useState('')
  const [installableVersion, setInstallableVersion] = useState('')
  const [installingUpdate, setInstallingUpdate] = useState(false)
  const attemptedUpdate = useRef('')
  const preparingUpdate = useRef(false)

  async function checkForUpdate(automatic = false) {
    if (isPackagedApp) {
      setReleaseAvailable(false)
      setReleaseVersion('')
      setReleaseMessage(isStorePackage
        ? tr('Bản Microsoft Store nhận cập nhật tự động qua Microsoft Store. CrocCoc không dùng bộ cập nhật EXE/ZIP cho kênh này.')
        : tr('Đây là gói MSIX khác kênh Store CrocCoc đã đăng ký. Hãy cập nhật qua nguồn quản lý gói đã cài đặt ứng dụng.'))
      return
    }
    if (isDesktop && !useMock && !storeVerification.result) {
      if (!automatic) setReleaseMessage(tr('Đang xác minh kênh phân phối trước khi kiểm tra cập nhật…'))
      return
    }
    if (releaseCheckInFlight.current) return
    releaseCheckInFlight.current = true
    setCheckingRelease(true)
    if (!automatic) setReleaseMessage(tr('Đang kiểm tra phiên bản ổn định trên GitHub...'))
    try {
      const result = await checkLatestRelease(packageInfo.version)
      if (result.state === 'available') {
        setReleaseAvailable(true)
        setReleaseVersion(result.version)
        setReleaseCheckEpoch(epoch => epoch + 1)
        setReleaseMessage(tr(`Đã có CrocCoc v${result.version}. Xem bản phát hành chính thức để tải xuống.`))
      } else if (result.state === 'current') {
        setReleaseAvailable(false)
        setReleaseVersion('')
        setReleaseMessage(tr(`Bạn đang dùng phiên bản mới nhất hoặc mới hơn bản ổn định v${result.version}.`))
      } else {
        setReleaseAvailable(false)
        setReleaseVersion('')
        setReleaseMessage(tr('Chưa tìm thấy bản phát hành ổn định. Bạn có thể xem các bản thử nghiệm trên GitHub.'))
      }
    } catch {
      if (!automatic) setReleaseMessage(tr('Chưa thể kiểm tra cập nhật. Hãy kiểm tra kết nối mạng và thử lại.'))
    } finally {
      releaseCheckInFlight.current = false
      setCheckingRelease(false)
    }
  }

  // Persistent mock client instance for browser preview
  const mockClient = useMemo(() => createMockTransferClient(), [])
  const clientRef = useRef<TransferClient>(mockClient)
  const savedPolicyRef = useRef<RuntimePolicy | undefined>(undefined)
  const policySaveRef = useRef<Promise<void>>(Promise.resolve())
  const snapshotInFlightRef = useRef(new Map<string, Promise<SnapshotProbeResult>>())
  useEffect(() => {
    if (!runtimeReady || !isDesktop || useMock) return
    const setTray = clientRef.current.setRunInTray
    if (!setTray) return
    let active = true
    void setTray(runInTray, tr('Mở CrocCoc'), tr('Thoát')).then(ok => {
      if (!active) return
      setTrayStatus(runInTray && !ok ? tr('Không thể bật chạy nền trong khay hệ thống.') : '')
    }).catch(() => {
      if (active) setTrayStatus(runInTray ? tr('Không thể bật chạy nền trong khay hệ thống.') : '')
    })
    return () => { active = false }
  }, [runtimeReady, isDesktop, useMock, runInTray, language])
  const mainRef = useRef<HTMLElement>(null)
  const previousRoute = useRef(route)

  const recordSession = (transferID: string, state: string, code = '') => {
    const meta = sessionMetaRef.current.get(transferID)
    if (!meta) return
    const sampleCode = meta.mock ? code : ''
    const timeStr = new Date().toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
    setSessions(prev => {
      const existingIdx = prev.findIndex(session => session.id === transferID && session.mock === meta.mock)
      const statusText = STATE_LABELS[state as keyof typeof STATE_LABELS] || state
      if (existingIdx >= 0) {
        const copy = [...prev]
        copy[existingIdx] = { ...copy[existingIdx], code: sampleCode || copy[existingIdx].code, status: state, statusText }
        return copy
      }
      return [{
        id: transferID, direction: meta.direction, mock: meta.mock, label: meta.label,
        code: sampleCode, timestamp: timeStr, status: state, statusText, at: new Date().toISOString(),
      }, ...prev].slice(0, 100)
    })
  }

  useEffect(() => {
    saveHistory(window.localStorage, sessions.filter(item => !item.mock && item.at).map(item => ({
      id: item.id, direction: item.direction, label: item.label, at: item.at as string, status: item.status,
    })))
  }, [sessions])

  const clearFinishedHistory = () => {
    setSessions(prev => prev.filter(item => !item.restored && !isFinishedState(item.status)))
  }

  async function refreshResumeSessions() {
    const listResumeSessions = clientRef.current.listResumeSessions
    if (!isDesktop || useMock || !listResumeSessions) {
      setResumeSessions([])
      setResumeError('')
      return
    }
    try {
      const available = await listResumeSessions()
      setResumeSessions(Array.isArray(available) ? available : [])
      setResumeError('')
    } catch {
      setResumeError(tr('Không thể đọc danh sách phiên có thể tiếp tục.'))
    }
  }

  const applyTrackedUpdate = (next: TransferUpdate | undefined) => {
    if (!next?.transferID) return
    const current = transferUpdatesRef.current.get(next.transferID)
    const accepted = acceptTransferUpdate(current, next)
    if (accepted === current) return
    transferUpdatesRef.current.set(next.transferID, accepted)
    const terminalIDs = [...transferUpdatesRef.current.values()]
      .filter(item => !isRunning(item.state))
      .map(item => item.transferID)
    while (terminalIDs.length > 32) {
      const oldest = terminalIDs.shift()!
      if (oldest === selectedTransferIDRef.current) continue
      transferUpdatesRef.current.delete(oldest)
      snapshotFailuresRef.current.delete(oldest)
      sessionMetaRef.current.delete(oldest)
    }
    setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))

    if (selectedTransferIDRef.current === next.transferID) {
      setUpdate(accepted)
      setTrackingLost(false)
      setBackendMissing(false)
      setTrackingError('')
      setForceResetAvailable(false)
      setAppError(previous => previous === SNAPSHOT_LOST_TRACKING_MESSAGE ? '' : previous)
      if (accepted.connectionCode) setConnectionCode(accepted.connectionCode)
      else if (accepted.state !== 'WAITING_FOR_PEER' && accepted.state !== 'PREPARING') setConnectionCode('')
    }

    recordSession(next.transferID, accepted.state, accepted.connectionCode)
    if (accepted.state === 'COMPLETED' || accepted.state === 'FAILED' || accepted.state === 'CANCELLED') {
      const list = clientRef.current.listResumeSessions
      if (list) void list().then(items => setResumeSessions(Array.isArray(items) ? items : [])).catch(() => {})
    }
  }

  const selectTransfer = (transferID: string) => {
    const selected = transferUpdatesRef.current.get(transferID)
    if (!selected) return
    selectedTransferIDRef.current = transferID
    setSelectedTransferID(transferID)
    setUpdate(selected)
    setConnectionCode(selected.connectionCode || '')
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setDecisionError('')
    const meta = sessionMetaRef.current.get(transferID)
    if (meta) window.location.hash = meta.direction === 'send' ? 'gui' : 'nhan'
  }

  // Device transfers start without a form. They keep running in the background,
  // so they never replace the session that a form shows.
  const registerStarted = (started: StartedTransfer) => {
    const { transferID, direction, peerID, peerName, route } = started
    sessionMetaRef.current.set(transferID, {
      direction, peerID, peerName, route, mock: false,
      label: direction === 'send' ? tr(`Gửi tới ${peerName}`) : tr(`Nhận từ ${peerName}`),
    })
    if (!transferUpdatesRef.current.has(transferID)) {
      transferUpdatesRef.current.set(transferID, { transferID, state: 'PREPARING' })
    }
    setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))
    recordSession(transferID, transferUpdatesRef.current.get(transferID)!.state)
  }

  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(() => setToast(''), 5000)
    return () => window.clearTimeout(timer)
  }, [toast])

  // Identify runtime environment and active client
  useEffect(() => {
    let disposed = false
    const desktop = getDesktopClient()
    setRuntimeReady(false)
    setCrocInfo(undefined)
    setHasDesktopRuntime(Boolean(desktop))
    const host = window as Window & { go?: unknown; runtime?: unknown }
    const mode = resolveRuntimeMode(Boolean(desktop), Boolean(host.go || host.runtime), import.meta.env.DEV, useMock)
    if (mode === 'unavailable') {
      setIsDesktop(true)
      setCrocInfo({ available: false, message: tr('ENGINE_UNAVAILABLE: Thiếu kết nối Wails IPC.') })
      setAppError(tr('Không thể kết nối ứng dụng desktop. Hãy mở lại CrocCoc.'))
      return
    }
    if (desktop && mode === 'desktop') {
      setIsDesktop(true)
      clientRef.current = desktop
      desktop.getCrocInfo().then(
        (info) => {
          if (disposed) return
          setCrocInfo(info)
          setRuntimeReady(info.available)
        },
        () => {
          if (disposed) return
          setCrocInfo({ available: false, message: tr('Không thể kết nối Croc engine.') })
        },
      )
    } else {
      setIsDesktop(false)
      clientRef.current = mockClient
      mockClient.getCrocInfo().then((info) => {
        if (disposed) return
        setCrocInfo(info)
        setRuntimeReady(true)
      }, () => {
        if (!disposed) setAppError(tr('Không thể khởi tạo bản xem trước.'))
      })
    }

    // Subscribe to transfer events
    const unsubscribe = clientRef.current.subscribe((event) => {
      if (!disposed) applyTrackedUpdate(event)
    })

    return () => {
      disposed = true
      unsubscribe()
    }
  }, [useMock, mockClient])

  useEffect(() => {
    if (!runtimeReady) return
    let active = true
    const client = clientRef.current
    // An event that arrives while the first answers load is newer than they are.
    let devicesLive = false
    let queueLive = false
    const refreshMeta = async () => {
      const [id, list, lan, policy, items, texts, started] = await Promise.all([
        client.getDeviceIdentity?.().catch(() => undefined),
        client.listDevices?.().catch(() => undefined),
        client.getLANDiscovery?.().catch(() => undefined),
        client.getRuntimePolicy?.().catch(() => undefined),
        client.getSendQueue?.().catch(() => undefined),
        client.getInbox?.().catch(() => undefined),
        client.getStartedTransfers?.().catch(() => undefined),
      ])
      if (!active) return
      if (id) setDeviceIdentity(id)
      if (list && !devicesLive) setDevices(list)
      if (lan) setLanSnapshot(lan)
      if (policy) {
        savedPolicyRef.current = policy
        setRuntimePolicy(policy)
      }
      if (items && !queueLive) setQueue(items)
      if (texts) setInbox(previous => [...previous.filter(item => !texts.some(text => text.id === item.id)), ...texts])
      started?.forEach(registerStarted)
    }
    const on = client.subscribeEvent
    const stops = on ? [
      on('devices:update', list => { devicesLive = true; setDevices(list) }),
      on('queue:update', items => { queueLive = true; setQueue(items) }),
      on('transfer:started', registerStarted),
      on('inbox:text', item => setInbox(previous => [item, ...previous.filter(old => old.id !== item.id)])),
      on('find:ring', event => setFindingName(event.active ? event.name ?? '' : undefined)),
      on('finish:countdown', event => setCountdown(event.active ? event : undefined)),
      on('watch:queued', item => setToast(tr(`Thư mục tự gửi: đã xếp hàng ${item.label}`))),
      on('watch:failed', reason => setAppError(describeTransferError(reason, tr('Thư mục tự gửi không gửi được tệp mới. Hãy kiểm tra thiết bị nhận trong Cài đặt.')))),
    ] : []
    void refreshMeta()
    if (isDesktop && !useMock) void refreshResumeSessions()
    const timer = window.setInterval(() => {
      if (client.getLANDiscovery) void client.getLANDiscovery().then(next => { if (active) setLanSnapshot(next) }).catch(() => {})
    }, 5000)
    return () => { active = false; window.clearInterval(timer); stops.forEach(stop => stop()) }
  }, [runtimeReady, isDesktop, useMock])

  useEffect(() => {
    if (runtimeReady) void clientRef.current.getReceiveDir?.().then(setDefaultReceiveDir).catch(() => undefined)
  }, [runtimeReady, runtimePolicy?.defaultReceiveDir])

  const state = update?.state ?? 'IDLE'
  const anyTransferRunning = Object.values(transferUpdates).some(item => isRunning(item.state))
  const transferBusy = !canToggleMockMode(pending, anyTransferRunning ? 'TRANSFERRING' : 'IDLE')
  const busy = !runtimeReady || pending || installingUpdate

  useEffect(() => {
    if (!runtimeReady || !isDesktop || useMock || !autoCheck || !storeVerification.result || isPackagedApp) return
    return scheduleUpdateChecks(() => checkForUpdate(true))
  }, [runtimeReady, isDesktop, useMock, autoCheck, storeVerification.result, isPackagedApp])

  async function prepareRelease(version: string) {
    if (isPackagedApp) {
      setUpdatePreparation(isStorePackage
        ? tr('Bản Microsoft Store được cập nhật tự động qua Microsoft Store.')
        : tr('Gói MSIX này phải được cập nhật qua nguồn quản lý gói đã cài đặt ứng dụng.'))
      return
    }
    if (!version || busy || transferBusy || preparingUpdate.current) return
    const prepare = clientRef.current.prepareUpdate
    if (!prepare) {
      setUpdatePreparation(tr('Bộ tải bản cập nhật chưa khả dụng.'))
      return
    }
    preparingUpdate.current = true
    setUpdatePreparation(tr('Đang tải và xác minh bản cập nhật…'))
    try {
      const result = await prepare(version)
      if (result.state === 'managed_by_store') {
        setUpdatePreparation(tr('Bản Microsoft Store được cập nhật tự động qua Microsoft Store.'))
      } else if (result.state === 'ready' && result.version === version) {
        setInstallableVersion(result.canInstall ? version : '')
        setUpdatePreparation(result.canInstall
          ? tr('Bản cập nhật đã sẵn sàng. Ứng dụng sẽ khởi động lại sau khi cài.')
          : tr('Gói đã xác minh. Tự cài đặt đang chờ nghiệm thu Windows.'))
      } else if (result.state === 'unconfigured') {
        setUpdatePreparation(tr('Chưa cấu hình khóa ký phát hành. Chỉ thông báo bản mới; không tự tải hoặc chạy gói chưa xác minh.'))
      } else {
        attemptedUpdate.current = ''
        setUpdatePreparation(tr('Chưa thể chuẩn bị cập nhật khi phiên truyền còn hoạt động.'))
      }
    } catch {
      setUpdatePreparation(tr('Không thể tải hoặc xác minh bản cập nhật. Có thể thử lại trong phần thông tin phiên bản.'))
    } finally {
      preparingUpdate.current = false
    }
  }

  async function installPreparedUpdate() {
    if (isPackagedApp || busy || transferBusy || installingUpdate || installableVersion !== releaseVersion || !clientRef.current.applyUpdate) return
    if (!window.confirm(tr('Cập nhật CrocCoc và khởi động lại?'))) return
    setInstallingUpdate(true)
    try {
      await clientRef.current.applyUpdate(releaseVersion)
    } catch {
      setInstallingUpdate(false)
      setUpdatePreparation(tr('Không thể bắt đầu cập nhật. Phiên bản hiện tại vẫn được giữ.'))
    }
  }

  useEffect(() => {
    const attemptKey = releaseVersion + ':' + releaseCheckEpoch
    if (!isDesktop || useMock || isPackagedApp || !storeVerification.result || busy || transferBusy || !autoDownload || !releaseAvailable || !releaseVersion ||
      attemptedUpdate.current === attemptKey || preparingUpdate.current) return
    attemptedUpdate.current = attemptKey
    void prepareRelease(releaseVersion)
  }, [isDesktop, useMock, isPackagedApp, storeVerification.result, busy, transferBusy, autoDownload, releaseAvailable, releaseVersion, releaseCheckEpoch])

  useEffect(() => {
    if (route !== 'tin-cay') setPairingRequested(false)
  }, [route])

  const historyDays = runtimePolicy?.historyRetentionDays
  useEffect(() => {
    if (!historyDays) return
    const cutoff = Date.now() - historyDays * 86_400_000
    setSessions(previous => {
      const kept = previous.filter(item => !item.at || Date.parse(item.at) >= cutoff)
      return kept.length === previous.length ? previous : kept
    })
  }, [historyDays])

  const activeRoute = sessionMetaRef.current.get(selectedTransferID || '')?.direction === 'receive' ? 'nhan' : 'gui'
  const activeTransferID = update?.transferID
  const activeRunning = Boolean(activeTransferID && isRunning(state))
  const displayedError = trackingError || appError

  useEffect(() => {
    const handleHash = () => {
      const hash = window.location.hash.slice(1)
      const nextRoute: AppRoute = hash === 'gui' || hash === 'nhan' || hash === 'phien' || hash === 'tin-cay' || hash === 'engine' ? hash : 'home'
      setRoute(nextRoute)
    }
    handleHash()
    window.addEventListener('hashchange', handleHash)
    return () => window.removeEventListener('hashchange', handleHash)
  }, [])

  useEffect(() => {
    const heading = mainRef.current?.querySelector<HTMLElement>(`#${route} .intro h1`)
    if (!heading) return
    document.title = `CrocCoc — ${heading.textContent}`
    if (previousRoute.current !== route) {
      previousRoute.current = route
      heading.focus({ preventScroll: true })
      mainRef.current?.scrollTo({ top: 0, behavior: 'auto' })
    }
  }, [route, language])

  const changeRoute = (nextRoute: AppRoute) => {
    window.location.hash = nextRoute
  }

  // The send screen is always mounted, so it takes input from every screen.
  const sendInputs = useRef(new Set<(input: SendInput) => void>())
  const subscribeSendInput = useCallback((handler: (input: SendInput) => void) => {
    sendInputs.current.add(handler)
    return () => { sendInputs.current.delete(handler) }
  }, [])
  const openSend = (input?: SendInput) => {
    if (input) {
      startOver()
      sendInputs.current.forEach(handler => handler(input))
    }
    changeRoute('gui')
  }

  const refreshDevices = async () => {
    const list = await clientRef.current.listDevices?.().catch(() => undefined)
    if (list) setDevices(list)
  }

  const handleSendToDevices = async (deviceIDs: string[], paths: string[], zip: boolean) => {
    const send = clientRef.current.sendToDevices
    if (!send) throw new Error('NOT_INTEGRATED')
    const item = await send(deviceIDs, paths, zip)
    const online = devices.some(device => deviceIDs.includes(device.deviceID) && device.online)
    setToast(online ? tr(`Đang gửi ${item.label}`) : tr(`Đã xếp hàng ${item.label}. Tệp tự gửi khi thiết bị trực tuyến.`))
  }

  const reportError = (fallback: string) => (err: unknown) => setAppError(describeTransferError(err, fallback))

  const pickAndSend = async (deviceID: string) => {
    if (!clientRef.current.selectPaths) return openSend()
    const paths = await clientRef.current.selectPaths('sendFiles')
    if (paths.length > 0) await handleSendToDevices([deviceID], paths, runtimePolicy?.smartZip ?? false)
  }

  const pickAndOpenSend = async (kind: 'sendFiles' | 'sendDirectory') => {
    if (!clientRef.current.selectPaths) return openSend()
    const paths = await clientRef.current.selectPaths(kind)
    if (paths.length > 0) openSend({ paths })
  }

  const sendDeviceText = async (deviceID: string, kind: InboxItem['kind'], body: string) => {
    if (!clientRef.current.sendTextToDevice) throw new Error('NOT_INTEGRATED')
    await clientRef.current.sendTextToDevice(deviceID, kind, body)
    setToast(tr(`Đã gửi văn bản tới ${devices.find(device => device.deviceID === deviceID)?.displayName ?? ''}`))
  }

  const handleSendText = async (deviceIDs: string[], kind: TextKind, body: string) => {
    if (deviceIDs.length > 0) {
      await Promise.all(deviceIDs.map(id => sendDeviceText(id, kind === 'url' ? 'url' : 'text', body)))
      return
    }
    if (!clientRef.current.sendTextPayload) throw new Error('NOT_INTEGRATED')
    await beginTransfer(() => clientRef.current.sendTextPayload!(kind, '', body), tr('Lỗi khi bắt đầu phiên gửi.'), 'send', tr('Gửi văn bản'))
  }

  const findDevice = async (deviceID: string) => {
    try {
      await clientRef.current.findDevice?.(deviceID)
      setToast(tr(`${devices.find(device => device.deviceID === deviceID)?.displayName ?? ''} đang phát âm thanh.`))
    } catch (err) {
      reportError(tr('Không gọi được thiết bị.'))(err)
    }
  }

  // A drop on a device card sends at once. Any other drop, and the Explorer
  // menu, opens the send screen with the files.
  const handleDrop = (paths: string[], x?: number, y?: number) => {
    if (installingUpdate) return
    const card = x === undefined || y === undefined ? null : document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-device-id]')
    if (card?.dataset.deviceId) {
      void handleSendToDevices([card.dataset.deviceId], paths, runtimePolicy?.smartZip ?? false).catch(reportError(tr('Không thể gửi tới thiết bị.')))
    } else {
      openSend({ paths })
    }
  }
  const dropHandler = useRef(handleDrop)
  dropHandler.current = handleDrop
  const subscribeFileDrop = clientRef.current.subscribeFileDrop
  useEffect(() => {
    if (!runtimeReady || !subscribeFileDrop) return
    return subscribeFileDrop((paths, x, y) => dropHandler.current(paths, x, y))
  }, [runtimeReady, subscribeFileDrop])

  const handlePaste = (event: ClipboardEvent) => {
    const data = event.clipboardData
    if (!data || installingUpdate || document.querySelector('[role="dialog"]')) return
    const hasFiles = data.types.includes('Files')
    if (!hasFiles && (event.target as HTMLElement | null)?.closest?.('input, textarea')) return
    const image = Array.from(data.files).find(file => file.type.startsWith('image/'))
    const text = data.getData('text/plain')
    if (!hasFiles && !text.trim()) return
    event.preventDefault()
    const run = async () => {
      if (hasFiles) {
        const paths = (await clientRef.current.pasteFiles?.()) ?? []
        if (paths.length > 0) openSend({ paths })
        else if (image && clientRef.current.stagePastedImage) openSend({ paths: [await clientRef.current.stagePastedImage(await readBase64(image))] })
        return
      }
      const code = findConnectionCode(text)
      if (code) handleQuickReceiveCode(code)
      else openSend({ text })
    }
    void run().catch(reportError(tr('Không dán được nội dung này.')))
  }
  const pasteHandler = useRef(handlePaste)
  pasteHandler.current = handlePaste
  useEffect(() => {
    if (!runtimeReady) return
    const listener = (event: ClipboardEvent) => pasteHandler.current(event)
    document.addEventListener('paste', listener)
    return () => document.removeEventListener('paste', listener)
  }, [runtimeReady])

  const handleResumeTransfer = async (resumeSession: ResumeSessionSummary) => {
    if (!clientRef.current.resumeTransfer) {
      setAppError(tr('Engine hiện tại chưa hỗ trợ khôi phục phiên đã lưu.'))
      return
    }
    setResumingTransferID(resumeSession.transferID)
    const previous = transferUpdatesRef.current.get(resumeSession.transferID)
    transferUpdatesRef.current.delete(resumeSession.transferID)
    snapshotFailuresRef.current.delete(resumeSession.transferID)
    setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))
    try {
      await beginTransfer(
        () => clientRef.current.resumeTransfer!(resumeSession.transferID),
        tr('Không thể khôi phục phiên truyền đã lưu.'),
        resumeSession.role,
        resumeSession.role === 'send'
          ? tr(`Tiếp tục gửi ${resumeSession.fileCount} mục`)
          : tr(`Tiếp tục nhận ${resumeSession.fileCount} mục`),
      )
      changeRoute(resumeSession.role === 'send' ? 'gui' : 'nhan')
    } catch {
      if (previous && !transferUpdatesRef.current.has(resumeSession.transferID)) {
        transferUpdatesRef.current.set(resumeSession.transferID, previous)
        setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))
      }
      // beginTransfer already presents the native error without exposing secrets.
    } finally {
      setResumingTransferID('')
      await refreshResumeSessions()
    }
  }

  const probeSnapshot = (
    transferID: string,
    allowWhenLost = false,
  ): Promise<SnapshotProbeResult> => {
    const noChange: SnapshotProbeResult = { lost: false, backendMissing: false }
    const inFlight = snapshotInFlightRef.current.get(transferID)
    if (inFlight) return inFlight
    const getSnapshot = clientRef.current.getTransferSnapshot
    if (!getSnapshot) return Promise.resolve(noChange)
    const before = transferUpdatesRef.current.get(transferID)
    if (!before || !isRunning(before.state)) return Promise.resolve(noChange)
    const previousFailures = snapshotFailuresRef.current.get(transferID) || 0
    if (previousFailures >= MAX_SNAPSHOT_RETRIES && !allowWhenLost) return Promise.resolve(noChange)

    const promise = (async (): Promise<SnapshotProbeResult> => {
      let snapshot: TransferUpdate | null
      try {
        snapshot = await getSnapshot(transferID)
      } catch {
        const failures = previousFailures + 1
        snapshotFailuresRef.current.set(transferID, failures)
        if (failures >= MAX_SNAPSHOT_RETRIES && selectedTransferIDRef.current === transferID) {
          setTrackingLost(true)
          setBackendMissing(false)
          setTrackingError(SNAPSHOT_LOST_TRACKING_MESSAGE)
          return { lost: true, backendMissing: false }
        }
        return noChange
      }

      const latest = transferUpdatesRef.current.get(transferID)
      if (snapshot === null) {
        // A newer event received while the snapshot call was in flight wins.
        if (latest && latest !== before && (!isRunning(latest.state) || (latest.revision ?? 0) > (before.revision ?? 0))) {
          return noChange
        }
        if (latest && isRunning(latest.state) && selectedTransferIDRef.current === transferID) {
          setTrackingLost(true)
          setBackendMissing(true)
          setForceResetAvailable(true)
          setTrackingError(tr('Backend không còn lưu phiên này; chưa xác định truyền thành công hay thất bại. Hãy kiểm tra thư mục gửi/nhận trước khi đặt lại giao diện.'))
          return { lost: true, backendMissing: true }
        }
        return noChange
      }

      snapshotFailuresRef.current.delete(transferID)
      applyTrackedUpdate(snapshot)
      return noChange
    })()
    snapshotInFlightRef.current.set(transferID, promise)
    void promise.finally(() => {
      if (snapshotInFlightRef.current.get(transferID) === promise) snapshotInFlightRef.current.delete(transferID)
    })
    return promise
  }

  useEffect(() => {
    const activeIDs = Object.values(transferUpdates).filter(item => isRunning(item.state)).map(item => item.transferID)
    if (activeIDs.length === 0 || !clientRef.current.getTransferSnapshot) return
    const poll = () => activeIDs.forEach(id => { void probeSnapshot(id, false) })
    const handleFocusOrVisible = () => {
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return
      activeIDs.forEach(id => { void probeSnapshot(id, true) })
    }
    const timer = setInterval(poll, SNAPSHOT_POLL_INTERVAL_MS)
    window.addEventListener('focus', handleFocusOrVisible)
    document.addEventListener('visibilitychange', handleFocusOrVisible)
    return () => {
      clearInterval(timer)
      window.removeEventListener('focus', handleFocusOrVisible)
      document.removeEventListener('visibilitychange', handleFocusOrVisible)
    }
  }, [transferUpdates])

  const beginTransfer = async (
    request: () => Promise<string>,
    fallbackError: string,
    direction: 'send' | 'receive',
    label: string,
    destination?: string,
  ) => {
    if (!runtimeReady || installingUpdate || pendingStartsRef.current >= 4) {
      throw new Error(tr('Chưa sẵn sàng bắt đầu phiên truyền hoặc đã đạt giới hạn chuẩn bị.'))
    }
    pendingStartsRef.current++
    setPending(true)
    setDecisionError('')
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setAppError('')
    try {
      const transferID = await request()
      sessionMetaRef.current.set(transferID, { direction, label, mock: !isDesktop, destination })
      let started = transferUpdatesRef.current.get(transferID)
      if (!started) {
        started = { transferID, state: 'PREPARING' }
        transferUpdatesRef.current.set(transferID, started)
        setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))
      }
      selectedTransferIDRef.current = transferID
      setSelectedTransferID(transferID)
      setUpdate(started)
      setConnectionCode(started.connectionCode || '')
      recordSession(transferID, started.state, started.connectionCode)
      void probeSnapshot(transferID, false)
    } catch (err) {
      setAppError(describeTransferError(err, fallbackError))
      throw err
    } finally {
      pendingStartsRef.current = Math.max(0, pendingStartsRef.current - 1)
      setPending(pendingStartsRef.current > 0)
    }
  }

  const handleStartSend = (paths: string[], zip: boolean) =>
    beginTransfer(
      async () => clientRef.current.startSend(
        zip && clientRef.current.prepareSmartZip ? [(await clientRef.current.prepareSmartZip(paths)).path] : paths,
      ),
      tr('Lỗi khi bắt đầu phiên gửi.'),
      'send',
      tr(`Gửi ${paths.length} mục`),
    )

  const handleStartReceive = (code: string, outputDir: string) =>
    beginTransfer(
      () => clientRef.current.startReceive(code, outputDir),
      tr('Lỗi khi bắt đầu phiên nhận.'),
      'receive',
      tr('Nhận tệp'),
      outputDir,
    )

  const handleSelectPaths = (kind: 'sendFiles' | 'sendDirectory' | 'receiveDirectory') => {
    const selectPaths = clientRef.current.selectPaths
    if (!selectPaths) return Promise.reject(new Error(tr('Không có hộp thoại chọn đường dẫn của desktop.')))
    return selectPaths(kind)
  }

  const handleCopySendCode = async () => {
    if (!update?.transferID || !clientRef.current.copySendCode) {
      throw new Error(tr('COPY_UNSAFE: không thể sao chép mã an toàn trên thiết bị này.'))
    }
    await clientRef.current.copySendCode(update.transferID)
  }

  const handleShareSendCode = async (channel: 'email' | 'zalo' | 'messenger') => {
    if (!update?.transferID || !clientRef.current.shareSendCode) {
      throw new Error(tr('COPY_UNSAFE: không thể chia sẻ mã an toàn trên thiết bị này.'))
    }
    await clientRef.current.shareSendCode(update.transferID, channel)
  }

  const handleCancel = async (transferID = update?.transferID) => {
    if (!transferID) return
    const before = transferUpdatesRef.current.get(transferID)
    if (!before || before.state === 'FINALIZING' || before.state === 'CANCELLING') return
    let issue = ''
    try {
      const accepted = await clientRef.current.cancelTransfer(transferID)
      if (!accepted) issue = tr('Backend không chấp nhận yêu cầu hủy phiên.')
    } catch (err) {
      issue = describeTransferError(err, tr('Không thể hủy phiên.'))
    }
    await probeSnapshot(transferID, true)
    const current = transferUpdatesRef.current.get(transferID)
    if (issue && current && isRunning(current.state)) setAppError(issue)
  }

  const handleDecideReceive = async (offered: TransferUpdate, accept: boolean, paths?: string[]) => {
    if (!offered.receiveOffer || decisionInFlight.current) return
    const id = offered.transferID
    const offerID = offered.receiveOffer.offerID
    decisionInFlight.current = true
    setDecisionPending(true)
    setDecisionError('')
    try {
      if (!clientRef.current.decideReceive) throw new Error(tr('Không có kết nối xác nhận phiên nhận.'))
      const accepted = accept && paths !== undefined
        ? await (clientRef.current.decideReceiveSelected
          ? clientRef.current.decideReceiveSelected(id, offerID, paths)
          : Promise.reject(new Error(tr('Engine chưa hỗ trợ nhận tệp có chọn lọc.'))))
        : await clientRef.current.decideReceive(id, offerID, accept)
      if (!accepted) throw new Error(tr('Backend không chấp nhận quyết định. Hãy kiểm tra trạng thái phiên.'))
    } catch (err) {
      const current = transferUpdatesRef.current.get(id)
      if (current?.state === 'AWAITING_ACCEPTANCE' && current.receiveOffer?.offerID === offerID) {
        setDecisionError(describeTransferError(err, tr('Không thể gửi quyết định xác nhận.')))
      }
    } finally {
      try {
        if (transferUpdatesRef.current.has(id)) await probeSnapshot(id, true)
      } finally {
        decisionInFlight.current = false
        setDecisionPending(false)
      }
    }
  }

  const handleCancelLostTransfer = async () => {
    if (!activeTransferID) return
    const transferID = activeTransferID
    let cancelIssue = ''
    try {
      const requested = await clientRef.current.cancelTransfer(transferID)
      if (!requested) cancelIssue = tr('Backend không chấp nhận yêu cầu hủy (phiên đã kết thúc, đang công bố hoặc không còn trong RAM).')
    } catch (err) {
      cancelIssue = describeTransferError(err, tr('Không thể gửi yêu cầu hủy phiên.'))
    }
    const probe = await probeSnapshot(transferID, true)
    const current = transferUpdatesRef.current.get(transferID)
    const stillLost = !probe.backendMissing && Boolean(current && isRunning(current.state)) &&
      (snapshotFailuresRef.current.get(transferID) || 0) >= MAX_SNAPSHOT_RETRIES
    if (cancelIssue && stillLost) {
      setTrackingError(cancelIssue)
      setForceResetAvailable(true)
    } else if (cancelIssue && !probe.backendMissing && current && isRunning(current.state)) {
      setTrackingError(cancelIssue)
    }
  }

  const openPage = (url: string) => {
    // Never navigate the privileged desktop WebView to an external page.
    const host = window as Window & { go?: unknown; runtime?: { BrowserOpenURL?: (url: string) => void } }
    if (isDesktop || hasDesktopRuntime || host.go || host.runtime) {
      if (typeof host.runtime?.BrowserOpenURL !== 'function') {
        setDiagnosticsMessage(tr('Không thể mở trình duyệt. Hãy truy cập địa chỉ chính thức thủ công.'))
        return
      }
      host.runtime.BrowserOpenURL(url)
    } else {
      window.open(url, '_blank', 'noopener,noreferrer')
    }
  }

  const copyDiagnostics = async () => {
    // An explicit allowlist; never include raw engine messages, relay labels,
    // file paths, connection codes, transfer IDs, or environment variables.
    const engineVersion = crocInfo?.version
    const safeVersion = engineVersion && /^v?\d+\.\d+\.\d+$/.test(engineVersion) ? engineVersion : 'unknown'
    const diagnostics = [
      'CrocCoc ' + packageInfo.version,
      'Runtime: ' + (isDesktop ? 'desktop' : 'development mock'),
      'Engine available: ' + Boolean(isDesktop && crocInfo?.available),
      'Engine version: ' + safeVersion,
      'Transfer state: ' + state,
    ].join('\n')
    try {
      await navigator.clipboard.writeText(diagnostics)
      setDiagnosticsMessage(tr('Đã sao chép thông tin chẩn đoán, không chứa mã hoặc đường dẫn tệp.'))
    } catch {
      setDiagnosticsMessage(tr('Không thể sao chép thông tin chẩn đoán.'))
    }
  }

  const deselectTransfer = () => {
    selectedTransferIDRef.current = undefined
    setSelectedTransferID(undefined)
    setUpdate(undefined)
    setConnectionCode('')
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setDecisionError('')
  }

  const handleReset = (force = false) => {
    if (activeRunning && !(force && trackingLost && forceResetAvailable)) {
      setAppError(tr('Phiên truyền vẫn có thể đang chạy. Hãy hủy phiên và chờ xác nhận trước khi đặt lại.'))
      return
    }
    if (activeTransferID) snapshotInFlightRef.current.delete(activeTransferID)
    deselectTransfer()
    setAppError(
      force && !backendMissing
        ? tr('Chỉ đặt lại giao diện, chưa xác nhận backend đã dừng. Phiên mới có thể bị từ chối khi đủ giới hạn phiên; hãy kiểm tra lại engine trước khi thử.')
        : '',
    )
  }

  /** Frees the form. A running session keeps going and stays in Activity. */
  const startOver = () => {
    if (activeRunning) deselectTransfer()
    else handleReset()
  }

  const openReceived = clientRef.current.openReceivedFolder
    ? (transferID: string) => void clientRef.current.openReceivedFolder!(transferID).catch(reportError(tr('Không mở được thư mục nhận.')))
    : undefined

  const runningUpdates = Object.values(transferUpdates).filter(item => isRunning(item.state))
  const activeCount = runningUpdates.length
  const waitingItems = openQueueItems(queue).filter(item => item.state !== 'sending').length
  const infoOf = (transferID: string) => sessionMetaRef.current.get(transferID)
  const progressOf = (deviceID: string) => runningUpdates.find(item => infoOf(item.transferID)?.peerID === deviceID)
  const runningCards = runningUpdates.length > 0 && (
    <ActiveTransfers updates={runningUpdates} infoOf={infoOf} onOpen={selectTransfer} onCancel={id => void handleCancel(id)} />
  )

  // Offers of devices that receive automatically are answered by the backend, so
  // the dialog waits a moment for them.
  const waitingOffer = runningUpdates.find(item => item.state === 'AWAITING_ACCEPTANCE' && item.receiveOffer)
  const waitingOfferID = waitingOffer?.receiveOffer?.offerID ?? ''
  const [shownOfferID, setShownOfferID] = useState('')
  useEffect(() => {
    if (!waitingOffer || !waitingOfferID) return
    setDecisionError('')
    const sender = devices.find(device => device.deviceID === infoOf(waitingOffer.transferID)?.peerID)
    const timer = window.setTimeout(() => setShownOfferID(waitingOfferID), sender?.permissions.autoReceive ? 900 : 0)
    return () => window.clearTimeout(timer)
  }, [waitingOfferID])

  // Settings are saved as a whole, so each change waits for the one before it
  // and starts from its result.
  const savePolicy = (change: Partial<RuntimePolicy>) => {
    const saving = policySaveRef.current.then(async () => {
      const saved = await clientRef.current.setRuntimePolicy!({ ...savedPolicyRef.current!, ...change })
      savedPolicyRef.current = saved
      setRuntimePolicy(saved)
    })
    policySaveRef.current = saving.catch(() => undefined)
    return saving
  }

  const handleLanChange = async (enabled: boolean) => {
    const client = clientRef.current
    await client.setLANDiscoveryEnabled?.(enabled)
    if (runtimePolicy && runtimePolicy.autoDiscovery !== enabled && client.setRuntimePolicy) {
      await savePolicy({ autoDiscovery: enabled })
    }
    if (client.getLANDiscovery) setLanSnapshot(await client.getLANDiscovery())
  }

  const openPairing = () => {
    setPairingRequested(true)
    changeRoute('tin-cay')
  }

  const handleVisibilityChange = async (mode: VisibilityMode) => {
    const setVis = clientRef.current.setVisibilityMode
    if (!setVis) return
    try {
      const next = await setVis(mode)
      setDeviceIdentity(next)
      if (clientRef.current.getLANDiscovery) {
        setLanSnapshot(await clientRef.current.getLANDiscovery())
      }
    } catch {
      setAppError(tr('Không thể thay đổi chế độ hiển thị.'))
    }
  }

  const handleQuickReceiveCode = (code: string) => {
    setPendingHomeCode(code)
    changeRoute('nhan')
  }

  return (
    <div className="shell">
      {/* SVG Symbols Sprite */}
      <svg className="symbols" xmlns="http://www.w3.org/2000/svg" aria-hidden="true" width="0" height="0">
        <symbol id="i-home" viewBox="0 0 24 24">
          <path d="M3 11.5 12 4l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1v-8.5Z" />
        </symbol>
        <symbol id="i-transfers" viewBox="0 0 24 24">
          <path d="M7 4v14m-3-3 3 3 3-3M17 20V6m-3 3 3-3 3 3" />
        </symbol>
        <symbol id="i-settings" viewBox="0 0 24 24">
          <circle cx="12" cy="12" r="3" />
          <path d="M12 2v3m0 14v3M2 12h3m14 0h3m-3.2-6.8-2.1 2.1M7.3 16.7l-2.1 2.1m13.6 0-2.1-2.1M7.3 7.3 5.2 5.2" />
        </symbol>
        <symbol id="i-laptop" viewBox="0 0 24 24">
          <rect x="4" y="5" width="16" height="11" rx="2" />
          <path d="M2 19h20" />
        </symbol>
        <symbol id="i-phone" viewBox="0 0 24 24">
          <rect x="7" y="3" width="10" height="18" rx="2" />
          <path d="M11 18h2" />
        </symbol>
        <symbol id="i-wifi" viewBox="0 0 24 24">
          <path d="M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M12 19.5h.01" />
        </symbol>
        <symbol id="i-qr" viewBox="0 0 24 24">
          <rect x="3" y="3" width="7" height="7" rx="1" />
          <rect x="14" y="3" width="7" height="7" rx="1" />
          <rect x="3" y="14" width="7" height="7" rx="1" />
          <path d="M14 14h3v3h-3zM18 18h3v3h-3zM18 14h3M14 20h2" />
        </symbol>
        <symbol id="i-send" viewBox="0 0 24 24">
          <path d="M3 11.5 21 3l-5 18-4-7-9-2.5ZM12 14l4-5" />
        </symbol>
        <symbol id="i-receive" viewBox="0 0 24 24">
          <path d="M3 13h5l2 3h4l2-3h5M5 6h14l2 7v6H3v-6l2-7Z" />
        </symbol>
        <symbol id="i-history" viewBox="0 0 24 24">
          <path d="M3 12a9 9 0 1 1 2.7 6.4M3 5v7h7m2-5v5l3 2" />
        </symbol>
        <symbol id="i-engine" viewBox="0 0 24 24">
          <path d="M4 4h16v16H4zM8 9l3 3-3 3m5 0h3" />
        </symbol>
        <symbol id="i-file" viewBox="0 0 24 24">
          <path d="M6 3h8l4 4v14H6zM14 3v5h4M9 12h6m-6 4h6" />
        </symbol>
        <symbol id="i-folder" viewBox="0 0 24 24">
          <path d="M3 6h6l2 2h10v11H3z" />
        </symbol>
        <symbol id="i-chevron" viewBox="0 0 24 24">
          <path d="m9 5 7 7-7 7" />
        </symbol>
        <symbol id="i-arrow" viewBox="0 0 24 24">
          <path d="M4 12h15m-6-6 6 6-6 6" />
        </symbol>
        <symbol id="i-copy" viewBox="0 0 24 24">
          <rect x="8" y="8" width="12" height="12" rx="2" />
          <path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" />
        </symbol>
        <symbol id="i-upload" viewBox="0 0 24 24">
          <path d="M12 15V3m-5 5 5-5 5 5M4 15v5h16v-5" />
        </symbol>
        <symbol id="i-close" viewBox="0 0 24 24">
          <path d="m6 6 12 12M18 6 6 18" />
        </symbol>
        <symbol id="i-preview" viewBox="0 0 24 24">
          <path d="M2 12s3.6-6 10-6 10 6 10 6-3.6 6-10 6-10-6-10-6Z" />
          <circle cx="12" cy="12" r="2.5" />
        </symbol>
        <symbol id="i-sun" viewBox="0 0 24 24">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" />
        </symbol>
        <symbol id="i-moon" viewBox="0 0 24 24">
          <path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a8.5 8.5 0 1 0 11 11Z" />
        </symbol>
        <symbol id="i-shield" viewBox="0 0 24 24">
          <path d="M12 3 4 6v6c0 5 3.4 8.7 8 10 4.6-1.3 8-5 8-10V6l-8-3Z" />
          <path d="m9 12 2 2 4-4" />
        </symbol>
      </svg>

      {/* Topbar Header */}
      <Header
        deviceName={deviceIdentity?.displayName}
        crocInfo={crocInfo}
        isDesktop={isDesktop}
        themeMode={themeMode}
        resolvedTheme={resolvedTheme}
        onThemeChange={setThemeMode}
        onBrandClick={() => changeRoute('home')}
      />

      <div className="layout">
        {/* Sidebar Rail Navigation */}
        <SidebarRail
          activeRoute={route}
          onRouteChange={changeRoute}
          isMock={!isDesktop || useMock}
          crocAvailable={crocInfo?.available}
          visibility={deviceIdentity?.visibility}
          lanEnabled={lanSnapshot?.enabled}
          activeCount={activeCount}
          queueCount={waitingItems}
          version={packageInfo.version}
        />

        {/* Main Content Screens */}
        <main ref={mainRef}>
          {isDesktop && !useMock && releaseAvailable && releaseVersion !== dismissedVersion && (
            <aside className="panel top-alert" role="status" aria-live="polite" style={{ marginBottom: '12px' }}>
              <strong>{tr(`Đã có CrocCoc v${releaseVersion}`)}</strong>
              <p>{updatePreparation || tr('Có bản ổn định mới trên GitHub.')}</p>
              <div className="alert-actions">
                {installableVersion === releaseVersion && (
                  <button type="button" className="button primary" disabled={busy} onClick={() => void installPreparedUpdate()}>{tr('Cập nhật và khởi động lại')}</button>
                )}
                <button type="button" className="button secondary" onClick={() => openPage(RELEASES_URL)}>{tr('Xem bản phát hành')}</button>
                <button type="button" className="button secondary" onClick={() => setDismissedVersion(releaseVersion)}>{tr('Để sau')}</button>
              </div>
            </aside>
          )}
          {displayedError && (
            <div className="error-alert top-alert" role="alert">
              <span>{displayedError}</span>
              {trackingLost && activeTransferID ? (
                <div className="alert-actions">
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => {
                      void probeSnapshot(activeTransferID, true)
                    }}
                  >
                    {tr('Thử đồng bộ lại')}
                  </button>
                  {!backendMissing && (
                    <button
                      type="button"
                      className="button secondary"
                      onClick={() => void handleCancelLostTransfer()}
                    >
                      {tr('Yêu cầu hủy phiên')}
                    </button>
                  )}
                  {forceResetAvailable && (
                    <button
                      type="button"
                      className="button secondary"
                      onClick={() => handleReset(true)}
                    >
                      {backendMissing ? tr('Đặt lại giao diện') : tr('Buộc đặt lại giao diện')}
                    </button>
                  )}
                </div>
              ) : (
                <button
                  type="button"
                  className="btn-close-alert"
                  onClick={() => {
                    setAppError('')
                    setTrackingError('')
                  }}
                  aria-label={tr('Đóng thông báo lỗi')}
                >
                  ✕
                </button>
              )}
            </div>
          )}

          {route === 'home' && (
            <HomePanel
              identity={deviceIdentity}
              lanSnapshot={lanSnapshot}
              devices={devices}
              progressOf={progressOf}
              busy={busy}
              canDrop={Boolean(subscribeFileDrop)}
              onVisibilityChange={handleVisibilityChange}
              onPickFiles={() => void pickAndOpenSend('sendFiles').catch(reportError(tr('Không thể chọn đường dẫn.')))}
              onPickFolder={() => void pickAndOpenSend('sendDirectory').catch(reportError(tr('Không thể chọn đường dẫn.')))}
              onSendTo={id => void pickAndSend(id).catch(reportError(tr('Không thể gửi tới thiết bị.')))}
              onSendText={sendDeviceText}
              onFind={id => void findDevice(id)}
              onReceiveCode={handleQuickReceiveCode}
              onOpenPairing={openPairing}
              onEnableLan={clientRef.current.setLANDiscoveryEnabled ? () => handleLanChange(true).catch(reportError(tr('Không thể thay đổi dò tìm LAN. Kiểm tra mạng nội bộ và quyền tường lửa.'))) : undefined}
              inbox={<InboxPanel client={clientRef.current} items={inbox} onItemsChange={setInbox} onOpenLink={openPage} />}
            >
              {runningCards}
            </HomePanel>
          )}

          <SendPanel
            key={isDesktop ? 'desktop' : 'mock'}
            hidden={route !== 'gui'}
            update={activeRoute === 'gui' && route === 'gui' ? update : undefined}
            connectionCode={activeRoute === 'gui' && route === 'gui' ? connectionCode : undefined}
            busy={busy}
            isMock={!isDesktop}
            devices={devices}
            zipByDefault={runtimePolicy?.smartZip ?? false}
            subscribeInput={subscribeSendInput}
            onStartSend={handleStartSend}
            onSendToDevices={handleSendToDevices}
            onSendText={handleSendText}
            onSelectPaths={isDesktop ? handleSelectPaths : undefined}
            inspectDroppedPaths={clientRef.current.inspectDroppedPaths}
            countJunk={clientRef.current.countJunk}
            onCopySendCode={isDesktop ? handleCopySendCode : undefined}
            onShareSendCode={isDesktop ? handleShareSendCode : undefined}
            onOpenPairing={openPairing}
            onCancel={handleCancel}
            onReset={startOver}
          />

          {route === 'nhan' && (
            <ReceivePanel
              key={pendingHomeCode ? `code:${pendingHomeCode}` : 'receive'}
              update={activeRoute === 'nhan' ? update : undefined}
              busy={busy}
              isMock={!isDesktop}
              initialCode={pendingHomeCode}
              outputDir={isDesktop ? receiveDirectory || defaultReceiveDir : 'Downloads'}
              collisionPolicy={runtimePolicy?.collisionPolicy}
              onOutputDirChange={setReceiveDirectory}
              onStartReceive={async (code, dir) => {
                await handleStartReceive(code, dir)
                setPendingHomeCode('')
              }}
              onSelectReceiveDirectory={isDesktop && !useMock ? () => handleSelectPaths('receiveDirectory') : undefined}
              onOpenFolder={openReceived}
              onCancel={handleCancel}
              onReset={startOver}
            />
          )}

          {route === 'phien' && (
            <ActivityPanel
              client={clientRef.current}
              sessions={sessions}
              resumeSessions={resumeSessions}
              resumeError={resumeError}
              resumingTransferID={resumingTransferID}
              busy={busy}
              onResume={session => void handleResumeTransfer(session)}
              onOpen={selectTransfer}
              onOpenFolder={openReceived}
              onClearHistory={clearFinishedHistory}
              onStartSend={() => changeRoute('gui')}
            >
              {runningCards}
              <QueuePanel client={clientRef.current} items={queue} />
            </ActivityPanel>
          )}

          {route === 'tin-cay' && (
            <TrustedDevices
              client={clientRef.current}
              identity={deviceIdentity}
              devices={devices}
              startPairing={pairingRequested}
              onIdentityChanged={setDeviceIdentity}
              onDevicesChanged={refreshDevices}
              onVisibilityChange={handleVisibilityChange}
              onFind={id => void findDevice(id)}
            />
          )}

          {route === 'engine' && (
            <section className="screen" id="engine" aria-labelledby="engine-title">
              <header className="intro">
                <h1 id="engine-title" tabIndex={-1}>{tr('Cài đặt')}</h1>
                <p>{tr('Mọi thay đổi được lưu ngay trên máy này.')}</p>
              </header>

              <div className="settings-grid">
                <div className="settings-col">
                  <RuntimePolicySettings
                    client={clientRef.current}
                    policy={runtimePolicy}
                    devices={devices}
                    savePolicy={savePolicy}
                    discovery={clientRef.current.setLANDiscoveryEnabled && <LANDiscovery snapshot={lanSnapshot} setEnabled={handleLanChange} />}
                  />
                </div>

                <div className="settings-col">
                  <section className="panel" aria-labelledby="appearance-title">
                    <div className="panel-head">
                      <h2 id="appearance-title">{tr('Giao diện và hệ thống')}</h2>
                    </div>
                    <div className="settings-stack">
                      <div className="segmented seg-amber seg-full" role="group" aria-label={tr('Giao diện')}>
                        {([['system', tr('Hệ thống')], ['light', tr('Sáng')], ['dark', tr('Tối')]] as Array<[ThemeMode, string]>).map(([mode, label]) => (
                          <button key={mode} type="button" className={themeMode === mode ? 'active' : ''} aria-pressed={themeMode === mode} onClick={() => setThemeMode(mode)}>{label}</button>
                        ))}
                      </div>
                      {isDesktop && !useMock && !isPackagedApp && (
                        <>
                          {clientRef.current.setRunInTray && (
                            <SwitchRow label={tr('Chạy nền trong khay hệ thống khi đóng cửa sổ')} hint={trayStatus || tr('Giữ CrocCoc sẵn sàng nhận tệp từ thiết bị đã ghép đôi.')} checked={runInTray} onChange={on => {
                              setRunInTray(on)
                              saveUpdatePreference(window.localStorage, 'croccoc.runInTray.v1', on)
                            }} />
                          )}
                          <SwitchRow label={tr('Tự động kiểm tra bản mới mỗi 6 giờ')} checked={autoCheck} onChange={on => {
                            setAutoCheck(on)
                            saveUpdatePreference(window.localStorage, UPDATE_CHECK_SETTING, on)
                          }} />
                          <SwitchRow label={tr('Tự tải gói cập nhật đã ký khi rảnh')} checked={autoDownload} onChange={on => {
                            setAutoDownload(on)
                            saveUpdatePreference(window.localStorage, UPDATE_DOWNLOAD_SETTING, on)
                          }} />
                        </>
                      )}
                      {isDesktop && !useMock && isPackagedApp && (
                        <p className="panel-note" role="status">{isStorePackage
                          ? tr('Phiên bản Microsoft Store nhận cập nhật tự động từ Store. Cơ chế tự tải và cài EXE/ZIP được tắt để không ghi đè gói MSIX.')
                          : tr('Đây là gói MSIX. Hãy nhận cập nhật từ nguồn đã cài đặt ứng dụng; CrocCoc không chạy bộ cập nhật EXE/ZIP.')}</p>
                      )}
                    </div>
                  </section>

                  <NotificationSettings client={clientRef.current} policy={runtimePolicy} savePolicy={savePolicy} />

                  <DiagnosticsPanel client={clientRef.current} />

                  {clientRef.current.getRelaySettings && clientRef.current.setRelaySettings && (
                    <RelaySettings
                      busy={busy}
                      getSettings={clientRef.current.getRelaySettings}
                      saveSettings={clientRef.current.setRelaySettings}
                      onSaved={() => { void clientRef.current.getCrocInfo().then(setCrocInfo).catch(() => {}) }}
                    />
                  )}

                  <section className="panel" aria-labelledby="engine-status">
                    <div className="panel-head">
                      <h2 id="engine-status">{tr('Phiên bản và cập nhật')}</h2>
                      <span className={`pill pill-round ${isDesktop && crocInfo?.available ? 'pill-leaf' : 'pill-neutral'}`}>
                        {isDesktop && crocInfo?.available ? tr('Sẵn sàng') : tr('Chưa kết nối')}
                      </span>
                    </div>

                    <dl className="spec-list">
                      <div>
                        <dt>{tr('Bộ truyền tệp Croc')}</dt>
                        <dd>{(isDesktop && crocInfo?.version) || tr('Chưa xác định')}</dd>
                      </div>
                      {isDesktop && crocInfo?.relayLabel && (
                        <div>
                          <dt>{tr('Máy chủ Relay')}</dt>
                          <dd>{crocInfo.relayLabel}</dd>
                        </div>
                      )}
                      {isDesktop && crocInfo?.message && (
                        <div>
                          <dt>{tr('Tình trạng')}</dt>
                          <dd>{describeTransferError(crocInfo.message, tr('Hãy kiểm tra bộ truyền tệp và cấu hình relay.'))}</dd>
                        </div>
                      )}
                      <div><dt>CrocCoc</dt><dd>v{packageInfo.version}</dd></div>
                      <div><dt>{tr('Giấy phép')}</dt><dd>Apache-2.0</dd></div>
                    </dl>

                    <div className="alert-actions" style={{ marginTop: '14px' }}>
                      {isStorePackage ? (
                        <>
                          <button type="button" className="button primary" onClick={() => openPage(STORE_LISTING_URL)}>{tr('Mở Microsoft Store')}</button>
                          <button type="button" className="button secondary" onClick={() => openPage(PROJECT_URL)}>GitHub</button>
                        </>
                      ) : isPackagedApp ? (
                        <button type="button" className="button secondary" onClick={() => openPage(PROJECT_URL)}>GitHub</button>
                      ) : (
                        <>
                          <button type="button" className="button secondary" onClick={() => void checkForUpdate()} disabled={checkingRelease}>{checkingRelease ? tr('Đang kiểm tra...') : tr('Kiểm tra bản mới')}</button>
                          <button type="button" className={releaseAvailable ? 'button primary' : 'button secondary'} onClick={() => openPage(RELEASES_URL)}>{tr('Xem bản phát hành')}</button>
                          <button type="button" className="button secondary" onClick={() => openPage(PROJECT_URL)}>GitHub</button>
                        </>
                      )}
                      <button type="button" className="button secondary" onClick={() => void copyDiagnostics()}>{tr('Sao chép chẩn đoán')}</button>
                    </div>
                    {releaseAvailable && isDesktop && !useMock && !isPackagedApp && (
                      <div style={{ marginTop: '10px' }}>
                        <button type="button" className="button secondary" disabled={busy} onClick={() => void prepareRelease(releaseVersion)}>{tr('Thử tải bản cập nhật')}</button>
                      </div>
                    )}
                    {updatePreparation && <p className="panel-note" role="status">{updatePreparation}</p>}
                    {releaseMessage && <p className="panel-note" role="status" aria-live="polite">{releaseMessage}</p>}
                    {diagnosticsMessage && <p className="panel-note" role="status">{diagnosticsMessage}</p>}
                  </section>

                  {isDesktop && !useMock && (
                    <section className="panel" aria-label={tr('Xác thực ứng dụng')}>
                      <ReleaseTrustPanel trust={releaseTrust} openWebsite={() => openPage(VERIFY_URL)} />
                      <StoreVerificationPanel verification={storeVerification} />
                    </section>
                  )}

                  {import.meta.env.DEV && hasDesktopRuntime && (
                    <section className="panel">
                      <div className="panel-head" style={{ marginBottom: 0 }}>
                        <span className="panel-note" style={{ margin: 0 }}>
                          {tr('Chuyển đổi engine cho mục đích kiểm thử / gỡ lỗi:')}
                        </span>
                        <button
                          type="button"
                          className="button secondary"
                          aria-pressed={useMock}
                          onClick={() => {
                            if (transferBusy) return
                            setRuntimeReady(false)
                            setUseMock(!useMock)
                            handleReset()
                          }}
                          disabled={transferBusy}
                          title={transferBusy ? tr('Không thể đổi engine trong khi truyền tệp') : undefined}
                        >
                          {useMock ? tr('Chuyển sang Engine thật (Wails)') : tr('Chuyển sang Chế độ mô phỏng')}
                        </button>
                      </div>
                    </section>
                  )}
                </div>
              </div>
            </section>
          )}

          {!isDesktop && (
            <footer className="main-foot">
              <svg className="icon" aria-hidden="true">
                <use href="#i-preview" />
              </svg>
              <span>{tr('Bản mô phỏng không truyền dữ liệu.')}</span>
            </footer>
          )}
        </main>
      </div>

      {waitingOffer?.receiveOffer && shownOfferID === waitingOfferID && (
        <ReceiveOfferDialog
          key={waitingOfferID}
          offer={waitingOffer.receiveOffer}
          sender={infoOf(waitingOffer.transferID)?.peerName}
          outputDir={sessionMetaRef.current.get(waitingOffer.transferID)?.destination || defaultReceiveDir}
          collisionPolicy={runtimePolicy?.collisionPolicy}
          onDecide={(accept, paths) => void handleDecideReceive(waitingOffer, accept, paths)}
          disabled={decisionPending}
          error={decisionError}
        />
      )}
      <Notices
        toast={toast}
        onCloseToast={() => setToast('')}
        findingName={findingName}
        onStopFinding={() => { setFindingName(undefined); void clientRef.current.stopFinding?.() }}
        countdown={countdown}
        onCancelCountdown={() => { setCountdown(undefined); void clientRef.current.cancelFinishAction?.() }}
      />
    </div>
  )
}