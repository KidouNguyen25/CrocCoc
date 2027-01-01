import { useEffect, useRef, useState } from 'react'
import { locale, tr } from '../i18n.ts'
import type { InboxItem, TransferClient } from '../transfer.ts'
import '../panels.css'

function formatReceivedTime(receivedAt: string): string {
  const date = new Date(receivedAt)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
}

function isLongBody(body: string): boolean {
  return body.length > 400 || body.split(/\r\n|\r|\n/).length > 6
}

export function InboxPanel({
  client,
  items,
  onItemsChange,
  onOpenLink,
}: {
  client: TransferClient
  items: InboxItem[]
  onItemsChange: (items: InboxItem[]) => void
  onOpenLink: (url: string) => void
}) {
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set())
  const [copiedIds, setCopiedIds] = useState<Set<string>>(() => new Set())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const mountedRef = useRef(true)
  const copyTimersRef = useRef<Map<string, number>>(new Map())

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      copyTimersRef.current.forEach((timerId) => window.clearTimeout(timerId))
      copyTimersRef.current.clear()
    }
  }, [])

  if (items.length === 0) return null

  function toggleExpand(id: string) {
    setExpandedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  async function handleCopy(item: InboxItem) {
    setError('')
    try {
      await navigator.clipboard.writeText(item.body)
    } catch {
      if (mountedRef.current) setError(tr('Không thể chép vào bộ nhớ tạm.'))
      return
    }
    if (!mountedRef.current) return
    setCopiedIds((prev) => {
      const next = new Set(prev)
      next.add(item.id)
      return next
    })
    const existing = copyTimersRef.current.get(item.id)
    if (existing !== undefined) window.clearTimeout(existing)
    const timer = window.setTimeout(() => {
      copyTimersRef.current.delete(item.id)
      if (!mountedRef.current) return
      setCopiedIds((prev) => {
        if (!prev.has(item.id)) return prev
        const next = new Set(prev)
        next.delete(item.id)
        return next
      })
    }, 2000)
    copyTimersRef.current.set(item.id, timer)
  }

  async function handleClear(id: string) {
    if (!client.clearInbox || busy) return
    setBusy(true)
    setError('')
    try {
      const next = await client.clearInbox(id)
      if (mountedRef.current) onItemsChange(next)
    } catch {
      if (mountedRef.current) setError(tr('Không thể xóa tin nhắn.'))
    } finally {
      if (mountedRef.current) setBusy(false)
    }
  }

  return (
    <section className="panel" aria-labelledby="inbox-panel-title">
      <div className="panel-head">
        <h2 id="inbox-panel-title">{tr('Tin nhanh vừa nhận')}</h2>
        <button
          type="button"
          className="button secondary compact"
          disabled={busy || !client.clearInbox}
          onClick={() => void handleClear('')}
        >
          {tr('Xóa hết')}
        </button>
      </div>

      {error && (
        <p className="error-alert" role="alert">
          {error}
        </p>
      )}

      <ul className="file-list">
        {items.map((item) => {
          const long = isLongBody(item.body)
          const expanded = expandedIds.has(item.id)
          const copied = copiedIds.has(item.id)
          const trimmed = item.body.trim()
          const isLink = item.body.startsWith('http://') || item.body.startsWith('https://')

          return (
            <li key={item.id} className="inbox-row">
              <div className="inbox-row-head">
                <span className="inbox-sender">{item.peerName}</span>
                <span className="inbox-time">{formatReceivedTime(item.receivedAt)}</span>
              </div>
              <p className={long && !expanded ? 'inbox-body inbox-body-clamped' : 'inbox-body'}>
                {item.body}
              </p>
              <div className="inbox-row-foot">
                {long && (
                  <button
                    type="button"
                    className="link-btn"
                    onClick={() => toggleExpand(item.id)}
                  >
                    {expanded ? tr('Thu gọn') : tr('Xem thêm')}
                  </button>
                )}
                <div className="inbox-row-actions">
                  <button
                    type="button"
                    className="button secondary compact"
                    onClick={() => void handleCopy(item)}
                  >
                    {copied ? tr('Đã chép') : tr('Chép')}
                  </button>
                  {isLink && (
                    <button
                      type="button"
                      className="button secondary compact"
                      onClick={() => onOpenLink(trimmed)}
                    >
                      {tr('Mở liên kết')}
                    </button>
                  )}
                  <button
                    type="button"
                    className="button danger compact"
                    disabled={busy || !client.clearInbox}
                    onClick={() => void handleClear(item.id)}
                  >
                    {tr('Xóa')}
                  </button>
                </div>
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
