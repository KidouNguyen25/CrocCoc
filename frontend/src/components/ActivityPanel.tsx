import { tr, locale } from '../i18n.ts'
import type { ReactNode } from 'react'
import type { ResumeSessionSummary, TransferClient } from '../transfer.ts'
import { formatBytes } from '../utils/formatters.ts'
import { isFinishedState } from '../utils/history.ts'
import type { SessionHistoryItem } from '../App.tsx'
import { StatsPanel } from './StatsPanel.tsx'

interface Props {
  client: TransferClient
  sessions: SessionHistoryItem[]
  resumeSessions: ResumeSessionSummary[]
  resumeError: string
  resumingTransferID: string
  busy: boolean
  onResume: (session: ResumeSessionSummary) => void
  onOpen: (transferID: string) => void
  onOpenFolder?: (transferID: string) => void
  onClearHistory: () => void
  onStartSend: () => void
  /** Running transfers and the device queue. */
  children?: ReactNode
}

export function ActivityPanel({
  client, sessions, resumeSessions, resumeError, resumingTransferID, busy, onResume, onOpen, onOpenFolder, onClearHistory, onStartSend, children,
}: Props) {
  return (
    <section className="screen" id="phien" aria-labelledby="history-title">
      <header className="intro">
        <h1 id="history-title" tabIndex={-1}>{tr('Hoạt động')}</h1>
        <p>{tr('Phiên đang chạy, tệp chờ gửi, lịch sử và thống kê của máy này.')}</p>
      </header>

      {children}

      {resumeError && <p className="error-alert" role="alert">{resumeError}</p>}
      {resumeSessions.length > 0 && (
        <section className="panel" aria-labelledby="resume-list-title">
          <div className="panel-head">
            <h2 id="resume-list-title">{tr('Phiên bị gián đoạn')}</h2>
            <span className="pill pill-round pill-neutral">{resumeSessions.length}</span>
          </div>
          <p className="panel-note">{tr('CrocCoc xác minh lại thiết bị và dữ liệu dang dở rồi truyền tiếp phần còn thiếu.')}</p>
          <ul className="file-list">
            {resumeSessions.map(item => (
              <li key={item.transferID}>
                <div className="file-label">
                  <span className="file-icon-box" aria-hidden="true"><svg className="icon"><use href={item.role === 'send' ? '#i-send' : '#i-receive'} /></svg></span>
                  <div>
                    <strong>{item.role === 'send' ? tr('Gửi dang dở') : tr('Nhận dang dở')}</strong>
                    <div className="session-meta">{tr(`${item.fileCount} mục · ${formatBytes(item.totalBytes)} · hết hạn ${new Date(item.expiresAt).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })}`)}</div>
                  </div>
                </div>
                <button type="button" className="button primary compact" disabled={busy || Boolean(resumingTransferID)} onClick={() => onResume(item)}>
                  {resumingTransferID === item.transferID ? tr('Đang khôi phục…') : tr('Tiếp tục')}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section className="panel" aria-labelledby="history-list-title">
        <div className="panel-head">
          <h2 id="history-list-title">{tr('Lịch sử')}</h2>
          {sessions.some(item => item.restored || isFinishedState(item.status)) && (
            <button type="button" className="button secondary compact" onClick={onClearHistory}>{tr('Xóa lịch sử')}</button>
          )}
        </div>
        {sessions.length === 0 ? (
          <p className="empty">
            {tr('Chưa có phiên nào.')}{' '}
            <button type="button" className="link-btn" onClick={onStartSend}>{tr('Gửi tệp đầu tiên')}</button>
          </p>
        ) : (
            <ul className="file-list history-list">
              {sessions.map(item => (
                <li key={`${item.mock ? 'mock' : 'desktop'}:${item.id}`}>
                  <div className="file-label">
                    <span className="file-icon-box" data-kind={item.direction === 'receive' ? 'dir' : 'file'} aria-hidden="true">
                      <svg className="icon"><use href={item.direction === 'send' ? '#i-send' : '#i-receive'} /></svg>
                    </span>
                    <div>
                      <strong>{tr(item.label)}</strong>
                      <div className="session-meta">{item.timestamp}{item.mock ? ` · ${tr('Mô phỏng')}` : ''}</div>
                    </div>
                  </div>
                  <div className="file-meta">
                    <span className={`session-badge badge-${item.status.toLowerCase()}`}>{tr(item.statusText)}</span>
                    {!item.restored && item.direction === 'receive' && item.status === 'COMPLETED' && onOpenFolder && (
                      <button type="button" className="button tonal-leaf compact" onClick={() => onOpenFolder(item.id)}>{tr('Mở thư mục')}</button>
                    )}
                    {!item.restored && <button type="button" className="button secondary compact" onClick={() => onOpen(item.id)}>{tr('Mở phiên')}</button>}
                  </div>
                </li>
              ))}
            </ul>
        )}
      </section>

      <StatsPanel client={client} />
    </section>
  )
}
