import { tr } from '../i18n.ts'
import { useEffect, useState } from 'react'
import type { FinishCountdown } from '../transfer.ts'

interface Props {
  toast: string
  onCloseToast: () => void
  /** Name of the device that makes this computer play a sound. */
  findingName?: string
  onStopFinding: () => void
  countdown?: FinishCountdown
  onCancelCountdown: () => void
}

/** Messages that can appear on every screen. */
export function Notices({ toast, onCloseToast, findingName, onStopFinding, countdown, onCancelCountdown }: Props) {
  const [left, setLeft] = useState(0)
  useEffect(() => {
    if (!countdown) return
    const end = Date.now() + (countdown.seconds ?? 60) * 1000
    const tick = () => setLeft(Math.max(0, Math.ceil((end - Date.now()) / 1000)))
    tick()
    const timer = window.setInterval(tick, 500)
    return () => window.clearInterval(timer)
  }, [countdown])

  return (
    <div className="notices">
      {countdown && (
        <div className="notice" data-tone="amber" role="alertdialog" aria-labelledby="countdown-title">
          <strong id="countdown-title">{countdown.action === 'shutdown' ? tr(`Máy sẽ tắt sau ${left} giây`) : tr(`Máy sẽ ngủ sau ${left} giây`)}</strong>
          <button type="button" className="button primary compact" autoFocus onClick={onCancelCountdown}>{tr('Hủy')}</button>
        </div>
      )}
      {findingName !== undefined && (
        <div className="notice" data-tone="amber" role="alert">
          <strong>{findingName ? tr(`${findingName} đang tìm máy này`) : tr('Một thiết bị đang tìm máy này')}</strong>
          <button type="button" className="button primary compact" onClick={onStopFinding}>{tr('Tắt âm thanh')}</button>
        </div>
      )}
      <div role="status" aria-live="polite">
        {toast && (
          <div className="notice">
            <span>{toast}</span>
            <button type="button" className="button compact quiet" onClick={onCloseToast}>{tr('Đóng')}</button>
          </div>
        )}
      </div>
    </div>
  )
}
