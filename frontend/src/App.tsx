import { tr, locale, useLanguage } from './i18n.ts'
import { scheduleUpdateChecks, readUpdatePreference, saveUpdatePreference, UPDATE_CHECK_SETTING, UPDATE_DOWNLOAD_SETTING } from './utils/updateSchedule.ts'
import { checkLatestRelease } from './utils/releaseCheck.ts'
import { describeTransferError } from './utils/transferErrors.ts'
import { useEffect, useState, useRef, useMemo } from 'react'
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
import type { CrocInfo, ResumeSessionSummary, TransferClient, TransferUpdate } from './transfer.ts'
import { Header } from './components/Header.tsx'
import { SidebarRail } from './components/ModeSwitcher.tsx'
import type { AppRoute } from './components/ModeSwitcher.tsx'
import { SendPanel } from './components/SendPanel.tsx'
import { LANDiscovery } from './components/LANDiscovery.tsx'
import { RelaySettings } from './components/RelaySettings.tsx'
import { ReleaseTrustPanel, useReleaseTrust } from './components/ReleaseTrust.tsx'
import { StoreVerificationPanel, useStoreVerification } from './components/StoreVerification.tsx'
import { ReceivePanel } from './components/ReceivePanel.tsx'
import { STATE_LABELS } from './utils/formatters.ts'
import { loadHistory, saveHistory, isFinishedState } from './utils/history.ts'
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
    return {
      id: item.id, direction: item.direction, mock: false, label: item.label, code: '',
      timestamp: new Date(item.at).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }),
      status: finished ? item.status : 'FAILED',
      statusText: finished ? (STATE_LABELS[item.status as keyof typeof STATE_LABELS] || item.status) : tr('Bị gián đoạn'),
      at: item.at, restored: true,
    }
  })
}

type SessionMeta = Pick<SessionHistoryItem, 'direction' | 'label' | 'mock'> & { destination: string }

export function App() {
  const language = useLanguage()
  useEffect(() => {
    document.documentElement.lang = language
  }, [language])
  const [route, setRoute] = useState<AppRoute>('gui')
  const [hasDesktopRuntime, setHasDesktopRuntime] = useState(false)
  const [isDesktop, setIsDesktop] = useState(false)
  const [useMock, setUseMock] = useState(false)
  const [runtimeReady, setRuntimeReady] = useState(false)
  const releaseTrust = useReleaseTrust(runtimeReady && isDesktop && !useMock)
  const storeVerification = useStoreVerification(isDesktop && !useMock)
  const isStorePackage = storeVerification.result?.channel === 'microsoft-store'
  const isPackagedApp = isStorePackage || storeVerification.result?.channel === 'other-package'
  const [receiveDirectory, setReceiveDirectory] = useState('')
  const [sessionDirectory, setSessionDirectory] = useState('')
  const [decisionPending, setDecisionPending] = useState(false)
  const [decisionError, setDecisionError] = useState('')
  const decisionInFlight = useRef(false)
  const pendingStartsRef = useRef(0)
  const selectedTransferIDRef = useRef<string | undefined>(undefined)
  const transferUpdatesRef = useRef(new Map<string, TransferUpdate>())
  const sessionMetaRef = useRef(new Map<string, SessionMeta>())
  const snapshotFailuresRef = useRef(new Map<string, number>())
  const [crocInfo, setCrocInfo] = useState<CrocInfo>()
  const [hostTitle, setHostTitle] = useState(tr('Đang khởi tạo...'))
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
  const [resumeLoading, setResumeLoading] = useState(false)
  const [resumeError, setResumeError] = useState('')
  const [resumingTransferID, setResumingTransferID] = useState('')
  const [diagnosticsMessage, setDiagnosticsMessage] = useState('')
  const [releaseMessage, setReleaseMessage] = useState('')
  const [checkingRelease, setCheckingRelease] = useState(false)
  const [releaseAvailable, setReleaseAvailable] = useState(false)
  const releaseCheckInFlight = useRef(false)
  const [notifyTransfers, setNotifyTransfers] = useState(() => readUpdatePreference(window.localStorage, 'croccoc.transferNotifications.v1'))
  const [notificationStatus, setNotificationStatus] = useState('')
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
  const snapshotInFlightRef = useRef(new Map<string, Promise<SnapshotProbeResult>>())
  useEffect(() => {
    if (!runtimeReady || !isDesktop || useMock) return
    const setEnabled = clientRef.current.setNotificationsEnabled
    if (!setEnabled) return
    let active = true
    void setEnabled(notifyTransfers).then(supported => {
      if (active) setNotificationStatus(supported ? '' : tr('Thông báo hệ điều hành chưa được hỗ trợ.'))
    }).catch(() => {
      if (active) setNotificationStatus(tr('Không thể cập nhật cài đặt thông báo.'))
    })
    return () => { active = false }
  }, [runtimeReady, isDesktop, useMock, notifyTransfers])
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
    setResumeLoading(true)
    try {
      const available = await listResumeSessions()
      setResumeSessions(Array.isArray(available) ? available : [])
      setResumeError('')
    } catch {
      setResumeError(tr('Không thể đọc danh sách phiên có thể tiếp tục.'))
    } finally {
      setResumeLoading(false)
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

    const selected = selectedTransferIDRef.current
    if (!selected) {
      selectedTransferIDRef.current = next.transferID
      setSelectedTransferID(next.transferID)
      setUpdate(accepted)
    } else if (selected === next.transferID) {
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
    setSessionDirectory(sessionMetaRef.current.get(transferID)?.destination || '')
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setDecisionError('')
    const meta = sessionMetaRef.current.get(transferID)
    if (meta) window.location.hash = meta.direction === 'send' ? 'gui' : 'nhan'
  }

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
      setHostTitle(tr('Ứng dụng desktop · Lỗi kết nối Wails'))
      setAppError(tr('Không thể kết nối ứng dụng desktop. Hãy mở lại CrocCoc.'))
      return
    }
    if (desktop && mode === 'desktop') {
      setIsDesktop(true)
      clientRef.current = desktop
      setHostTitle(tr('Ứng dụng desktop (Wails IPC)'))
      desktop.getCrocInfo().then(
        (info) => {
          if (disposed) return
          setCrocInfo(info)
          setRuntimeReady(info.available)
          if (!info.available) {
            setHostTitle(info.message ? tr(`Ứng dụng desktop · ${describeTransferError(info.message, 'Chưa phát hiện Croc')}`) : tr('Ứng dụng desktop · Chưa phát hiện Croc'))
          } else if (info.relayLabel) {
            setHostTitle(tr(`Ứng dụng desktop (Wails IPC) · ${info.relayLabel}`))
          }
        },
        () => {
          if (disposed) return
          setCrocInfo({ available: false, message: tr('Không thể kết nối Croc engine.') })
          setHostTitle(tr('Ứng dụng desktop · Lỗi kiểm tra Croc'))
        },
      )
    } else {
      setIsDesktop(false)
      clientRef.current = mockClient
      setHostTitle(useMock ? tr('Chế độ mô phỏng thủ công') : tr('Bản xem trước trình duyệt (Mock)'))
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
    if (runtimeReady && isDesktop && !useMock) void refreshResumeSessions()
  }, [runtimeReady, isDesktop, useMock])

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
  const activeRoute = sessionMetaRef.current.get(selectedTransferID || '')?.direction === 'receive' ? 'nhan' : 'gui'
  const blockedRoute = undefined
  const activeTransferID = update?.transferID
  const activeRunning = Boolean(activeTransferID && isRunning(state))
  const displayedError = trackingError || appError

  useEffect(() => {
    const handleHash = () => {
      const hash = window.location.hash.slice(1)
      const nextRoute = hash === 'nhan' || hash === 'phien' || hash === 'engine' ? hash : 'gui'
      setRoute(nextRoute)
    }
    handleHash()
    window.addEventListener('hashchange', handleHash)
    return () => window.removeEventListener('hashchange', handleHash)
  }, [activeRoute, blockedRoute])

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
    if (nextRoute !== blockedRoute) window.location.hash = nextRoute
  }

  // "Send with CrocCoc" in Explorer: show the send screen, which then previews the files.
  const subscribeShellSend = clientRef.current.subscribeShellSend
  useEffect(() => {
    if (!runtimeReady || !isDesktop || useMock || !subscribeShellSend) return
    return subscribeShellSend(() => {
      if (blockedRoute !== 'gui') window.location.hash = 'gui'
    })
  }, [runtimeReady, isDesktop, useMock, subscribeShellSend, blockedRoute])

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
        '',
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
    destination = '',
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
      const meta: SessionMeta = { direction, label, mock: !isDesktop, destination }
      sessionMetaRef.current.set(transferID, meta)
      let started = transferUpdatesRef.current.get(transferID)
      if (!started) {
        started = { transferID, state: 'PREPARING' }
        transferUpdatesRef.current.set(transferID, started)
        setTransferUpdates(Object.fromEntries(transferUpdatesRef.current.entries()))
      }
      selectedTransferIDRef.current = transferID
      setSelectedTransferID(transferID)
      setUpdate(started)
      setSessionDirectory(destination)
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

  const handleStartSend = (paths: string[]) =>
    beginTransfer(
      () => clientRef.current.startSend(paths),
      tr('Lỗi khi bắt đầu phiên gửi.'),
      'send',
      tr(`Gửi ${paths.length} mục`),
    )

  const handleStartReceive = async (code: string, outputDir: string) => {
    await beginTransfer(
      () => clientRef.current.startReceive(code, outputDir),
      tr('Lỗi khi bắt đầu phiên nhận.'),
      'receive',
      tr('Nhận tệp'),
      outputDir,
    )
  }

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
    if (issue && current && isRunning(current.state) && selectedTransferIDRef.current === transferID) setAppError(issue)
  }

  const handleDecideReceive = async (accept: boolean, paths?: string[]) => {
    if (!update?.transferID || !update.receiveOffer || decisionInFlight.current) return
    const id = update.transferID
    const offerID = update.receiveOffer.offerID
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
      if (current?.state === 'AWAITING_ACCEPTANCE' && current.receiveOffer?.offerID === offerID && selectedTransferIDRef.current === id) {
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

  const openProjectPage = (url: typeof RELEASES_URL | typeof PROJECT_URL | typeof VERIFY_URL | typeof STORE_LISTING_URL) => {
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

  const handleReset = (force = false) => {
    if (activeRunning && !(force && trackingLost && forceResetAvailable)) {
      setAppError(tr('Phiên truyền vẫn có thể đang chạy. Hãy hủy phiên và chờ xác nhận trước khi đặt lại.'))
      return
    }
    if (activeTransferID) snapshotInFlightRef.current.delete(activeTransferID)
    selectedTransferIDRef.current = undefined
    setSelectedTransferID(undefined)
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setUpdate(undefined)
    setConnectionCode('')
    setSessionDirectory('')
    setDecisionError('')
    setAppError(
      force && !backendMissing
        ? tr('Chỉ đặt lại giao diện, chưa xác nhận backend đã dừng. Phiên mới có thể bị từ chối khi đủ giới hạn phiên; hãy kiểm tra lại engine trước khi thử.')
        : '',
    )
  }

  return (
    <div className="shell">
      {/* SVG Symbols Sprite */}
      <svg className="symbols" xmlns="http://www.w3.org/2000/svg" aria-hidden="true" width="0" height="0">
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
      </svg>

      {/* Topbar Header */}
      <Header
        hostTitle={hostTitle}
        crocInfo={crocInfo}
        isDesktop={isDesktop}
        onBrandClick={() => changeRoute('gui')}
      />

      <div className="layout">
        {/* Sidebar Rail Navigation */}
        <SidebarRail
          activeRoute={route}
          onRouteChange={changeRoute}
          blockedRoute={blockedRoute}
          isDesktop={isDesktop}
          isMock={!isDesktop || useMock}
          crocAvailable={crocInfo?.available}
          relayLabel={crocInfo?.relayLabel}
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
                <button type="button" className="button secondary" onClick={() => openProjectPage(RELEASES_URL)}>{tr('Xem bản phát hành')}</button>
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

          {/* Screen 1: Gửi tệp (#gui) */}
          <SendPanel
            key={isDesktop ? 'desktop' : 'mock'}
            hidden={route !== 'gui'}
            update={activeRoute === 'gui' && route === 'gui' ? update : undefined}
            connectionCode={activeRoute === 'gui' && route === 'gui' ? connectionCode : undefined}
            busy={busy}
            isMock={!isDesktop}
            onStartSend={handleStartSend}
            onSelectPaths={isDesktop ? handleSelectPaths : undefined}
            subscribeFileDrop={isDesktop && !useMock ? clientRef.current.subscribeFileDrop : undefined}
            inspectDroppedPaths={isDesktop && !useMock ? clientRef.current.inspectDroppedPaths : undefined}
            onCopySendCode={isDesktop ? handleCopySendCode : undefined}
            onShareSendCode={isDesktop ? handleShareSendCode : undefined}
            onCancel={handleCancel}
            onReset={handleReset}
          />

          {/* Screen 2: Nhận tệp (#nhan) */}
          {route === 'nhan' && (
            <ReceivePanel
              update={activeRoute === 'nhan' ? update : undefined}
              busy={busy}
              isMock={!isDesktop}
              outputDir={isDesktop ? receiveDirectory : 'Downloads'}
              onOutputDirChange={setReceiveDirectory}
              sessionDirectory={sessionDirectory}
              decisionPending={decisionPending}
              decisionError={decisionError}
              onStartReceive={handleStartReceive}
              onSelectReceiveDirectory={isDesktop && !useMock ? () => handleSelectPaths('receiveDirectory') : undefined}
              onDecideReceive={handleDecideReceive}
              onCancel={handleCancel}
              onReset={handleReset}
            />
          )}

          {/* Screen 3: Phiên truyền (#phien) */}
          {route === 'phien' && (
            <section className="screen" id="phien" aria-labelledby="history-title">
              <header className="intro">
                <h1 id="history-title" tabIndex={-1}>
                  {tr('Phiên truyền')}
                </h1>
                <p>{tr(`${Object.values(transferUpdates).filter(item => isRunning(item.state)).length} phiên đang hoạt động. Chọn một phiên để xem tiến độ, quyết định nhận hoặc hủy riêng từng phiên.`)}</p>
              </header>

              {isDesktop && !useMock && (
                <section className="panel narrow" aria-labelledby="resume-list-title">
                  <div className="panel-head">
                    <h2 id="resume-list-title">{tr('Phiên có thể tiếp tục')}</h2>
                    <span className="state">{tr(`${resumeSessions.length} phiên`)}</span>
                  </div>
                  <p className="panel-note">
                    {tr('Phiên được lưu cục bộ dưới dạng mã hóa. CrocCoc sẽ xác minh lại thiết bị gửi, danh sách tệp và dữ liệu còn dang dở trước khi tiếp tục.')}
                  </p>
                  {resumeLoading && <p className="empty" role="status">{tr('Đang kiểm tra phiên đã lưu…')}</p>}
                  {resumeError && <p className="error-alert" role="alert">{resumeError}</p>}
                  {!resumeLoading && resumeSessions.length === 0 && !resumeError && (
                    <p className="empty">{tr('Không có phiên truyền nào đang chờ tiếp tục.')}</p>
                  )}
                  {resumeSessions.length > 0 && (
                    <ul className="file-list history-list">
                      {resumeSessions.map((item) => (
                        <li key={item.transferID}>
                          <div className="file-label">
                            <svg className="icon" aria-hidden="true">
                              <use href={item.role === 'send' ? '#i-send' : '#i-receive'} />
                            </svg>
                            <div>
                              <strong>{item.role === 'send' ? tr('Tiếp tục gửi tệp') : tr('Tiếp tục nhận tệp')}</strong>
                              <div className="session-meta">
                                {tr(`${item.fileCount} mục · ${new Intl.NumberFormat(locale()).format(BigInt(item.totalBytes))} byte · hết hạn ${new Date(item.expiresAt).toLocaleString(locale())}`)}
                              </div>
                            </div>
                          </div>
                          <div className="file-meta">
                            <button
                              type="button"
                              className="button secondary"
                              disabled={busy || Boolean(resumingTransferID)}
                              onClick={() => void handleResumeTransfer(item)}
                            >
                              {resumingTransferID === item.transferID ? tr('Đang khôi phục…') : tr('Tiếp tục')}
                            </button>
                          </div>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              )}

              <section className="panel narrow" aria-labelledby="history-list-title">
                <div className="panel-head">
                  <h2 id="history-list-title">{tr('Lịch sử phiên')}</h2>
                  <span className="state" id="history-count">
                    {tr(`${sessions.length} phiên`)}
                  </span>
                  {sessions.some(item => item.restored || isFinishedState(item.status)) && (
                    <button type="button" className="button secondary" onClick={clearFinishedHistory}>
                      {tr('Xóa lịch sử')}
                    </button>
                  )}
                </div>

                {sessions.length === 0 ? (
                  <p className="empty" id="history-empty">
                    {tr('Chưa có phiên nào.')}{' '}
                    <button type="button" className="link-btn" onClick={() => changeRoute('gui')}>
                      {tr('Tạo mã gửi đầu tiên')}
                    </button>
                    .
                  </p>
                ) : (
                  <ul className="file-list history-list" id="history-list">
                    {sessions.map((item) => (
                      <li key={`${item.mock ? 'mock' : 'desktop'}:${item.id}`}>
                        <div className="file-label">
                          <svg className="icon" aria-hidden="true">
                            <use href={item.direction === 'send' ? '#i-send' : '#i-receive'} />
                          </svg>
                          <div>
                            <strong>{tr(item.label)}</strong>
                            <div className="session-meta">{item.timestamp} · {item.mock ? tr('Mô phỏng') : tr('Truyền thật')}</div>
                          </div>
                        </div>
                        <div className="file-meta">
                          {item.code && <code>{item.code} </code>}
                          <span className={`session-badge badge-${item.status.toLowerCase()}`}>
                            {tr(item.statusText)}
                          </span>
                          {!item.restored && (
                            <button
                              type="button"
                              className="button secondary"
                              aria-current={selectedTransferID === item.id ? 'true' : undefined}
                              onClick={() => selectTransfer(item.id)}
                            >
                              {tr('Mở phiên')}
                            </button>
                          )}
                          {transferUpdates[item.id] && isRunning(transferUpdates[item.id].state) && (
                            <button type="button" className="button danger" onClick={() => void handleCancel(item.id)}>
                              {tr('Hủy')}
                            </button>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            </section>
          )}

          {/* Screen 4: Croc engine (#engine) */}
          {route === 'engine' && (
            <section className="screen" id="engine" aria-labelledby="engine-title">
              <header className="intro">
                <h1 id="engine-title" tabIndex={-1}>
                  Croc engine
                </h1>
                <p>
                  {isDesktop
                    ? tr('Thông tin kết nối và cấu hình động cơ truyền tệp.')
                    : tr('Thông tin kết nối sẽ được hiển thị khi tích hợp backend.')}
                </p>
              </header>

              <section className="panel narrow" aria-labelledby="engine-status">
                <div className="panel-head">
                  <h2 id="engine-status">{tr('Trạng thái')}</h2>
                  <span className="state" data-ready={isDesktop && crocInfo?.available ? '' : undefined}>
                    {isDesktop && crocInfo?.available ? tr('Sẵn sàng') : tr('Chưa kết nối')}
                  </span>
                </div>

                <dl className="spec-list">
                  <div>
                    <dt>{tr('Chương trình Croc')}</dt>
                    <dd>{isDesktop ? (crocInfo?.available ? 'Worker Go' : tr('Chưa phát hiện')) : tr('Chưa kiểm tra')}</dd>
                  </div>
                  <div>
                    <dt>{tr('Đường dẫn cài đặt')}</dt>
                    <dd>{isDesktop && crocInfo?.available ? 'bin/croccoc-engine.exe' : tr('Chưa xác định')}</dd>
                  </div>
                  <div>
                    <dt>{tr('Phiên bản')}</dt>
                    <dd>{(isDesktop && crocInfo?.version) || tr('Chưa xác định')}</dd>
                  </div>
                  {isDesktop && crocInfo?.relayLabel && (
                    <div>
                      <dt>{tr('Máy chủ Relay')}</dt>
                      <dd>{crocInfo.relayLabel}</dd>
                    </div>
                  )}
                  {isDesktop && (
                    <div>
                      <dt>{tr('Môi trường chạy')}</dt>
                      <dd>{tr('Ứng dụng desktop (Wails IPC)')}</dd>
                    </div>
                  )}
                  {isDesktop && crocInfo?.message && (
                    <div>
                      <dt>{tr('Thông tin engine')}</dt>
                      <dd>{describeTransferError(crocInfo.message, tr('Hãy kiểm tra bộ truyền tệp và cấu hình relay.'))}</dd>
                    </div>
                  )}
                </dl>

                {isDesktop && !useMock && clientRef.current.getRelaySettings && clientRef.current.setRelaySettings && (
                  <RelaySettings busy={busy}
                    getSettings={clientRef.current.getRelaySettings}
                    saveSettings={clientRef.current.setRelaySettings}
                    onSaved={() => { void clientRef.current.getCrocInfo().then(setCrocInfo).catch(() => {}) }}
                  />
                )}
                {isDesktop && !useMock && clientRef.current.getLANDiscovery && clientRef.current.setLANDiscoveryEnabled && (
                  <LANDiscovery getSnapshot={clientRef.current.getLANDiscovery} setEnabled={clientRef.current.setLANDiscoveryEnabled} />
                )}
                <dl className="spec-list">
                  <div><dt>CrocCoc</dt><dd>{packageInfo.version}</dd></div>
                  <div><dt>{tr('Giấy phép')}</dt><dd>Apache-2.0</dd></div>
                </dl>
                {isDesktop && !useMock && <ReleaseTrustPanel trust={releaseTrust} openWebsite={() => openProjectPage(VERIFY_URL)} />}
                {isDesktop && !useMock && <StoreVerificationPanel verification={storeVerification} />}
                <div className="alert-actions" style={{ marginTop: '16px', flexWrap: 'wrap' }}>
                  {isStorePackage ? (
                    <>
                      <button type="button" className="button primary" onClick={() => openProjectPage(STORE_LISTING_URL)}>{tr('Mở Microsoft Store')}</button>
                      <button type="button" className="button secondary" onClick={() => openProjectPage(PROJECT_URL)}>GitHub</button>
                    </>
                  ) : isPackagedApp ? (
                    <button type="button" className="button secondary" onClick={() => openProjectPage(PROJECT_URL)}>GitHub</button>
                  ) : (
                    <>
                      <button type="button" className="button secondary" onClick={() => void checkForUpdate()} disabled={checkingRelease}>{checkingRelease ? tr('Đang kiểm tra...') : tr('Kiểm tra bản mới')}</button>
                      <button type="button" className={releaseAvailable ? 'button primary' : 'button secondary'} onClick={() => openProjectPage(RELEASES_URL)}>{tr('Xem bản phát hành')}</button>
                      <button type="button" className="button secondary" onClick={() => openProjectPage(PROJECT_URL)}>GitHub</button>
                    </>
                  )}
                  <button type="button" className="button secondary" onClick={() => void copyDiagnostics()}>{tr('Sao chép chẩn đoán')}</button>
                </div>
                {isDesktop && !useMock && (isPackagedApp ? (
                  <p className="panel-note" role="status">{isStorePackage
                    ? tr('Phiên bản Microsoft Store nhận cập nhật tự động từ Store. Cơ chế tự tải và cài EXE/ZIP được tắt để không ghi đè gói MSIX.')
                    : tr('Đây là gói MSIX. Hãy nhận cập nhật từ nguồn đã cài đặt ứng dụng; CrocCoc không chạy bộ cập nhật EXE/ZIP.')}</p>
                ) : (
                  <div style={{ marginTop: '16px' }}>
                    {clientRef.current.setNotificationsEnabled && (
                      <>
                        <label style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '8px' }}>
                          <input type="checkbox" checked={notifyTransfers} onChange={e => {
                            setNotifyTransfers(e.target.checked)
                            saveUpdatePreference(window.localStorage, 'croccoc.transferNotifications.v1', e.target.checked)
                          }} /> {tr('Thông báo Windows khi kết thúc phiên truyền')}
                        </label>
                        {notificationStatus && <p className="panel-note" role="status">{notificationStatus}</p>}
                      </>
                    )}
                    {clientRef.current.setRunInTray && (
                      <>
                        <label style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '8px' }}>
                          <input type="checkbox" checked={runInTray} onChange={e => {
                            setRunInTray(e.target.checked)
                            saveUpdatePreference(window.localStorage, 'croccoc.runInTray.v1', e.target.checked)
                          }} /> {tr('Chạy nền trong khay hệ thống khi đóng cửa sổ')}
                        </label>
                        {trayStatus && <p className="panel-note" role="status">{trayStatus}</p>}
                      </>
                    )}
                    <label style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                      <input type="checkbox" checked={autoCheck} onChange={e => {
                        setAutoCheck(e.target.checked)
                        saveUpdatePreference(window.localStorage, UPDATE_CHECK_SETTING, e.target.checked)
                      }} /> {tr('Tự động kiểm tra bản mới mỗi 6 giờ')}
                    </label>
                    <label style={{ display: 'flex', gap: '8px', alignItems: 'center', marginTop: '8px' }}>
                      <input type="checkbox" checked={autoDownload} onChange={e => {
                        setAutoDownload(e.target.checked)
                        saveUpdatePreference(window.localStorage, UPDATE_DOWNLOAD_SETTING, e.target.checked)
                      }} /> {tr('Tự tải gói cập nhật đã ký khi rảnh')}
                    </label>
                    {releaseAvailable && <button type="button" className="button secondary" disabled={busy} onClick={() => void prepareRelease(releaseVersion)}>{tr('Thử tải bản cập nhật')}</button>}
                    <p className="panel-note" role="status">{updatePreparation}</p>
                  </div>
                ))}
                <p className="panel-note" role="status" aria-live="polite">{releaseMessage}</p>
                <p className="panel-note" role="status">{diagnosticsMessage}</p>

                {import.meta.env.DEV && hasDesktopRuntime && (
                  <div
                    style={{
                      marginTop: '20px',
                      paddingTop: '16px',
                      borderTop: '1px solid var(--rule)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      flexWrap: 'wrap',
                      gap: '12px',
                    }}
                  >
                    <span style={{ fontSize: '13px', color: 'var(--muted)' }}>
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
                )}
              </section>
            </section>
          )}

          {/* Footer note matching mockup */}
          <footer className="main-foot">
            <svg className="icon" aria-hidden="true">
              <use href="#i-preview" />
            </svg>
            <span>
              {isDesktop && !useMock
                ? tr(`CrocCoc Desktop v${packageInfo.version} • Chuẩn truyền Croc PAKE`)
                : tr('Bản mô phỏng không truyền dữ liệu.')}
            </span>
          </footer>
        </main>
      </div>
    </div>
  )
}