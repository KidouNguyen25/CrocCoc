import { tr } from '../i18n.ts'
import { useState } from 'react'
import type { ReactNode } from 'react'
import type { DeviceIdentity, DeviceView, InboxItem, LANDiscoverySnapshot, TransferUpdate, VisibilityMode } from '../transfer.ts'
import { findConnectionCode, normalizeReceiveCode } from '../utils/receiveCode.ts'
import { computeProgressPercent } from '../utils/formatters.ts'
import { DeviceIcon, deviceStatus, isUsable } from './common.tsx'
import { TextComposer } from './TextComposer.tsx'

interface HomePanelProps {
  identity?: DeviceIdentity
  lanSnapshot?: LANDiscoverySnapshot
  devices: DeviceView[]
  progressOf: (deviceID: string) => TransferUpdate | undefined
  busy: boolean
  canDrop: boolean
  onVisibilityChange: (mode: VisibilityMode) => Promise<void>
  onPickFiles: () => void
  onPickFolder: () => void
  onSendTo: (deviceID: string) => void
  onSendText: (deviceID: string, kind: InboxItem['kind'], body: string) => Promise<void>
  onFind: (deviceID: string) => void
  onReceiveCode: (code: string) => void
  onOpenPairing: () => void
  onEnableLan?: () => Promise<void>
  inbox?: ReactNode
  /** Running transfers. */
  children?: ReactNode
}

export function HomePanel({
  identity, lanSnapshot, devices, progressOf, busy, canDrop, onVisibilityChange, onPickFiles, onPickFolder,
  onSendTo, onSendText, onFind, onReceiveCode, onOpenPairing, onEnableLan, inbox, children,
}: HomePanelProps) {
  const [codeInput, setCodeInput] = useState('')
  const [codeError, setCodeError] = useState('')
  const [writingTo, setWritingTo] = useState('')
  const visibility = identity?.visibility ?? 'everyone'
  const shown = devices.filter(device => !device.blocked)
  const online = shown.filter(device => device.online).length
  const nearby = lanSnapshot?.peers ?? []

  const receive = async () => {
    setCodeError('')
    let code = normalizeReceiveCode(codeInput)
    if (!code && !codeInput.trim()) {
      try {
        code = findConnectionCode(await navigator.clipboard.readText())
      } catch {
        setCodeError(tr('Không thể đọc bộ nhớ tạm. Hãy dán mã thủ công.'))
        return
      }
    }
    if (!code) {
      setCodeError(tr('Không tìm thấy mã CrocCoc hợp lệ.'))
      return
    }
    setCodeInput('')
    onReceiveCode(code)
  }

  return (
    <section className="screen" id="home" aria-labelledby="home-title">
      <header className="intro intro-row">
        <div>
          <h1 id="home-title" tabIndex={-1}>{tr('Trang chủ')}</h1>
          <p>{tr('Kéo tệp vào một thiết bị để gửi ngay, hoặc dán bằng Ctrl+V.')}</p>
        </div>
        <div className="segmented seg-leaf seg-large" role="group" aria-label={tr('Ai thấy máy này')}>
          {([
            ['everyone', tr('Mọi người')],
            ['trusted', tr('Đã ghép đôi')],
            ['hidden', tr('Ẩn')],
          ] as Array<[VisibilityMode, string]>).map(([mode, label]) => (
            <button key={mode} type="button" className={visibility === mode ? 'active' : ''} aria-pressed={visibility === mode}
              disabled={busy || !identity} onClick={() => void onVisibilityChange(mode)}>
              {label}
            </button>
          ))}
        </div>
      </header>

      {children}

      <div className="home-action-row">
        <div className={'home-send-card' + (canDrop ? ' native-drop-target' : '')}>
          <div className="home-send-info">
            <div className="home-icon-box" aria-hidden="true">
              <svg className="icon"><use href="#i-upload" /></svg>
            </div>
            <div className="home-send-text">
              <h2>{tr('Gửi tệp')}</h2>
              <p>{tr('Kéo thả vào đây, không giới hạn dung lượng')}</p>
            </div>
          </div>
          <div className="home-send-actions">
            <button type="button" className="button primary" disabled={busy} onClick={onPickFiles}>{tr('Chọn tệp')}</button>
            <button type="button" className="button secondary" disabled={busy} onClick={onPickFolder}>{tr('Chọn thư mục')}</button>
          </div>
        </div>

        <form className="home-receive-card" onSubmit={e => { e.preventDefault(); void receive() }}>
          <h2>{tr('Nhận bằng mã')}</h2>
          <div className="home-code-shell">
            <input type="text" value={codeInput} onChange={e => { setCodeInput(e.target.value); setCodeError('') }}
              placeholder={tr('Mã hoặc lời nhắn chia sẻ')} aria-label={tr('Mã kết nối')} autoComplete="off" spellCheck="false" />
            <button type="submit" className="button tonal-leaf" disabled={busy}>{codeInput.trim() ? tr('Nhận') : tr('Dán và nhận')}</button>
          </div>
          {codeError && <p className="panel-note" data-error="" role="alert">{codeError}</p>}
        </form>
      </div>

      {inbox}

      <div className="section-bar">
        <h2>{tr('Thiết bị của bạn')}</h2>
        <div className="intro-actions">
          {shown.length > 0 && <span className="section-bar-meta" role="status">{tr(`${online}/${shown.length} đang trực tuyến`)}</span>}
          <button type="button" className="button secondary compact" onClick={onOpenPairing}>{tr('Ghép đôi thiết bị')}</button>
        </div>
      </div>

      {shown.length === 0 ? (
        <div className="panel pair-invite">
          <div>
            <h2>{tr('Ghép đôi một lần, sau đó gửi không cần mã')}</h2>
            <ol>
              <li>{tr('Mở CrocCoc trên điện thoại hoặc máy tính kia.')}</li>
              <li>{tr('Quét mã QR ghép đôi của máy này.')}</li>
              <li>{tr('Chọn thiết bị và gửi. Tệp đi thẳng trong mạng nội bộ khi có thể.')}</li>
            </ol>
          </div>
          <button type="button" className="button primary" onClick={onOpenPairing}>{tr('Hiện mã QR ghép đôi')}</button>
        </div>
      ) : (
        <div className="peer-grid">
          {shown.map(device => {
            const usable = isUsable(device)
            const running = progressOf(device.deviceID)
            const percent = running && computeProgressPercent(running.bytesTransferred, running.bytesTotal)
            return (
              <article className={'peer-card' + (canDrop && usable ? ' native-drop-target' : '')} key={device.deviceID}
                data-device-id={usable ? device.deviceID : undefined} data-online={device.online ? '' : undefined}>
                <div className="peer-card-top">
                  <div className="peer-card-identity">
                    <DeviceIcon device={device} />
                    <div className="peer-card-names">
                      <h3 className="peer-card-name">{device.displayName}</h3>
                      <p className="peer-card-sub">{deviceStatus(device)}</p>
                    </div>
                  </div>
                  {device.permissions.autoReceive && usable && <span className="pill pill-leaf">{tr('Tự nhận')}</span>}
                </div>
                {running && (
                  <div className="progress-track" role="progressbar" aria-label={tr('Tiến độ')} aria-valuemin={0} aria-valuemax={100}
                    aria-valuenow={percent === undefined ? undefined : Math.round(percent)}>
                    {percent === undefined ? <div className="progress-bar-indeterminate" /> : <div className="progress-bar-fill" style={{ width: `${percent}%` }} />}
                  </div>
                )}
                {writingTo === device.deviceID ? (
                  <TextComposer device={device} onSend={onSendText} onClose={() => setWritingTo('')} />
                ) : usable ? (
                  <div className="peer-card-actions">
                    <button type="button" className={`button compact ${device.online ? 'primary' : 'secondary'}`} disabled={busy} onClick={() => onSendTo(device.deviceID)}>
                      {device.online ? tr('Gửi tệp') : tr('Gửi khi trực tuyến')}
                    </button>
                    <button type="button" className="button secondary compact" disabled={!device.online} onClick={() => setWritingTo(device.deviceID)}>{tr('Gửi văn bản')}</button>
                    <button type="button" className="button compact quiet" disabled={!device.online} onClick={() => onFind(device.deviceID)}>{tr('Tìm máy')}</button>
                  </div>
                ) : (
                  <div className="peer-card-actions">
                    <button type="button" className="button secondary compact" onClick={onOpenPairing}>{tr('Ghép đôi lại')}</button>
                  </div>
                )}
              </article>
            )
          })}
        </div>
      )}

      {(nearby.length > 0 || !lanSnapshot?.enabled) && (
        <div className="nearby-row">
          <span>
            {nearby.length > 0
              ? tr(`Máy lạ ở gần: ${nearby.map(peer => peer.label).join(', ')}`)
              : tr('Dò tìm trong mạng nội bộ đang tắt.')}
          </span>
          {nearby.length > 0
            ? <button type="button" className="link-btn" onClick={onOpenPairing}>{tr('Ghép đôi')}</button>
            : onEnableLan && <button type="button" className="link-btn" onClick={() => void onEnableLan()}>{tr('Bật dò tìm')}</button>}
        </div>
      )}
    </section>
  )
}
