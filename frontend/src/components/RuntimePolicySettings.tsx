import { tr } from '../i18n.ts'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import type { DeviceView, RuntimePolicy, TransferClient } from '../transfer.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { isUsable, SwitchRow } from './common.tsx'

interface Props {
  client: TransferClient
  policy?: RuntimePolicy
  devices: DeviceView[]
  savePolicy: (change: Partial<RuntimePolicy>) => Promise<void>
  /** Discovery switch, shown first in the network card. */
  discovery?: ReactNode
}

function usePolicySaver(savePolicy: Props['savePolicy']) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function save(change: Partial<RuntimePolicy>) {
    setBusy(true)
    setError('')
    try {
      await savePolicy(change)
    } catch (err) {
      setError(describeTransferError(err, tr('Không thể lưu cài đặt.')))
    } finally {
      setBusy(false)
    }
  }
  return { error, setError, busy, save }
}

export function RuntimePolicySettings({ client, policy, devices, savePolicy, discovery }: Props) {
  const { error, setError, busy, save } = usePolicySaver(savePolicy)
  const [defaultDir, setDefaultDir] = useState('')
  const [uploadLimit, setUploadLimit] = useState('')
  const savedLimit = policy?.uploadLimitKBps ?? 0
  useEffect(() => setUploadLimit(savedLimit ? String(savedLimit) : ''), [savedLimit])
  useEffect(() => {
    void client.getReceiveDir?.().then(setDefaultDir).catch(() => undefined)
  }, [client, policy?.defaultReceiveDir])

  if (!client.setRuntimePolicy || !policy) return null

  async function pickDir(apply: (dir: string) => Partial<RuntimePolicy>) {
    try {
      const [dir] = (await client.selectPaths?.('receiveDirectory')) ?? []
      if (dir) await save(apply(dir))
    } catch (err) {
      setError(describeTransferError(err, tr('Không thể chọn thư mục nhận.')))
    }
  }

  const targets = devices.filter(isUsable)
  const watchTarget = (targets.find(device => device.deviceID === policy.watchPeerID) ?? targets[0])?.deviceID ?? ''
  const limit = Number(uploadLimit || 0)
  const limitChanged = Number.isInteger(limit) && limit >= 0 && limit <= 10_000_000 && limit !== savedLimit

  return (
    <>
      {error && <p className="error-alert" role="alert">{error}</p>}

      <section className="panel" aria-labelledby="storage-title">
        <div className="panel-head"><h2 id="storage-title">{tr('Tệp và lịch sử')}</h2></div>
        <div className="settings-stack">
          <div className="field-line">
            <span>{tr('Thư mục nhận')}<small className="path-text" title={defaultDir}>{policy.defaultReceiveDir || defaultDir}</small></span>
            <span className="field-group">
              {policy.defaultReceiveDir && <button type="button" className="button compact quiet" disabled={busy} onClick={() => void save({ defaultReceiveDir: '' })}>{tr('Mặc định')}</button>}
              {client.selectPaths && <button type="button" className="button secondary compact" disabled={busy} onClick={() => void pickDir(dir => ({ defaultReceiveDir: dir }))}>{tr('Đổi')}</button>}
            </span>
          </div>
          <label className="field-line">
            <span>{tr('Tự xếp vào thư mục con')}</span>
            <select value={policy.organizeMode} disabled={busy} onChange={e => void save({ organizeMode: e.target.value as RuntimePolicy['organizeMode'] })}>
              <option value="none">{tr('Không xếp')}</option>
              <option value="date">{tr('Theo ngày')}</option>
              <option value="device">{tr('Theo thiết bị gửi')}</option>
            </select>
          </label>
          <label className="field-line">
            <span>{tr('Khi trùng tên')}<small>{tr('CrocCoc không bao giờ ghi đè tệp có sẵn.')}</small></span>
            <select value={policy.collisionPolicy} disabled={busy} onChange={e => void save({ collisionPolicy: e.target.value as RuntimePolicy['collisionPolicy'] })}>
              <option value="rename">{tr('Thêm số vào tên')}</option>
              <option value="reject">{tr('Dừng và báo lỗi')}</option>
            </select>
          </label>
          <label className="field-line">
            <span>{tr('Giữ lịch sử')}<small>{tr('Tối đa 100 phiên, không lưu tên tệp hay mã.')}</small></span>
            <select value={policy.historyRetentionDays} disabled={busy} onChange={e => void save({ historyRetentionDays: Number(e.target.value) })}>
              {[...new Set([7, 30, 90, 365, policy.historyRetentionDays])].sort((a, b) => a - b).map(days => <option key={days} value={days}>{tr(`${days} ngày`)}</option>)}
            </select>
          </label>
        </div>
      </section>

      <section className="panel" aria-labelledby="auto-title">
        <div className="panel-head"><h2 id="auto-title">{tr('Tự động')}</h2></div>
        <div className="settings-stack">
          <div className="field-line">
            <span>{tr('Thư mục tự gửi')}
              {policy.watchDir
                ? <small className="path-text" title={policy.watchDir}>{policy.watchDir}</small>
                : <small>{tr('Tệp mới trong thư mục này được gửi tới một thiết bị.')}</small>}
            </span>
            <span className="field-group">
              {policy.watchDir && <button type="button" className="button compact quiet" disabled={busy} onClick={() => void save({ watchDir: '', watchPeerID: '' })}>{tr('Tắt')}</button>}
              <button type="button" className="button secondary compact" disabled={busy || targets.length === 0 || !client.selectPaths}
                onClick={() => void pickDir(dir => ({ watchDir: dir, watchPeerID: watchTarget }))}>
                {policy.watchDir ? tr('Đổi') : tr('Chọn thư mục')}
              </button>
            </span>
          </div>
          {policy.watchDir && (
            <label className="field-line">
              <span>{tr('Gửi tới')}</span>
              <select value={policy.watchPeerID} disabled={busy} onChange={e => void save({ watchPeerID: e.target.value })}>
                {!targets.some(device => device.deviceID === policy.watchPeerID) && <option value={policy.watchPeerID}>{tr('Chọn thiết bị nhận')}</option>}
                {targets.map(device => <option key={device.deviceID} value={device.deviceID}>{device.displayName}</option>)}
              </select>
            </label>
          )}
          {targets.length === 0 && <p className="panel-note">{tr('Cần ghép đôi một thiết bị trước.')}</p>}
          <SwitchRow label={tr('Nén gọn khi gửi')} hint={tr('Bật sẵn lựa chọn ZIP, bỏ node_modules, .git và cache.')} checked={policy.smartZip} disabled={busy} onChange={on => void save({ smartZip: on })} />
          <SwitchRow label={tr('Giữ máy thức khi đang truyền')} checked={policy.keepAwake} disabled={busy} onChange={on => void save({ keepAwake: on })} />
          <label className="field-line">
            <span>{tr('Khi truyền xong hết')}<small>{tr('Luôn đếm ngược 60 giây để bạn kịp hủy.')}</small></span>
            <select value={policy.finishAction} disabled={busy} onChange={e => void save({ finishAction: e.target.value as RuntimePolicy['finishAction'] })}>
              <option value="none">{tr('Không làm gì')}</option>
              <option value="sleep">{tr('Cho máy ngủ')}</option>
              <option value="shutdown">{tr('Tắt máy')}</option>
            </select>
          </label>
        </div>
      </section>

      <section className="panel" aria-labelledby="network-title">
        <div className="panel-head"><h2 id="network-title">{tr('Mạng và tốc độ')}</h2></div>
        <div className="settings-stack">
          {discovery}
          <SwitchRow label={tr('Truyền thẳng trong LAN')} hint={tr('Tệp giữa các thiết bị đã ghép đôi đi thẳng trong mạng nội bộ, không ra Internet.')} checked={policy.lanDirect} disabled={busy} onChange={on => void save({ lanDirect: on })} />
          <SwitchRow label={tr('Dùng relay khi không đi thẳng được')} hint={tr('Tắt để tệp gửi thiết bị ghép đôi không bao giờ ra Internet. Gửi bằng mã vẫn dùng relay.')}
            checked={policy.routeMode === 'auto'} disabled={busy} onChange={on => void save({ routeMode: on ? 'auto' : 'p2p_only' })} />
          <form className="field-line" onSubmit={e => { e.preventDefault(); if (limitChanged) void save({ uploadLimitKBps: limit }) }}>
            <label htmlFor="upload-limit">{tr('Giới hạn tốc độ gửi')}<small>{tr('KB/s, để trống là không giới hạn.')}</small></label>
            <span className="field-group">
              <input id="upload-limit" type="number" min={0} max={10_000_000} step={1} inputMode="numeric" value={uploadLimit} onChange={e => setUploadLimit(e.target.value)} />
              <button type="submit" className="button secondary compact" disabled={busy || !limitChanged}>{tr('Lưu')}</button>
            </span>
          </form>
          <label className="field-line">
            <span>{tr('Số phiên chạy cùng lúc')}</span>
            <select value={policy.powerMode === 'battery_saver' ? 1 : Math.min(4, policy.maxConcurrency)} disabled={busy}
              onChange={e => void save({ maxConcurrency: Number(e.target.value), powerMode: 'balanced' })}>
              {[1, 2, 3, 4].map(count => <option key={count} value={count}>{count}</option>)}
            </select>
          </label>
        </div>
      </section>
    </>
  )
}

export function NotificationSettings({ client, policy, savePolicy }: Pick<Props, 'client' | 'policy' | 'savePolicy'>) {
  const { error, busy, save } = usePolicySaver(savePolicy)
  if (!client.setRuntimePolicy || !policy) return null

  return (
    <section className="panel" aria-labelledby="notify-title">
      <div className="panel-head"><h2 id="notify-title">{tr('Thông báo')}</h2></div>
      {error && <p className="error-alert" role="alert">{error}</p>}
      <div className="settings-stack">
        <SwitchRow label={tr('Hiện thông báo Windows')} checked={policy.notifications.enabled} disabled={busy} onChange={on => void save({ notifications: { ...policy.notifications, enabled: on } })} />
        {policy.notifications.enabled && ([
          ['incoming', tr('Có tệp hoặc văn bản gửi đến')],
          ['completed', tr('Truyền xong')],
          ['failed', tr('Truyền thất bại')],
        ] as const).map(([kind, label]) => (
          <SwitchRow key={kind} label={label} checked={policy.notifications[kind]} disabled={busy} onChange={on => void save({ notifications: { ...policy.notifications, [kind]: on } })} />
        ))}
        <SwitchRow label={tr('Giờ yên lặng')} hint={tr('Không thông báo và không tự nhận tệp.')} checked={policy.quietHours.enabled} disabled={busy}
          onChange={on => void save({ quietHours: { ...policy.quietHours, enabled: on } })} />
        {policy.quietHours.enabled && (
          <div className="field-line">
            <span>{tr('Từ')}</span>
            <span className="field-group">
              <input type="time" aria-label={tr('Bắt đầu giờ yên lặng')} value={policy.quietHours.from} disabled={busy} onChange={e => { if (e.target.value) void save({ quietHours: { ...policy.quietHours, from: e.target.value } }) }} />
              <span>{tr('đến')}</span>
              <input type="time" aria-label={tr('Kết thúc giờ yên lặng')} value={policy.quietHours.to} disabled={busy} onChange={e => { if (e.target.value) void save({ quietHours: { ...policy.quietHours, to: e.target.value } }) }} />
            </span>
          </div>
        )}
      </div>
    </section>
  )
}
