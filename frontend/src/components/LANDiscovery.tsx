import { tr } from '../i18n.ts'
import { useEffect, useState, useRef } from 'react'
import type { LANDiscoverySnapshot } from '../transfer.ts'

interface Props {
  getSnapshot: () => Promise<LANDiscoverySnapshot>
  setEnabled: (enabled: boolean) => Promise<void>
}

export function LANDiscovery({getSnapshot,setEnabled}: Props) {
  const [snapshot,setSnapshot] = useState<LANDiscoverySnapshot>()
  const [pending,setPending] = useState(false)
  const [message,setMessage] = useState('')
  const pendingRef = useRef(false)
  const epoch = useRef(0)
  useEffect(() => {
    let active = true
    let inFlight = false
    const refresh = () => {
      if (!active || inFlight || pendingRef.current) return
      inFlight = true
      const requestEpoch = epoch.current
      void getSnapshot().then(next => {
        if (active && !pendingRef.current && requestEpoch === epoch.current) {setSnapshot(next);setMessage('')}
      }).catch(() => {
        if (active && !pendingRef.current && requestEpoch === epoch.current) setMessage(tr('Không thể đọc trạng thái LAN.'))
      }).finally(() => {inFlight = false})
    }
    refresh()
    const timer = window.setInterval(refresh, 3000)
    return () => {active = false;window.clearInterval(timer)}
  },[getSnapshot])

  async function toggle(enabled: boolean) {
    if (pendingRef.current) return
    pendingRef.current = true
    epoch.current++
    setPending(true)
    setMessage('')
    try {
      await setEnabled(enabled)
      setSnapshot(await getSnapshot())
    } catch {
      setMessage(tr('Không thể thay đổi dò tìm LAN. Kiểm tra mạng nội bộ và quyền tường lửa.'))
    } finally {
      pendingRef.current = false
      setPending(false)
    }
  }

  return (
    <section className="relay-settings" aria-labelledby="lan-title">
      <h3 id="lan-title">{tr('Thiết bị trong mạng nội bộ')}</h3>
      <label className="lan-toggle">
        <input type="checkbox" checked={snapshot?.enabled ?? false} disabled={!snapshot || pending}
          onChange={e => void toggle(e.target.checked)}/> {tr('Dò tìm thiết bị CrocCoc qua LAN')}
      </label>
      <p className="panel-note">{tr('Mặc định tắt. Chỉ phát mã nhận diện tạm thời, không phát mã kết nối hoặc tên tệp. Tắt dò tìm hoặc thoát ứng dụng để ngừng quảng bá.')}</p>
      {snapshot?.enabled && (
        <>
          <p>{tr('Mã nhận diện của máy này:')} <strong>{snapshot.localLabel}</strong></p>
          {snapshot.peers.length ? (
            <ul className="file-list" aria-label={tr('Thiết bị LAN chưa xác thực')}>
              {snapshot.peers.map(peer => <li key={peer.label}><span>{peer.label}</span><span className="panel-note">{tr('Chưa xác thực')}</span></li>)}
            </ul>
          ) : <p className="panel-note">{tr('Chưa tìm thấy thiết bị khác. Hãy bật dò tìm trên máy còn lại.')}</p>}
          <p className="panel-note">{tr('Danh sách chỉ hỗ trợ nhận biết máy ở gần. Để truyền tệp, vẫn phải chia sẻ mã kết nối và xác nhận nhận tệp.')}</p>
        </>
      )}
      {message && <p className="panel-note" role="status">{message}</p>}
    </section>
  )
}