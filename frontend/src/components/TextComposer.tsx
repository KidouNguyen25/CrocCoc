import { tr } from '../i18n.ts'
import { useEffect, useRef, useState } from 'react'
import type { DeviceView, InboxItem } from '../transfer.ts'
import { describeTransferError } from '../utils/transferErrors.ts'

interface Props {
  device: DeviceView
  onSend: (deviceID: string, kind: InboxItem['kind'], body: string) => Promise<void>
  onClose: () => void
}

/** Sends a short text or link to one paired device. */
export function TextComposer({ device, onSend, onClose }: Props) {
  const [body, setBody] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const input = useRef<HTMLTextAreaElement>(null)
  useEffect(() => input.current?.focus(), [])

  async function send(kind: InboxItem['kind'], text: string) {
    if (!text.trim() || busy) return
    setBusy(true)
    setError('')
    try {
      await onSend(device.deviceID, kind, text)
      onClose()
    } catch (err) {
      setError(describeTransferError(err, tr('Không gửi được văn bản. Hãy thử lại.')))
      setBusy(false)
    }
  }

  async function sendClipboard() {
    try {
      const text = await navigator.clipboard.readText()
      if (text.trim()) await send('clipboard', text)
      else setError(tr('Bộ nhớ tạm đang trống.'))
    } catch {
      setError(tr('Không thể đọc bộ nhớ tạm. Hãy dán nội dung vào ô bên trên.'))
    }
  }

  return (
    <form className="text-composer" onSubmit={e => { e.preventDefault(); void send(/^https?:\/\/\S+$/i.test(body.trim()) ? 'url' : 'text', body) }}>
      <textarea
        ref={input}
        rows={3}
        value={body}
        aria-label={tr(`Văn bản gửi tới ${device.displayName}`)}
        placeholder={tr('Nhập văn bản hoặc liên kết')}
        onChange={e => { setBody(e.target.value); setError('') }}
        onKeyDown={e => {
          if (e.key === 'Escape') onClose()
          if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) e.currentTarget.form?.requestSubmit()
        }}
      />
      {error && <p className="panel-note" data-error="" role="alert">{error}</p>}
      <div className="alert-actions">
        <button type="submit" className="button primary compact" disabled={busy || !body.trim()}>{tr('Gửi văn bản')}</button>
        <button type="button" className="button secondary compact" disabled={busy} onClick={() => void sendClipboard()}>{tr('Gửi clipboard')}</button>
        <button type="button" className="button compact quiet" onClick={onClose}>{tr('Đóng')}</button>
      </div>
    </form>
  )
}
