import { tr } from '../i18n.ts'
import type { TransferUpdate } from '../transfer.ts'
import { calculateETA, computeProgressPercent, formatBytes, formatSpeed, STATE_LABELS } from '../utils/formatters.ts'

export interface TransferInfo {
  direction: 'send' | 'receive'
  label: string
  peerID?: string
  peerName?: string
  route?: 'sender' | 'receiver' | 'default'
}

interface Props {
  updates: TransferUpdate[]
  infoOf: (transferID: string) => TransferInfo | undefined
  onOpen: (transferID: string) => void
  onCancel: (transferID: string) => void
}

export function ActiveTransfers({ updates, infoOf, onOpen, onCancel }: Props) {
  return updates.map(item => {
    const info = infoOf(item.transferID)
    const percent = computeProgressPercent(item.bytesTransferred, item.bytesTotal)
    const receiving = info?.direction === 'receive'
    const stateText = tr(STATE_LABELS[item.state] || item.state)
    const eta = item.state === 'TRANSFERRING' ? calculateETA(item.bytesTransferred, item.bytesTotal, item.bytesPerSecond) : ''
    return (
      <article className="active-transfer-card" key={item.transferID} aria-label={info ? tr(info.label) : stateText}>
        <div className="active-transfer-head">
          <div className="active-transfer-title">
            <svg className="icon" aria-hidden="true"><use href={receiving ? '#i-receive' : '#i-send'} /></svg>
            <span>{info ? tr(info.label) : receiving ? tr('Nhận') : tr('Gửi')}</span>
            {info?.route && <span className="pill pill-neutral">{info.route === 'default' ? tr('Qua relay') : tr('Trong LAN')}</span>}
          </div>
          <div className="alert-actions">
            <button type="button" className="button secondary compact" onClick={() => onOpen(item.transferID)}>{tr('Mở phiên')}</button>
            <button type="button" className="button danger compact" disabled={item.state === 'FINALIZING' || item.state === 'CANCELLING'} onClick={() => onCancel(item.transferID)}>{tr('Hủy')}</button>
          </div>
        </div>
        <div className="progress-track" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent === undefined ? undefined : Math.round(percent)}>
          {percent === undefined
            ? <div className="progress-bar-indeterminate" />
            : <div className="progress-bar-fill" data-tone={receiving ? 'amber' : undefined} style={{ width: `${percent}%` }} />}
        </div>
        <div className="transfer-metrics">
          <span className="metric-file">{item.currentFile || stateText}</span>
          <span>
            {[
              percent !== undefined && `${Math.round(percent)}%`,
              item.bytesTotal !== undefined && item.bytesTransferred !== undefined && `${formatBytes(item.bytesTransferred)} / ${formatBytes(item.bytesTotal)}`,
              item.bytesPerSecond ? formatSpeed(item.bytesPerSecond) : '',
              eta && `${tr('Còn')} ${eta}`,
            ].filter(Boolean).join(' · ')}
          </span>
        </div>
      </article>
    )
  })
}
