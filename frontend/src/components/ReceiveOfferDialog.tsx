import { tr, locale } from '../i18n.ts'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReceiveOffer } from '../transfer.ts'
import { formatBytes } from '../utils/formatters.ts'
import { isDangerousFileName } from '../utils/safety.ts'

interface ReceiveOfferDialogProps {
  offer: ReceiveOffer
  /** Name of the paired device. Set for an offer that the user did not ask for. */
  sender?: string
  outputDir?: string
  collisionPolicy?: 'rename' | 'reject'
  onDecide: (accept: boolean, paths?: string[]) => void
  disabled?: boolean
  error?: string
}

export function ReceiveOfferDialog({
  offer,
  sender,
  outputDir,
  collisionPolicy = 'rename',
  onDecide,
  disabled = false,
  error,
}: ReceiveOfferDialogProps) {
  const { fileCount, totalBytes, items, expiresAt } = offer
  const leaves = useMemo(() => {
    const parents = new Set(items.map(item => item.path.slice(0, item.path.lastIndexOf('/'))).filter((path, index) => items[index].path.includes('/') && path))
    return items.filter(item => item.type === 'file' || (item.type === 'directory' && !parents.has(item.path)))
  }, [items])
  const [selected, setSelected] = useState(() => new Set(leaves.map(item => item.path)))
  const selectedItems = leaves.filter(item => selected.has(item.path))
  const selectedBytes = selectedItems.reduce((sum, item) => sum + BigInt(item.sizeBytes || '0'), 0n)
  const dangerousItems = useMemo(
    () => (offer.selective ? selectedItems : items).filter(item => item.type === 'file' && isDangerousFileName(item.path)),
    [offer.selective, selectedItems, items],
  )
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

        if (e.shiftKey && (document.activeElement === firstElement || document.activeElement === dialogRef.current)) {
          e.preventDefault()
          lastElement?.focus()
        } else if (!e.shiftKey && (document.activeElement as HTMLElement | null) === lastElement) {
          e.preventDefault()
          firstElement?.focus()
        }
      }
    }

    document.addEventListener('keydown', handleKeyDown)

    // An offer can appear while the user types, so Enter must not accept it.
    const focusTarget = sender ? dialogRef.current :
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
  const collisionLabel = collisionPolicy === 'reject' ? tr('Từ chối ghi đè') : tr('Tự động đổi tên')

  return (
    <div className="modal-backdrop" role="presentation">
      <div
        ref={dialogRef}
        className="offer-dialog-card"
        role="dialog"
        tabIndex={-1}
        aria-modal="true"
        aria-labelledby="offer-title"
      >
        <div className="offer-header">
          <div className="offer-meta-row">
            <span className="offer-badge">
              {tr('YÊU CẦU TRUYỀN TỆP')}{expiryLabel ? ` · ${expiryLabel}` : ''}
            </span>
            <span className="pill pill-round pill-leaf">{tr('Mã hóa đầu cuối')}</span>
          </div>
          <h3 id="offer-title">
            {sender ? tr(`${sender} muốn gửi cho bạn ${fileCount} mục`) : tr(`Người gửi muốn gửi cho bạn ${fileCount} mục`)}
          </h3>
          <p className="offer-summary">
            {outputDir ? `${outputDir} · ` : ''}{collisionLabel} · {tr('Tổng dung lượng:')} <strong>{formatBytes(totalBytes)}</strong>
          </p>
        </div>

        {offer.selective && (
          <div className="offer-select-bar">
            <div className="offer-select-links">
              <button type="button" className="link-btn" disabled={disabled} onClick={() => setSelected(new Set(leaves.map(item => item.path)))}>
                {tr('Chọn tất cả')}
              </button>
              <span style={{ color: 'var(--faint)' }}>·</span>
              <button type="button" className="button" style={{ minHeight: 'auto', padding: 0, fontSize: '12px', color: 'var(--muted)' }} disabled={disabled} onClick={() => setSelected(new Set())}>
                {tr('Bỏ chọn tất cả')}
              </button>
            </div>
            <span className="offer-select-count" aria-live="polite">
              {tr(`Đã chọn ${selectedItems.length}/${leaves.length} mục • ${formatBytes(selectedBytes.toString())}`)}
            </span>
          </div>
        )}

        <div className="offer-items-box">
          <ul className="offer-items-list" role="list">
            {(offer.selective ? leaves : items).map((item, index) => {
              const checked = !offer.selective || selected.has(item.path)
              return (
                <li key={index} className="offer-item" data-unchecked={!checked ? '' : undefined}>
                  <span className="file-label" style={{ flex: 1, minWidth: 0 }}>
                    {offer.selective && (
                      <input
                        type="checkbox"
                        aria-label={tr(`Nhận ${item.path}`)}
                        checked={checked}
                        disabled={disabled}
                        onChange={e => setSelected(previous => {
                          const next = new Set(previous)
                          if (e.target.checked) next.add(item.path)
                          else next.delete(item.path)
                          return next
                        })}
                      />
                    )}
                    <svg className="icon" aria-hidden="true" style={{ color: item.type === 'directory' ? 'var(--leaf)' : 'var(--muted)' }}>
                      <use href={item.type === 'directory' ? '#i-folder' : '#i-file'} />
                    </svg>
                    <span className="offer-item-path" title={item.path}>
                      {item.path}
                    </span>
                  </span>
                  {item.sizeBytes !== undefined && item.sizeBytes !== '' && (
                    <span className="file-meta">{formatBytes(item.sizeBytes)}</span>
                  )}
                </li>
              )
            })}
          </ul>
        </div>

        {dangerousItems.length > 0 && (
          <div className="offer-danger-box" role="alert">
            {tr(`Cảnh báo tệp thực thi/kịch bản: ${dangerousItems.map(i => i.path.split(/[\\/]/).pop()).slice(0, 3).join(', ')}. CrocCoc không bao giờ tự chạy tệp sau khi nhận.`)}
          </div>
        )}

        <div className="offer-safety-box">
          {tr('CrocCoc kiểm tra toàn vẹn SHA-256 và không bao giờ ghi đè tệp đã có sẵn.')}
        </div>

        {error && <p role="alert" className="panel-note" data-error="">{error}</p>}
        <div className="offer-actions">
          <button
            type="button"
            className="button danger"
            onClick={() => onDecide(false)}
            disabled={disabled}
          >
            {tr('Từ chối')}
          </button>
          <button
            type="button"
            className="button primary btn-accept"
            autoFocus={!sender}
            onClick={() => onDecide(true, offer.selective ? selectedItems.map(item => item.path) : undefined)}
            disabled={disabled || (offer.selective && selectedItems.length === 0)}
          >
            {offer.selective
              ? `${tr('Chấp nhận tải về')} (${formatBytes(selectedBytes.toString())})`
              : tr('Chấp nhận tải về')}
          </button>
        </div>
      </div>
    </div>
  )
}
