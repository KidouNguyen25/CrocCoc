import { checkLatestRelease } from './utils/releaseCheck.ts'
import { describeTransferError } from './utils/transferErrors.ts'
import { useEffect, useState, useRef, useMemo } from 'react'
import { getDesktopClient, resolveRuntimeMode } from './adapters/wailsTransfer.ts'
import { createMockTransferClient } from './mockTransfer.ts'
import {
  canToggleMockMode,
  createTransferSessionTracker,
  isRunning,
  syncTransferSnapshot,
  MAX_SNAPSHOT_RETRIES,
  SNAPSHOT_POLL_INTERVAL_MS,
  SNAPSHOT_LOST_TRACKING_MESSAGE,
} from './transfer.ts'
import type { CrocInfo, TransferClient, TransferUpdate } from './transfer.ts'
import { Header } from './components/Header.tsx'
import { SidebarRail } from './components/ModeSwitcher.tsx'
import type { AppRoute } from './components/ModeSwitcher.tsx'
import { SendPanel } from './components/SendPanel.tsx'
import { ReleaseTrustPanel, useReleaseTrust } from './components/ReleaseTrust.tsx'
import { ReceivePanel } from './components/ReceivePanel.tsx'
import { STATE_LABELS } from './utils/formatters.ts'
import packageInfo from '../package.json'

const RELEASES_URL = 'https://github.com/KidouNguyen25/CrocCoc/releases'
const PROJECT_URL = 'https://github.com/KidouNguyen25/CrocCoc'
const VERIFY_URL = 'https://croccoc.vercel.app/verify'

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
}

export function App() {
  const [route, setRoute] = useState<AppRoute>('gui')
  const [hasDesktopRuntime, setHasDesktopRuntime] = useState(false)
  const [isDesktop, setIsDesktop] = useState(false)
  const [useMock, setUseMock] = useState(false)
  const [runtimeReady, setRuntimeReady] = useState(false)
  const releaseTrust = useReleaseTrust(runtimeReady && isDesktop && !useMock)
  const [receiveDirectory, setReceiveDirectory] = useState('')
  const [sessionDirectory, setSessionDirectory] = useState('')
  const [decisionPending, setDecisionPending] = useState(false)
  const [decisionError, setDecisionError] = useState('')
  const decisionInFlight = useRef(false)
  const startInFlight = useRef(false)
  const sessionEpoch = useRef(0)
  const [crocInfo, setCrocInfo] = useState<CrocInfo>()
  const [hostTitle, setHostTitle] = useState('Đang khởi tạo...')
  const [update, setUpdate] = useState<TransferUpdate>()
  const [connectionCode, setConnectionCode] = useState('')
  const [pending, setPending] = useState(false)
  const [trackingLost, setTrackingLost] = useState(false)
  const [backendMissing, setBackendMissing] = useState(false)
  const [trackingError, setTrackingError] = useState('')
  const [forceResetAvailable, setForceResetAvailable] = useState(false)
  const [pollRecoveryToken, setPollRecoveryToken] = useState(0)
  const [appError, setAppError] = useState('')
  const [sessions, setSessions] = useState<SessionHistoryItem[]>([])
  const [diagnosticsMessage, setDiagnosticsMessage] = useState('')
  const [releaseMessage, setReleaseMessage] = useState('')
  const [checkingRelease, setCheckingRelease] = useState(false)
  const [releaseAvailable, setReleaseAvailable] = useState(false)
  const releaseCheckInFlight = useRef(false)

  async function checkForUpdate() {
    if (releaseCheckInFlight.current) return
    releaseCheckInFlight.current = true
    setCheckingRelease(true)
    setReleaseAvailable(false)
    setReleaseMessage('Đang kiểm tra phiên bản ổn định trên GitHub...')
    try {
      const result = await checkLatestRelease(packageInfo.version)
      if (result.state === 'available') {
        setReleaseAvailable(true)
        setReleaseMessage(`Đã có CrocCoc v${result.version}. Xem bản phát hành chính thức để tải xuống.`)
      } else if (result.state === 'current') {
        setReleaseMessage(`Bạn đang dùng phiên bản mới nhất hoặc mới hơn bản ổn định v${result.version}.`)
      } else {
        setReleaseMessage('Chưa tìm thấy bản phát hành ổn định. Bạn có thể xem các bản thử nghiệm trên GitHub.')
      }
    } catch {
      setReleaseMessage('Chưa thể kiểm tra cập nhật. Hãy kiểm tra kết nối mạng và thử lại.')
    } finally {
      releaseCheckInFlight.current = false
      setCheckingRelease(false)
    }
  }

  // Persistent mock client instance for browser preview
  const mockClient = useMemo(() => createMockTransferClient(), [])
  const clientRef = useRef<TransferClient>(mockClient)
  const trackerRef = useRef(createTransferSessionTracker())
  const sessionRef = useRef<Pick<SessionHistoryItem, 'direction' | 'label'> & { mock: boolean }>(null)
  const mainRef = useRef<HTMLElement>(null)
  const previousRoute = useRef(route)
  const snapshotInFlightRef = useRef<{ transferID: string; promise: Promise<SnapshotProbeResult> } | null>(null)

  const recordSession = (
    transferID: string,
    state: string,
    code = '',
  ) => {
    const session = sessionRef.current
    if (!session) return
    const { direction, label, mock } = session
    const sampleCode = mock ? code : ''
    const timeStr = new Date().toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit' })
    setSessions((prev) => {
      const existingIdx = prev.findIndex((s) => s.id === transferID && s.mock === mock)
      const statusText = STATE_LABELS[state as keyof typeof STATE_LABELS] || state
      if (existingIdx >= 0) {
        const copy = [...prev]
        copy[existingIdx] = {
          ...copy[existingIdx],
          code: sampleCode || copy[existingIdx].code,
          status: state,
          statusText,
        }
        return copy
      }
      return [
        {
          id: transferID,
          direction,
          mock,
          label,
          code: sampleCode,
          timestamp: timeStr,
          status: state,
          statusText,
        },
        ...prev,
      ]
    })
  }

  const applyTrackedUpdate = (next: TransferUpdate | undefined) => {
    if (!next) return
    setUpdate(next)
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setAppError((prev) => (prev === SNAPSHOT_LOST_TRACKING_MESSAGE ? '' : prev))
    if (next.connectionCode) {
      setConnectionCode(next.connectionCode)
    } else if (next.state !== 'WAITING_FOR_PEER' && next.state !== 'PREPARING') {
      setConnectionCode('')
    }

    if (next.transferID) {
      recordSession(next.transferID, next.state, next.connectionCode)
    }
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
      setCrocInfo({ available: false, message: 'ENGINE_UNAVAILABLE: Thiếu kết nối Wails IPC.' })
      setHostTitle('Ứng dụng desktop · Lỗi kết nối Wails')
      setAppError('Không thể kết nối ứng dụng desktop. Hãy mở lại CrocCoc.')
      return
    }
    if (desktop && mode === 'desktop') {
      setIsDesktop(true)
      clientRef.current = desktop
      setHostTitle('Ứng dụng desktop (Wails IPC)')
      desktop.getCrocInfo().then(
        (info) => {
          if (disposed) return
          setCrocInfo(info)
          setRuntimeReady(info.available)
          if (!info.available) {
            setHostTitle(info.message ? `Ứng dụng desktop · ${describeTransferError(info.message, 'Chưa phát hiện Croc')}` : 'Ứng dụng desktop · Chưa phát hiện Croc')
          } else if (info.relayLabel) {
            setHostTitle(`Ứng dụng desktop (Wails IPC) · ${info.relayLabel}`)
          }
        },
        () => {
          if (disposed) return
          setCrocInfo({ available: false, message: 'Không thể kết nối Croc engine.' })
          setHostTitle('Ứng dụng desktop · Lỗi kiểm tra Croc')
        },
      )
    } else {
      setIsDesktop(false)
      clientRef.current = mockClient
      setHostTitle(useMock ? 'Chế độ mô phỏng thủ công' : 'Bản xem trước trình duyệt (Mock)')
      mockClient.getCrocInfo().then((info) => {
        if (disposed) return
        setCrocInfo(info)
        setRuntimeReady(true)
      }, () => {
        if (!disposed) setAppError('Không thể khởi tạo bản xem trước.')
      })
    }

    // Subscribe to transfer events
    const unsubscribe = clientRef.current.subscribe((event) => {
      if (disposed) return
      const trackingWasLost = trackerRef.current.snapshotFailures() >= MAX_SNAPSHOT_RETRIES
      const accepted = trackerRef.current.onEvent(event)
      if (accepted && trackingWasLost) {
        setPollRecoveryToken((token) => token + 1)
      }
      applyTrackedUpdate(accepted)
    })

    return () => {
      disposed = true
      unsubscribe()
    }
  }, [useMock, mockClient])

  const state = update?.state ?? 'IDLE'
  const transferBusy = !canToggleMockMode(pending, state)
  const busy = !runtimeReady || transferBusy
  const activeRoute = sessionRef.current?.direction === 'receive' ? 'nhan' : 'gui'
  const blockedRoute = transferBusy ? (activeRoute === 'gui' ? 'nhan' : 'gui') : undefined
  const activeTransferID = update?.transferID
  const activeRunning = Boolean(activeTransferID && isRunning(state))
  const displayedError = trackingError || appError

  useEffect(() => {
    const handleHash = () => {
      const hash = window.location.hash.slice(1)
      const nextRoute = hash === 'nhan' || hash === 'phien' || hash === 'engine' ? hash : 'gui'
      if (nextRoute === blockedRoute) {
        window.history.replaceState(null, '', '#' + activeRoute)
        setRoute(activeRoute)
        return
      }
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
      window.scrollTo(0, 0)
    }
  }, [route])

  const changeRoute = (nextRoute: AppRoute) => {
    if (nextRoute !== blockedRoute) window.location.hash = nextRoute
  }

  const probeSnapshot = (
    transferID: string,
    allowWhenLost = false,
  ): Promise<SnapshotProbeResult> => {
    const noChange: SnapshotProbeResult = { lost: false, backendMissing: false }
    const inFlight = snapshotInFlightRef.current
    if (inFlight) {
      return inFlight.transferID === transferID ? inFlight.promise : Promise.resolve(noChange)
    }
    if (!clientRef.current.getTransferSnapshot) return Promise.resolve(noChange)
    const epoch = sessionEpoch.current
    const wasLost = trackerRef.current.snapshotFailures() >= MAX_SNAPSHOT_RETRIES
    if (wasLost && !allowWhenLost) return Promise.resolve(noChange)

    const promise = (async (): Promise<SnapshotProbeResult> => {
      const result = await syncTransferSnapshot(
        trackerRef.current,
        clientRef.current,
        transferID,
        MAX_SNAPSHOT_RETRIES,
      )
      if (epoch !== sessionEpoch.current || trackerRef.current.current()?.transferID !== transferID) return noChange
      if (result.backendMissing) {
        setTrackingLost(true)
        setBackendMissing(true)
        setForceResetAvailable(true)
        setTrackingError(
          'Backend không còn lưu phiên này; chưa xác định truyền thành công hay thất bại. Hãy kiểm tra thư mục gửi/nhận trước khi đặt lại giao diện.',
        )
        return { lost: true, backendMissing: true }
      }
      if (result.trackingLost) {
        setTrackingLost(true)
        setBackendMissing(false)
        setTrackingError(SNAPSHOT_LOST_TRACKING_MESSAGE)
        return { lost: true, backendMissing: false }
      }
      if (result.update && result.failureCount === 0) {
        applyTrackedUpdate(result.update)
        if (wasLost && isRunning(result.update.state)) {
          setPollRecoveryToken((token) => token + 1)
        }
      }
      return noChange
    })()
    snapshotInFlightRef.current = { transferID, promise }
    void promise.then(
      () => {
        if (snapshotInFlightRef.current?.promise === promise) snapshotInFlightRef.current = null
      },
      () => {
        if (snapshotInFlightRef.current?.promise === promise) snapshotInFlightRef.current = null
      },
    )
    return promise
  }

  useEffect(() => {
    if (!activeTransferID || !activeRunning || !clientRef.current.getTransferSnapshot) {
      return
    }
    let cancelled = false
    let timer: ReturnType<typeof setInterval> | undefined

    const runSync = async (allowWhenLost = false) => {
      if (cancelled) return
      const { lost } = await probeSnapshot(activeTransferID, allowWhenLost)
      if (!cancelled && lost && timer !== undefined) {
        clearInterval(timer)
        timer = undefined
      }
    }

    const handleFocusOrVisible = () => {
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
        return
      }
      void runSync(true)
    }

    timer = setInterval(() => {
      void runSync(false)
    }, SNAPSHOT_POLL_INTERVAL_MS)

    window.addEventListener('focus', handleFocusOrVisible)
    document.addEventListener('visibilitychange', handleFocusOrVisible)

    return () => {
      cancelled = true
      if (timer !== undefined) {
        clearInterval(timer)
      }
      window.removeEventListener('focus', handleFocusOrVisible)
      document.removeEventListener('visibilitychange', handleFocusOrVisible)
    }
  }, [activeTransferID, activeRunning, pollRecoveryToken])

  const beginTransfer = async (
    request: () => Promise<string>,
    fallbackError: string,
    direction: 'send' | 'receive',
    label: string,
    destination = '',
  ) => {
    if (!runtimeReady || transferBusy || startInFlight.current) throw new Error('Chưa sẵn sàng bắt đầu phiên truyền.')
    startInFlight.current = true
    sessionEpoch.current++
    setSessionDirectory(destination)
    setDecisionError('')
    sessionRef.current = { direction, label, mock: !isDesktop }
    trackerRef.current.beginStart()
    snapshotInFlightRef.current = null
    setPending(true)
    setTrackingLost(false)
    setBackendMissing(false)
    setTrackingError('')
    setForceResetAvailable(false)
    setAppError('')
    setConnectionCode('')
    setUpdate(undefined)
    try {
      const transferID = await request()
      const { update: started } = trackerRef.current.resolveStart(transferID)
      if (started) applyTrackedUpdate(started)
      else recordSession(transferID, 'PREPARING')
      void probeSnapshot(transferID, false)
    } catch (err) {
      trackerRef.current.failStart()
      setAppError(describeTransferError(err, fallbackError))
      throw err
    } finally {
      startInFlight.current = false
      setPending(false)
    }
  }

  const handleStartSend = (paths: string[]) =>
    beginTransfer(
      () => clientRef.current.startSend(paths),
      'Lỗi khi bắt đầu phiên gửi.',
      'send',
      `Gửi ${paths.length} mục`,
    )

  const handleStartReceive = async (code: string, outputDir: string) => {
    await beginTransfer(
      () => clientRef.current.startReceive(code, outputDir),
      'Lỗi khi bắt đầu phiên nhận.',
      'receive',
      'Nhận tệp',
      outputDir,
    )
  }

  const handleSelectPaths = (kind: 'sendFiles' | 'sendDirectory' | 'receiveDirectory') => {
    const selectPaths = clientRef.current.selectPaths
    if (!selectPaths) return Promise.reject(new Error('Không có hộp thoại chọn đường dẫn của desktop.'))
    return selectPaths(kind)
  }

  const handleCopySendCode = async () => {
    if (!update?.transferID || !clientRef.current.copySendCode) {
      throw new Error('COPY_UNSAFE: không thể sao chép mã an toàn trên thiết bị này.')
    }
    await clientRef.current.copySendCode(update.transferID)
  }

  const handleCancel = async () => {
    if (!update?.transferID || update.state === 'FINALIZING' || update.state === 'CANCELLING') return
    const id = update.transferID
    let issue = ''
    try {
      const accepted = await clientRef.current.cancelTransfer(id)
      if (!accepted) issue = 'Backend không chấp nhận yêu cầu hủy phiên.'
    } catch (err) {
      issue = describeTransferError(err, 'Không thể hủy phiên.')
    }
    if (trackerRef.current.current()?.transferID !== id) return
    await probeSnapshot(id, true)
    const current = trackerRef.current.current()
    if (issue && current?.transferID === id && isRunning(current.state)) setAppError(issue)
  }

  const handleDecideReceive = async (accept: boolean) => {
    if (!update?.transferID || !update.receiveOffer || decisionInFlight.current) return
    const id = update.transferID
    const offerID = update.receiveOffer.offerID
    decisionInFlight.current = true
    setDecisionPending(true)
    setDecisionError('')
    try {
      if (!clientRef.current.decideReceive) throw new Error('Không có kết nối xác nhận phiên nhận.')
      const accepted = await clientRef.current.decideReceive(id, offerID, accept)
      if (!accepted) throw new Error('Backend không chấp nhận quyết định. Hãy kiểm tra trạng thái phiên.')
    } catch (err) {
      const current = trackerRef.current.current()
      if (current?.transferID === id && current.state === 'AWAITING_ACCEPTANCE' && current.receiveOffer?.offerID === offerID) {
        setDecisionError(describeTransferError(err, 'Không thể gửi quyết định xác nhận.'))
      }
    } finally {
      try {
        if (trackerRef.current.current()?.transferID === id) await probeSnapshot(id, true)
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
      if (!requested) {
        cancelIssue = 'Backend không chấp nhận yêu cầu hủy (phiên đã kết thúc, đang công bố hoặc không còn trong RAM).'
      }
    } catch (err) {
      cancelIssue = describeTransferError(err, 'Không thể gửi yêu cầu hủy phiên.')
    }
    const probe = await probeSnapshot(transferID, true)
    const current = trackerRef.current.current()
    const stillLost =
      !probe.backendMissing &&
      current?.transferID === transferID &&
      isRunning(current.state) &&
      trackerRef.current.snapshotFailures() >= MAX_SNAPSHOT_RETRIES
    if (cancelIssue && stillLost) {
      setTrackingError(cancelIssue)
      setForceResetAvailable(true)
    } else if (
      cancelIssue &&
      !probe.backendMissing &&
      current?.transferID === transferID &&
      isRunning(current.state)
    ) {
      setTrackingError(cancelIssue)
    }
  }

  const openProjectPage = (url: typeof RELEASES_URL | typeof PROJECT_URL | typeof VERIFY_URL) => {
    // Never navigate the privileged desktop WebView to an external page.
    const host = window as Window & { go?: unknown; runtime?: { BrowserOpenURL?: (url: string) => void } }
    if (isDesktop || hasDesktopRuntime || host.go || host.runtime) {
      if (typeof host.runtime?.BrowserOpenURL !== 'function') {
        setDiagnosticsMessage('Không thể mở trình duyệt. Hãy truy cập GitHub thủ công.')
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
      setDiagnosticsMessage('Đã sao chép thông tin chẩn đoán, không chứa mã hoặc đường dẫn tệp.')
    } catch {
      setDiagnosticsMessage('Không thể sao chép thông tin chẩn đoán.')
    }
  }

  const handleReset = (force = false) => {
    if (activeRunning && !(force && trackingLost && forceResetAvailable)) {
      setAppError('Phiên truyền vẫn có thể đang chạy. Hãy hủy phiên và chờ xác nhận trước khi đặt lại.')
      return
    }
    sessionEpoch.current++
    trackerRef.current.reset()
    snapshotInFlightRef.current = null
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
        ? 'Chỉ đặt lại giao diện, chưa xác nhận backend đã dừng. Phiên mới có thể bị từ chối BUSY; hãy kiểm tra lại engine trước khi thử.'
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
                    Thử đồng bộ lại
                  </button>
                  {!backendMissing && (
                    <button
                      type="button"
                      className="button secondary"
                      onClick={() => void handleCancelLostTransfer()}
                    >
                      Yêu cầu hủy phiên
                    </button>
                  )}
                  {forceResetAvailable && (
                    <button
                      type="button"
                      className="button secondary"
                      onClick={() => handleReset(true)}
                    >
                      {backendMissing ? 'Đặt lại giao diện' : 'Buộc đặt lại giao diện'}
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
                  aria-label="Đóng thông báo lỗi"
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
            onCopySendCode={isDesktop ? handleCopySendCode : undefined}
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
                  Phiên truyền
                </h1>
                <p>Xem các phiên được tạo trong lần mở này.</p>
              </header>

              <section className="panel narrow" aria-labelledby="history-list-title">
                <div className="panel-head">
                  <h2 id="history-list-title">Lịch sử phiên</h2>
                  <span className="state" id="history-count">
                    {sessions.length} phiên
                  </span>
                </div>

                {sessions.length === 0 ? (
                  <p className="empty" id="history-empty">
                    Chưa có phiên nào.{' '}
                    <button type="button" className="link-btn" onClick={() => changeRoute('gui')}>
                      Tạo mã gửi đầu tiên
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
                            <strong>{item.label}</strong>
                            <div className="session-meta">{item.timestamp} · {item.mock ? 'Mô phỏng' : 'Truyền thật'}</div>
                          </div>
                        </div>
                        <div className="file-meta">
                          {item.code && <code>{item.code} </code>}
                          <span className={`session-badge badge-${item.status.toLowerCase()}`}>
                            {item.statusText}
                          </span>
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
                    ? 'Thông tin kết nối và cấu hình động cơ truyền tệp.'
                    : 'Thông tin kết nối sẽ được hiển thị khi tích hợp backend.'}
                </p>
              </header>

              <section className="panel narrow" aria-labelledby="engine-status">
                <div className="panel-head">
                  <h2 id="engine-status">Trạng thái</h2>
                  <span className="state" data-ready={isDesktop && crocInfo?.available ? '' : undefined}>
                    {isDesktop && crocInfo?.available ? 'Sẵn sàng' : 'Chưa kết nối'}
                  </span>
                </div>

                <dl className="spec-list">
                  <div>
                    <dt>Chương trình Croc</dt>
                    <dd>{isDesktop ? (crocInfo?.available ? 'Worker Go' : 'Chưa phát hiện') : 'Chưa kiểm tra'}</dd>
                  </div>
                  <div>
                    <dt>Đường dẫn cài đặt</dt>
                    <dd>{isDesktop && crocInfo?.available ? 'bin/croccoc-engine.exe' : 'Chưa xác định'}</dd>
                  </div>
                  <div>
                    <dt>Phiên bản</dt>
                    <dd>{(isDesktop && crocInfo?.version) || 'Chưa xác định'}</dd>
                  </div>
                  {isDesktop && crocInfo?.relayLabel && (
                    <div>
                      <dt>Máy chủ Relay</dt>
                      <dd>{crocInfo.relayLabel}</dd>
                    </div>
                  )}
                  {isDesktop && (
                    <div>
                      <dt>Môi trường chạy</dt>
                      <dd>Ứng dụng desktop (Wails IPC)</dd>
                    </div>
                  )}
                  {isDesktop && crocInfo?.message && (
                    <div>
                      <dt>Thông tin engine</dt>
                      <dd>{describeTransferError(crocInfo.message, 'Hãy kiểm tra bộ truyền tệp và cấu hình relay.')}</dd>
                    </div>
                  )}
                </dl>

                <dl className="spec-list">
                  <div><dt>CrocCoc</dt><dd>{packageInfo.version}</dd></div>
                  <div><dt>Giấy phép</dt><dd>Apache-2.0</dd></div>
                </dl>
                {isDesktop && !useMock && <ReleaseTrustPanel trust={releaseTrust} openWebsite={() => openProjectPage(VERIFY_URL)} />}
                <div className="alert-actions" style={{ marginTop: '16px', flexWrap: 'wrap' }}>
                  <button type="button" className="button secondary" onClick={() => void checkForUpdate()} disabled={checkingRelease}>{checkingRelease ? 'Đang kiểm tra...' : 'Kiểm tra bản mới'}</button>
                  <button type="button" className={releaseAvailable ? 'button primary' : 'button secondary'} onClick={() => openProjectPage(RELEASES_URL)}>Xem bản phát hành</button>
                  <button type="button" className="button secondary" onClick={() => openProjectPage(PROJECT_URL)}>GitHub</button>
                  <button type="button" className="button secondary" onClick={() => void copyDiagnostics()}>Sao chép chẩn đoán</button>
                </div>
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
                      Chuyển đổi engine cho mục đích kiểm thử / gỡ lỗi:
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
                      title={transferBusy ? 'Không thể đổi engine trong khi truyền tệp' : undefined}
                    >
                      {useMock ? 'Chuyển sang Engine thật (Wails)' : 'Chuyển sang Chế độ mô phỏng'}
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
                ? `CrocCoc Desktop v${packageInfo.version} • Chuẩn truyền Croc PAKE`
                : 'Bản mô phỏng không truyền dữ liệu.'}
            </span>
          </footer>
        </main>
      </div>
    </div>
  )
}