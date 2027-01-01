import { tr } from '../i18n.ts'
import { useState } from 'react'
import type { LANDiscoverySnapshot } from '../transfer.ts'
import { SwitchRow } from './common.tsx'

interface Props {
  snapshot?: LANDiscoverySnapshot
  setEnabled: (enabled: boolean) => Promise<void>
}

export function LANDiscovery({ snapshot, setEnabled }: Props) {
  const [pending, setPending] = useState(false)
  const [message, setMessage] = useState('')

  async function toggle(enabled: boolean) {
    setPending(true)
    setMessage('')
    try {
      await setEnabled(enabled)
    } catch {
      setMessage(tr('Không thể thay đổi dò tìm LAN. Kiểm tra mạng nội bộ và quyền tường lửa.'))
    } finally {
      setPending(false)
    }
  }

  return (
    <div>
      <SwitchRow
        label={tr('Dò tìm thiết bị trong LAN')}
        hint={snapshot?.enabled
          ? tr(`Mã tạm của máy này là ${snapshot.localLabel}. Tắt thì thiết bị ghép đôi không gọi được máy này.`)
          : tr('Đang tắt. Thiết bị ghép đôi không gọi được máy này.')}
        checked={snapshot?.enabled ?? false}
        disabled={!snapshot || pending}
        onChange={on => void toggle(on)}
      />
      {message && <p className="panel-note" data-error="" role="alert">{message}</p>}
    </div>
  )
}
