import { tr, locale } from '../i18n.ts'
import { useState } from 'react'
import type { QueueItem, TransferClient } from '../transfer.ts'
import { describeTransferError } from '../utils/transferErrors.ts'

const STATE_TEXT: Record<string, string> = {
  pending: 'Đang chờ',
  paused: 'Đang tạm dừng',
  sending: 'Đang gửi',
  completed: 'Đã gửi',
  failed: 'Chưa gửi được',
  cancelled: 'Đã hủy',
  expired: 'Hết hạn',
}

function tone(state: string): string {
  if (state === 'completed') return 'pill-leaf'
  if (state === 'failed') return 'pill-danger'
  return state === 'sending' || state === 'paused' ? 'pill-amber' : 'pill-neutral'
}

/** Items that still have something to send. */
export function openQueueItems(items: QueueItem[]): QueueItem[] {
  return items.filter(item => item.state === 'pending' || item.state === 'paused' || item.state === 'sending' || item.state === 'failed')
}

export function QueuePanel({ client, items }: { client: TransferClient; items: QueueItem[] }) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  if (!client.updateQueueItem || items.length === 0) return null

  async function run(action: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (err) {
      setError(describeTransferError(err, tr('Thao tác hàng đợi thất bại.')))
    } finally {
      setBusy(false)
    }
  }
  const update = (item: QueueItem, action: 'pause' | 'resume' | 'cancel' | 'retry_now' | 'delete') => void run(() => client.updateQueueItem!(item.id, action, 0))

  return (
    <section className="panel" aria-labelledby="queue-list-title">
      <div className="panel-head">
        <h2 id="queue-list-title">{tr('Gửi tới thiết bị')}</h2>
        {client.pruneSendQueue && items.length > openQueueItems(items).length && (
          <button type="button" className="button secondary compact" disabled={busy} onClick={() => void run(() => client.pruneSendQueue!())}>{tr('Dọn mục đã xong')}</button>
        )}
      </div>
      {error && <p className="error-alert" role="alert">{error}</p>}
      <ul className="file-list">
        {items.map(item => {
          const problem = item.recipients.find(recipient => recipient.state !== 'completed' && recipient.lastError)?.lastError ?? item.lastError
          const open = openQueueItems([item]).length > 0
          return (
            <li key={item.id} className="queue-item">
              <div className="file-label">
                <span className="file-icon-box" data-kind={item.kind === 'folder' ? 'dir' : 'file'} aria-hidden="true">
                  <svg className="icon"><use href={item.kind === 'folder' ? '#i-folder' : '#i-file'} /></svg>
                </span>
                <div>
                  <strong>{item.label}</strong>
                  <div className="queue-recipients">
                    {item.recipients.map(recipient => (
                      <span key={recipient.deviceID} className={`pill pill-round ${tone(recipient.state)}`}>{recipient.label}: {tr(STATE_TEXT[recipient.state] ?? recipient.state)}</span>
                    ))}
                  </div>
                  {open && problem && <p className="queue-problem">{describeTransferError(problem, tr('Lần gửi trước chưa thành công. CrocCoc sẽ thử lại.'))}</p>}
                  {open && item.state !== 'sending' && <p className="session-meta">{tr(`Tự gửi khi thiết bị trực tuyến, đến ${new Date(item.expiresAt).toLocaleDateString(locale())}`)}</p>}
                </div>
              </div>
              <div className="file-meta">
                {item.state === 'pending' && <button type="button" className="button secondary compact" disabled={busy} onClick={() => update(item, 'pause')}>{tr('Tạm dừng')}</button>}
                {item.state === 'paused' && <button type="button" className="button tonal-leaf compact" disabled={busy} onClick={() => update(item, 'resume')}>{tr('Tiếp tục')}</button>}
                {(item.state === 'failed' || (item.state === 'pending' && problem)) && <button type="button" className="button tonal-leaf compact" disabled={busy} onClick={() => update(item, 'retry_now')}>{tr('Thử lại ngay')}</button>}
                {open
                  ? <button type="button" className="button danger compact" disabled={busy} onClick={() => update(item, 'cancel')}>{tr('Hủy')}</button>
                  : <button type="button" className="button compact quiet" disabled={busy} onClick={() => update(item, 'delete')}>{tr('Xóa')}</button>}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
