import { tr } from '../i18n.ts'
import { useEffect, useRef, useState } from 'react'
import type { DeviceIdentity, DeviceView, PairingChallenge, PeerPermissions, TransferClient, VisibilityMode } from '../transfer.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { ConnectionQR } from './ConnectionQR.tsx'
import { DeviceIcon, deviceStatus, isUsable, SwitchRow } from './common.tsx'

interface Props {
  client: TransferClient
  identity?: DeviceIdentity
  devices: DeviceView[]
  startPairing: boolean
  onIdentityChanged: (identity: DeviceIdentity) => void
  onDevicesChanged: () => Promise<void>
  onVisibilityChange: (mode: VisibilityMode) => Promise<void>
  onFind: (deviceID: string) => void
}

const AUTO_LIMITS: Array<[number, string]> = [
  [0, 'Không giới hạn'],
  [100 * 1024 ** 2, 'Tối đa 100 MB'],
  [1024 ** 3, 'Tối đa 1 GB'],
  [10 * 1024 ** 3, 'Tối đa 10 GB'],
]

export function TrustedDevices({ client, identity, devices, startPairing, onIdentityChanged, onDevicesChanged, onVisibilityChange, onFind }: Props) {
  const [nameInput, setNameInput] = useState('')
  const [editingName, setEditingName] = useState(false)
  const [pairing, setPairing] = useState(startPairing)
  const [openID, setOpenID] = useState('')
  const [address, setAddress] = useState('')
  const [showBackup, setShowBackup] = useState(false)
  const [bundleText, setBundleText] = useState('')
  const [status, setStatus] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function run(action: () => Promise<string>) {
    setBusy(true)
    setError('')
    setStatus('')
    try {
      setStatus(await action())
    } catch (err) {
      setError(describeTransferError(err, tr('Thao tác thất bại.')))
    } finally {
      await onDevicesChanged()
      setBusy(false)
    }
  }

  const updatePermissions = (device: DeviceView, closeFriend: boolean, next: Partial<PeerPermissions>) =>
    run(async () => {
      await client.setPeerTrust!(device.deviceID, closeFriend, { ...device.permissions, ...next })
      return tr('Đã cập nhật quyền thiết bị.')
    })

  return (
    <section className="screen" id="tin-cay" aria-labelledby="trusted-title">
      <header className="intro intro-row">
        <div>
          <h1 id="trusted-title" tabIndex={-1}>{tr('Thiết bị')}</h1>
          <p>{tr('Ghép đôi điện thoại và máy tính của bạn, rồi chọn quyền cho từng máy.')}</p>
        </div>
        <button type="button" className={`button ${pairing ? 'secondary' : 'primary'}`} aria-expanded={pairing} onClick={() => setPairing(open => !open)}>
          {pairing ? tr('Đóng ghép đôi') : tr('Ghép đôi thiết bị')}
        </button>
      </header>

      {status && <p className="status-note" role="status">{status}</p>}
      {error && <p className="error-alert" role="alert">{error}</p>}

      {pairing && (
        <PairingPanel client={client} deviceCount={devices.length} onPaired={message => {
          setStatus(message)
          setPairing(false)
          void onDevicesChanged()
        }} />
      )}

      <section className="panel" aria-labelledby="devices-title">
        <div className="panel-head">
          <h2 id="devices-title">{tr('Thiết bị đã ghép đôi')}</h2>
          <span className="pill pill-round pill-neutral">{devices.length}</span>
        </div>
        {devices.length === 0 ? (
          <p className="empty">{tr('Chưa ghép đôi thiết bị nào.')}</p>
        ) : (
          <ul className="device-list">
            {devices.map(device => {
              const usable = isUsable(device)
              const open = openID === device.deviceID
              return (
                <li key={device.deviceID}>
                  <button type="button" className="device-row" aria-expanded={open} onClick={() => { setOpenID(open ? '' : device.deviceID); setAddress(device.lastHost ?? '') }}>
                    <DeviceIcon device={device} />
                    <span className="recipient-text">
                      <strong>{device.displayName}</strong>
                      <small>{deviceStatus(device)}</small>
                    </span>
                    {device.permissions.autoReceive && usable && <span className="pill pill-leaf">{tr('Tự nhận')}</span>}
                    {!usable && <span className="pill pill-amber">{device.blocked ? tr('Đã chặn') : tr('Cần ghép đôi lại')}</span>}
                    <svg className="icon chevron" aria-hidden="true"><use href="#i-chevron" /></svg>
                  </button>
                  {open && (
                    <div className="device-detail">
                      {usable && (
                        <>
                          <SwitchRow label={tr('Tự nhận tệp từ thiết bị này')} hint={tr('Tệp thực thi như .exe, .bat, .apk luôn phải hỏi trước.')} disabled={busy}
                            checked={device.closeFriend && device.permissions.autoReceive}
                            onChange={on => void updatePermissions(device, on || device.permissions.clipboardSync, { autoReceive: on })} />
                          {device.permissions.autoReceive && (
                            <label className="field-line">
                              <span>{tr('Dung lượng tự nhận')}</span>
                              <select value={device.permissions.maxAutoBytes} disabled={busy}
                                onChange={e => void updatePermissions(device, true, { maxAutoBytes: Number(e.target.value) })}>
                                {AUTO_LIMITS.map(([value, label]) => <option key={value} value={value}>{tr(label)}</option>)}
                                {!AUTO_LIMITS.some(([value]) => value === device.permissions.maxAutoBytes) && (
                                  <option value={device.permissions.maxAutoBytes}>{tr('Giới hạn riêng')}</option>
                                )}
                              </select>
                            </label>
                          )}
                          <SwitchRow label={tr('Chép ngay văn bản nhận được')} hint={tr('Clipboard gửi từ thiết bị này được chép vào bộ nhớ tạm của máy này.')} disabled={busy}
                            checked={device.closeFriend && device.permissions.clipboardSync}
                            onChange={on => void updatePermissions(device, on || device.permissions.autoReceive, { clipboardSync: on })} />
                          {client.setPeerAddress && (
                            <form className="field-line" onSubmit={e => {
                              e.preventDefault()
                              void run(async () => { await client.setPeerAddress!(device.deviceID, address.trim()); return tr('Đã kết nối tới thiết bị tại địa chỉ này.') })
                            }}>
                              <label htmlFor={`address-${device.deviceID}`}>
                                {tr('Địa chỉ IP')}
                                <small>{tr('Dùng khi tự dò không thấy, ví dụ qua hotspot.')}</small>
                              </label>
                              <span className="field-group">
                                <input id={`address-${device.deviceID}`} type="text" value={address} placeholder="192.168.1.24" spellCheck="false" onChange={e => setAddress(e.target.value)} />
                                <button type="submit" className="button secondary compact" disabled={busy || !address.trim()}>{tr('Kết nối')}</button>
                              </span>
                            </form>
                          )}
                        </>
                      )}
                      <div className="alert-actions">
                        {usable && <button type="button" className="button secondary compact" disabled={!device.online} onClick={() => onFind(device.deviceID)}>{tr('Phát âm thanh tìm máy')}</button>}
                        <button type="button" className="button secondary compact" disabled={busy}
                          onClick={() => void run(async () => { await client.setPeerBlocked!(device.deviceID, !device.blocked); return device.blocked ? tr('Đã bỏ chặn thiết bị.') : tr('Đã chặn thiết bị.') })}>
                          {device.blocked ? tr('Bỏ chặn') : tr('Chặn')}
                        </button>
                        <button type="button" className="button danger compact" disabled={busy}
                          onClick={() => {
                            if (!window.confirm(tr(`Xóa ${device.displayName}? Muốn gửi lại không cần mã, bạn phải ghép đôi lại.`))) return
                            void run(async () => { await client.removePeer!(device.deviceID); return tr('Đã xóa thiết bị.') })
                          }}>
                          {tr('Xóa thiết bị')}
                        </button>
                        <span className="device-id">{device.label}</span>
                      </div>
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </section>

      <div className="settings-grid">
        <section className="panel" aria-labelledby="self-title">
          <div className="panel-head">
            <h2 id="self-title">{tr('Máy này')}</h2>
            {identity && <span className="device-id">{identity.label}</span>}
          </div>
          {editingName ? (
            <form className="field-group" onSubmit={e => {
              e.preventDefault()
              void run(async () => { onIdentityChanged(await client.setDeviceName!(nameInput)); setEditingName(false); return tr('Đã lưu tên thiết bị.') })
            }}>
              <input type="text" value={nameInput} maxLength={48} aria-label={tr('Tên thiết bị')} onChange={e => setNameInput(e.target.value)} />
              <button type="submit" className="button primary compact" disabled={busy || !nameInput.trim()}>{tr('Lưu tên')}</button>
              <button type="button" className="button compact quiet" onClick={() => setEditingName(false)}>{tr('Hủy')}</button>
            </form>
          ) : (
            <div className="field-line">
              <strong className="self-name">{identity?.displayName ?? '…'}</strong>
              <button type="button" className="button secondary compact" disabled={!identity} onClick={() => { setNameInput(identity?.displayName ?? ''); setEditingName(true) }}>{tr('Đổi tên')}</button>
            </div>
          )}
          <h3 className="sub-title">{tr('Ai thấy máy này')}</h3>
          <div className="segmented seg-leaf seg-full" role="group" aria-label={tr('Ai thấy máy này')}>
            {([
              ['everyone', tr('Mọi người')],
              ['trusted', tr('Đã ghép đôi')],
              ['hidden', tr('Ẩn')],
            ] as Array<[VisibilityMode, string]>).map(([mode, label]) => (
              <button key={mode} type="button" className={identity?.visibility === mode ? 'active' : ''} aria-pressed={identity?.visibility === mode}
                disabled={busy || !identity} onClick={() => void onVisibilityChange(mode)}>
                {label}
              </button>
            ))}
          </div>
          <p className="panel-note">{identity?.visibility === 'hidden'
            ? tr('Không thiết bị nào thấy hoặc gọi được máy này. Mã kết nối vẫn dùng được.')
            : identity?.visibility === 'trusted'
              ? tr('Chỉ thiết bị đã ghép đôi nhận ra máy này.')
              : tr('Máy lạ chỉ thấy một mã tạm, không thấy tên máy.')}</p>
        </section>

        <section className="panel" aria-labelledby="backup-title">
          <div className="panel-head"><h2 id="backup-title">{tr('Sao lưu và khóa')}</h2></div>
          <div className="alert-actions">
            <button type="button" className="button secondary compact" disabled={busy}
              onClick={() => void run(async () => { setBundleText(await client.exportSettingsBundle!()); setShowBackup(true); return tr('Đã xuất cấu hình, không kèm khóa riêng.') })}>
              {tr('Xuất cấu hình')}
            </button>
            <button type="button" className="button secondary compact" aria-expanded={showBackup} onClick={() => { setBundleText(''); setShowBackup(open => !open) }}>{tr('Nhập cấu hình')}</button>
            <button type="button" className="button danger compact" disabled={busy}
              onClick={() => {
                if (!window.confirm(tr('Tạo khóa mới? Mọi thiết bị phải ghép đôi lại với máy này.'))) return
                void run(async () => { onIdentityChanged(await client.rotateDeviceIdentity!()); return tr('Đã tạo khóa mới. Hãy ghép đôi lại các thiết bị.') })
              }}>
              {tr('Tạo khóa mới')}
            </button>
          </div>
          {showBackup && (
            <div className="backup-box">
              <textarea rows={5} value={bundleText} spellCheck="false" onChange={e => setBundleText(e.target.value)} aria-label={tr('Dữ liệu cấu hình')} placeholder={tr('Dán cấu hình đã xuất vào đây')} />
              <button type="button" className="button primary compact" disabled={busy || !bundleText.trim()}
                onClick={() => void run(async () => { const count = await client.importSettingsBundle!(bundleText); return tr(`Đã nhập ${count} thiết bị. Hãy ghép đôi lại để xác minh khóa.`) })}>
                {tr('Nhập')}
              </button>
            </div>
          )}
          <p className="panel-note">{tr('Bản xuất không chứa khóa riêng. Thiết bị nhập lại phải ghép đôi lại trước khi tự nhận tệp.')}</p>
        </section>
      </div>
    </section>
  )
}

function PairingPanel({ client, deviceCount, onPaired }: { client: TransferClient; deviceCount: number; onPaired: (message: string) => void }) {
  const [challenge, setChallenge] = useState<PairingChallenge>()
  const [input, setInput] = useState('')
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  const initialCount = useRef(deviceCount)
  const payload = challenge ? JSON.stringify(challenge) : ''

  // A pairing text is valid for two minutes, so replace it before it expires.
  useEffect(() => {
    let active = true
    const renew = () => {
      if (!client.createPairingChallenge) return
      void client.createPairingChallenge().then(next => { if (active) setChallenge(next) })
        .catch(err => { if (active) setError(describeTransferError(err, tr('Không tạo được mã ghép đôi.'))) })
    }
    renew()
    const timer = window.setInterval(renew, 100_000)
    return () => { active = false; window.clearInterval(timer) }
  }, [client])

  // The other device scanned this code and asked to be stored here too.
  useEffect(() => {
    if (deviceCount > initialCount.current && !busy) onPaired(tr('Đã ghép đôi thiết bị mới.'))
  }, [deviceCount, busy])

  const pair = async () => {
    if (!client.pairFromPayload || busy) return
    setBusy(true)
    setError('')
    try {
      const result = await client.pairFromPayload(input.trim())
      onPaired(result.mutual
        ? tr(`Đã ghép đôi hai chiều với ${result.peer.displayName}.`)
        : tr(`Đã lưu ${result.peer.displayName}. Hãy dán chuỗi của máy này vào thiết bị kia để ghép đôi hai chiều.`))
    } catch (err) {
      setError(describeTransferError(err, tr('Chuỗi ghép đôi không hợp lệ.')))
      setBusy(false)
    }
  }

  return (
    <section className="panel pairing" aria-labelledby="pairing-title">
      <div>
        <h2 id="pairing-title">{tr('Quét bằng CrocCoc trên điện thoại')}</h2>
        <p className="panel-note">{tr('Hai thiết bị cần chung mạng Wi-Fi. Mã tự đổi sau mỗi 2 phút.')}</p>
        {payload && <ConnectionQR code={payload} size={232} always caption={tr('Mã này chỉ dùng để ghép đôi, không chứa tệp hay khóa riêng.')} />}
        <button type="button" className="button secondary compact" disabled={!payload} onClick={() => {
          void navigator.clipboard.writeText(payload).then(() => setCopied(true), () => setError(tr('Không thể chép vào bộ nhớ tạm.')))
        }}>
          {copied ? tr('Đã chép') : tr('Chép chuỗi ghép đôi')}
        </button>
      </div>
      <form onSubmit={e => { e.preventDefault(); void pair() }}>
        <h2><label htmlFor="pair-input">{tr('Hoặc dán chuỗi từ thiết bị kia')}</label></h2>
        <p className="panel-note">{tr('Dùng khi ghép đôi hai máy tính.')}</p>
        <textarea id="pair-input" rows={8} value={input} spellCheck="false" onChange={e => { setInput(e.target.value); setError('') }} />
        {error && <p className="error-alert" role="alert">{error}</p>}
        <button type="submit" className="button primary" disabled={busy || !input.trim()}>{busy ? tr('Đang ghép đôi…') : tr('Ghép đôi')}</button>
      </form>
    </section>
  )
}
