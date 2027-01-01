import { tr, locale } from '../i18n.ts'
import type { DeviceView } from '../transfer.ts'

interface SwitchRowProps {
  label: string
  hint?: string
  checked: boolean
  disabled?: boolean
  onChange: (checked: boolean) => void
}

export function SwitchRow({ label, hint, checked, disabled, onChange }: SwitchRowProps) {
  return (
    <label className="switch-row">
      <span className="switch-row-text">
        <span>{label}</span>
        {hint && <small>{hint}</small>}
      </span>
      <span className="switch">
        <input type="checkbox" checked={checked} disabled={disabled} onChange={e => onChange(e.target.checked)} />
        <span className="switch-track" aria-hidden="true" />
      </span>
    </label>
  )
}

export function DeviceIcon({ device }: { device: DeviceView }) {
  return (
    <span className="device-icon" data-online={device.online ? '' : undefined} aria-hidden="true">
      <svg className="icon">
        <use href={device.platform === 'android' ? '#i-phone' : '#i-laptop'} />
      </svg>
    </span>
  )
}

/** A device that has proved its key and is not blocked. */
export function isUsable(device: DeviceView): boolean {
  return !device.blocked && !device.requiresRevalidation && !device.identityChanged
}

export function deviceStatus(device: DeviceView): string {
  if (device.blocked) return tr('Đã chặn')
  if (device.requiresRevalidation || device.identityChanged) return tr('Cần ghép đôi lại')
  if (device.busy) return tr('Đang bận')
  if (device.online) return tr('Đang trực tuyến')
  const seen = new Date(device.lastSeenAt)
  if (!Number.isFinite(seen.getTime()) || seen.getFullYear() < 2000) return tr('Ngoại tuyến')
  const time = seen.toDateString() === new Date().toDateString()
    ? seen.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
    : seen.toLocaleDateString(locale())
  return tr(`Ngoại tuyến · thấy lần cuối ${time}`)
}
