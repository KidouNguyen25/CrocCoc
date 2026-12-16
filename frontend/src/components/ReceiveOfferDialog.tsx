import { tr, locale } from '../i18n.ts'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReceiveOffer } from '../transfer.ts'
import { formatBytes } from '../utils/formatters.ts'

interface ReceiveOfferDialogProps {
  offer: ReceiveOffer
  onDecide: (accept: boolean, paths?: string[]) => void
  disabled?: boolean
  error?: string
}

export function ReceiveOfferDialog({ offer, onDecide, disabled = false, error }: ReceiveOfferDialogProps) {
  const { fileCount, totalBytes, items, expiresAt } = offer
  const leaves = useMemo(() => {
    const parents = new Set(items.map(item => item.path.slice(0, item.path.lastIndexOf('/'))).filter((path, index) => items[index].path.includes('/') && path))
    return items.filter(item => item.type === 'file' || (item.type === 'directory' && !parents.has(item.path)))
  }, [items])
  const [selected, setSelected] = useState(() => new Set(leaves.map(item => item.path)))
  const selectedItems = leaves.filter(item => selected.has(item.path))
  const selectedBytes = selectedItems.reduce((sum, item) => sum + BigInt(item.sizeBytes || '0'), 0n)
  const dialogRef = useRef<HTMLDivElement>(null)
  const previouslyFocused = useRef<HTMLElement | null>(null)
  const disabledRef = useRef(disabled)
  const onDecideRef = useRef(onDecide)

  useEffect(() => {
    disabledRef.current = disabled
    onDecideRef.current = onDecide
  }, [disabled, onDecide])

  useEffect(() => {
    previouslyFocused.current = document.activeElement as HTMLElement | null

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !disabledRef.current) {
        e.preventDefault()
        onDecideRef.current(false)
        return
      }
      if (e.key === 'Tab') {
        const focusableElements = dialogRef.current?.querySelectorAll<HTMLElement>(
          'button:not(:disabled), [href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])',
        )
        const firstElement = focusableElements?.[0] as HTMLElement | undefined
        const lastElement = focusableElements?.[focusableElements.length - 1] as HTMLElement | undefined

        if (e.shiftKey && document.activeElement === firstElement) {
          e.preventDefault()
          lastElement?.focus()
        } else if (!e.shiftKey && (document.activeElement as HTMLElement | null) === lastElement) {
          e.preventDefault()
          firstElement?.focus()
        }
      }
    }

    document.addEventListener('keydown', handleKeyDown)

    const focusTarget =
      dialogRef.current?.querySelector<HTMLElement>('button[autoFocus]') ||
      dialogRef.current?.querySelector<HTMLElement>('.btn-accept')
    const focusTimer = setTimeout(() => focusTarget?.focus(), 0)

    return () => {
      clearTimeout(focusTimer)
      document.removeEventListener('keydown', handleKeyDown)
      previouslyFocused.current?.focus()
    }
  }, [])

  const expiryLabel = expiresAt
    ? new Date(expiresAt).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', second: '2-digit' })
    : ''

  return (
    <div className="modal-backdrop" role="presentation">
      <div
        ref={dialogRef}
        className="offer-dialog-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby="offer-title"
      >
        <div className="offer-header">
          <span className="offer-badge">{tr('YÊU CẦU TRUYỀN TỆP')}</span>
          <h3 id="offer-title">{tr('Bên gửi muốn gửi cho bạn:')}</h3>
          <p className="offer-summary">
            <strong>{fileCount}</strong> {tr('tệp / thư mục • Tổng dung lượng:')} <strong>{formatBytes(totalBytes)}</strong>
            {expiryLabel && <> {tr('• Hết hạn lúc:')} <strong>{expiryLabel}</strong></>}
          </p>
        </div>

        {offer.selective && (
          <div className="offer-summary">
            <button type="button" className="button secondary" disabled={disabled} onClick={() => setSelected(new Set(leaves.map(item => item.path)))}>{tr('Chọn tất cả')}</button>
            {' '}
            <button type="button" className="button secondary" disabled={disabled} onClick={() => setSelected(new Set())}>{tr('Bỏ chọn tất cả')}</button>
            <p aria-live="polite">{tr(`Đã chọn ${selectedItems.length}/${leaves.length} mục • ${formatBytes(selectedBytes.toString())}`)}</p>
          </div>
        )}
        <div className="offer-items-box">
          <ul className="offer-items-list" role="list">
            {(offer.selective ? leaves : items).map((item, index) => (
              <li key={index} className="offer-item">
                <span className="file-label">
                  {offer.selective && <input type="checkbox" aria-label={tr(`Nhận ${item.path}`)} checked={selected.has(item.path)} disabled={disabled} onChange={e => setSelected(previous => { const next = new Set(previous); if (e.target.checked) next.add(item.path); else next.delete(item.path); return next })} />}
                  <svg className="icon" aria-hidden="true">
                    <use href="#i-file" />
                  </svg>
                  <span className="offer-item-path" title={item.path}>
                    {item.path}
                  </span>
                </span>
                {item.sizeBytes !== undefined && item.sizeBytes !== '' && (
                  <span className="file-meta">{formatBytes(item.sizeBytes)}</span>
                )}
              </li>
            ))}
          </ul>
        </div>

        {error && <p role="alert" className="panel-note" data-error="">{error}</p>}
        <div className="offer-actions">
          <button
            type="button"
            className="button secondary"
            onClick={() => onDecide(false)}
            disabled={disabled}
          >
            {tr('Từ chối')}
          </button>
          <button
            type="button"
            className="button primary btn-accept"
            autoFocus
            onClick={() => onDecide(true, offer.selective ? selectedItems.map(item => item.path) : undefined)}
            disabled={disabled || (offer.selective && selectedItems.length === 0)}
          >
            {tr('Chấp nhận tải về')}
          </button>
        </div>
      </div>
    </div>
  )
}