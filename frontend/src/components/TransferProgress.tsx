import { tr } from '../i18n.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { ConnectionQR } from './ConnectionQR.tsx'
import { useEffect, useRef, useState } from 'react'
import { estimateSpeed, pushSpeedSample, toSafeBytes } from '../utils/speed.ts'
import type { SpeedSample } from '../utils/speed.ts'
import type { TransferUpdate } from '../transfer.ts'
import { isRunning } from '../transfer.ts'
import {
  computeProgressPercent,
  formatBytes,
  formatSpeed,
  calculateETA,
  STATE_LABELS,
  STATE_DESCRIPTIONS,
} from '../utils/formatters.ts'

interface TransferProgressProps {
  update?: TransferUpdate
  connectionCode?: string
  direction: 'send' | 'receive'
  isDesktop?: boolean
  hideQR?: boolean
  onCopySendCode?: () => Promise<void>
  onCancel: () => void
  onReset: () => void
}

export function TransferProgress({
  update,
  connectionCode,
  direction,
  isDesktop = false,
  hideQR = false,
  onCopySendCode,
  onCancel,
  onReset,
}: TransferProgressProps) {
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState('')
  const [estimatedSpeed, setEstimatedSpeed] = useState<number>()
  const speedRef = useRef<{ id?: string; samples: SpeedSample[] }>({ samples: [] })

  // The host does not report a rate, so estimate it from successive progress updates.
  useEffect(() => {
    const id = update?.transferID
    if (speedRef.current.id !== id) {
      speedRef.current = { id, samples: [] }
      setEstimatedSpeed(undefined)
    }
    if (update?.state !== 'TRANSFERRING') return
    const bytes = toSafeBytes(update.bytesTransferred)
    if (bytes === undefined) return
    speedRef.current.samples = pushSpeedSample(speedRef.current.samples, Date.now(), bytes)
    setEstimatedSpeed(estimateSpeed(speedRef.current.samples))
  }, [update])

  if (!update || update.state === 'IDLE') return null

  const {
    state,
    progress,
    bytesTransferred,
    bytesTotal,
    bytesPerSecond,
    currentFile,
    message,
    error,
    partialOutput,
    cleanupPending,
  } = update

  const computedProgress = computeProgressPercent(bytesTransferred, bytesTotal) ?? (!isDesktop && typeof progress === 'number' && Number.isFinite(progress) && progress >= 0 && progress <= 100 ? progress : undefined)
  const active = isRunning(state)
  const codeToShow = update.connectionCode || connectionCode
  const speed = bytesPerSecond ?? (state === 'TRANSFERRING' ? estimatedSpeed : undefined)
  const eta = state === 'TRANSFERRING' ? calculateETA(bytesTransferred, bytesTotal, speed) : ''

  const handleCopyCode = async () => {
    if (!codeToShow) return
    setCopyError('')
    if (isDesktop) {
      if (!onCopySendCode) {
        setCopyError(tr('Chưa xác minh được chế độ sao chép an toàn. Vui lòng đọc mã trực tiếp trên màn hình.'))
        return
      }
      try {
        await onCopySendCode()
        setCopied(true)
        setTimeout(() => setCopied(false), 2000)
      } catch (err) {
        setCopyError(
          describeTransferError(err, tr('Không thể sao chép mã an toàn (COPY_UNSAFE). Vui lòng đọc mã trực tiếp trên màn hình.')),
        )
      }
      return
    }
    try {
      await navigator.clipboard.writeText(codeToShow)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      setCopyError(tr('Không thể sao chép trong chế độ xem trước. Vui lòng chép thủ công.'))
    }
  }

  return (
    <div className={`transfer-status-box card-state-${state.toLowerCase()}`} aria-live="polite">
      {/* State Header */}
      <div className="status-header">
        <div className="status-badge-inline">
          <span className={`status-dot dot-${state.toLowerCase()} ${active ? 'pulse' : ''}`} />
          <span className="state-name">{tr(STATE_LABELS[state] || state)}</span>
        </div>
        {active ? (
          <button
            type="button"
            className="button danger"
            onClick={() => onCancel()}
            disabled={state === 'FINALIZING' || state === 'CANCELLING'}
            title={state === 'FINALIZING' ? tr('Đã qua mốc hủy phiên') : tr('Hủy phiên truyền tệp này')}
          >
            {tr('Hủy phiên')}
          </button>
        ) : (
          <button
            type="button"
            className="button secondary"
            onClick={onReset}
            title={tr('Tạo phiên mới')}
          >
            {direction === 'send' ? tr('Gửi tệp khác') : tr('Nhận tệp khác')}
          </button>
        )}
      </div>

      {/* Description / Message */}
      <p className="status-desc">
        {error ? describeTransferError(error, STATE_DESCRIPTIONS[state]) : tr(message || STATE_DESCRIPTIONS[state])}
      </p>

      {/* Progress Bar during active transfer */}
      {(state === 'TRANSFERRING' || state === 'FINALIZING') && (
        <div className="progress-track" role="progressbar" aria-valuenow={computedProgress !== undefined ? Math.round(computedProgress) : undefined} aria-valuemin={0} aria-valuemax={100}>
          {computedProgress !== undefined ? (
            <div
              className="progress-bar-fill"
              style={{ width: `${Math.min(100, Math.max(0, computedProgress))}%` }}
            />
          ) : (
            <div className="progress-bar-indeterminate" />
          )}
        </div>
      )}

      {/* Transfer Metrics */}
      {(state === 'TRANSFERRING' || state === 'FINALIZING' || state === 'COMPLETED') && (
        <div className="transfer-metrics">
          {currentFile && (
            <span title={currentFile}>{tr('Tệp:')} {currentFile}</span>
          )}
          {bytesTransferred !== undefined && (
            <span>
              {formatBytes(bytesTransferred)}
              {bytesTotal !== undefined && ` / ${formatBytes(bytesTotal)}`}
              {computedProgress !== undefined && ` (${Math.round(computedProgress)}%)`}
            </span>
          )}
          {speed !== undefined && speed > 0 && (
            <span>{tr('Tốc độ:')} {formatSpeed(speed)}</span>
          )}
          {eta && <span>{tr('Còn')} ~{eta}</span>}
        </div>
      )}

      {/* Copy Code banner for Sender if waiting */}
      {!hideQR && direction === 'send' && codeToShow && (state === 'WAITING_FOR_PEER' || state === 'PREPARING') && (
        <div style={{ marginTop: '8px' }}>
          {copyError && (
            <div className="error-alert" role="alert" style={{ marginTop: '8px', marginBottom: '8px' }}>
              <span>{copyError}</span>
            </div>
          )}
          <p className="panel-note" style={{ margin: '4px 0 0' }}>
            {tr('Chia sẻ mã với người nhận. Quá trình truyền sẽ tự động bắt đầu khi người nhận kết nối.')}
          </p>
          <ConnectionQR code={codeToShow} key={update.transferID} />
        </div>
      )}

      {/* Warnings */}
      {partialOutput && (
        <div className="error-alert" role="alert" style={{ marginTop: '8px', marginBottom: 0 }}>
          <span>{tr('⚠ Thư mục đích có thể chứa tệp chưa hoàn chỉnh. Hãy kiểm tra trước khi thử lại.')}</span>
        </div>
      )}
      {cleanupPending && (
        <div className="error-alert" role="alert" style={{ marginTop: '8px', marginBottom: 0 }}>
          <span>{tr('⚠ Hệ thống đang dọn tài nguyên phiên trước. Phiên mới tạm thời bị khóa.')}</span>
        </div>
      )}
    </div>
  )
}