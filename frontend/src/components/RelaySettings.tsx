import { useEffect, useState } from 'react'
import type { RelayConfiguration } from '../transfer.ts'
import { describeTransferError } from '../utils/transferErrors.ts'

interface Props {
  busy: boolean
  getSettings: () => Promise<RelayConfiguration>
  saveSettings: (mode: 'default' | 'private', address: string, password: string) => Promise<void>
  onSaved: () => void
}

export function RelaySettings({busy, getSettings, saveSettings, onSaved}: Props) {
  const [settings, setSettings] = useState<RelayConfiguration>()
  const [mode, setMode] = useState<'default' | 'private'>('default')
  const [address, setAddress] = useState('')
  const [password, setPassword] = useState('')
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState('')

  useEffect(() => {
    let active = true
    void getSettings().then(next => {
      if (!active) return
      setSettings(next)
      setMode(next.mode === 'private' || next.mode === 'invalid' ? 'private' : 'default')
      setAddress(next.mode === 'private' ? next.address || '' : '')
    }).catch(() => {
      if (active) setMessage('Không đọc được cấu hình relay.')
    })
    return () => { active = false }
  }, [getSettings])

  const passwordTooLong = new TextEncoder().encode(password).length > 128
  const disabled = busy || saving || !settings || settings.locked || settings.mode === 'unsupported'
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (disabled || (mode === 'private' && (!address.trim() || !password || passwordTooLong))) return
    setSaving(true)
    setMessage('')
    try {
      await saveSettings(mode, mode === 'private' ? address.trim() : '', mode === 'private' ? password : '')
      setPassword('')
      setSettings(await getSettings())
      setMessage('Đã lưu. Cấu hình mới áp dụng từ phiên truyền kế tiếp.')
      onSaved()
    } catch (err) {
      setMessage(describeTransferError(err, 'Không thể lưu cấu hình relay.'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="relay-settings" onSubmit={e => void submit(e)} autoComplete="off">
      <h3>Máy chủ relay</h3>
      <p className="panel-note">Hai thiết bị phải sử dụng relay tương thích. Không tự chuyển sang máy chủ công cộng khi relay riêng lỗi.</p>
      {settings?.locked && <p className="panel-note">Cấu hình đang bị khóa bởi biến môi trường hoặc nền tảng không hỗ trợ kho bí mật.</p>}
      <label className="relay-field">
        <span>Chế độ kết nối</span>
        <select disabled={disabled} value={mode} onChange={e => {
          setMode(e.target.value === 'private' ? 'private' : 'default')
          setPassword('')
        }}>
          <option value="default">Relay công cộng mặc định</option>
          <option value="private">Relay riêng</option>
        </select>
      </label>
      {mode === 'private' && (
        <>
          <label className="relay-field">
            <span>Địa chỉ host:port</span>
            <input value={address} onChange={e => setAddress(e.target.value)} disabled={disabled} required maxLength={255} placeholder="relay.example.com:9009"/>
          </label>
          <label className="relay-field">
            <span>Mật khẩu relay</span>
            <input type="password" autoComplete="new-password" value={password} onChange={e => setPassword(e.target.value)} disabled={disabled} required maxLength={128} placeholder="Nhập lại khi lưu cấu hình"/>
          </label>
          {passwordTooLong && <p role="alert" className="panel-note">Mật khẩu tối đa 128 byte UTF-8.</p>}
          <p className="panel-note">Mật khẩu được lưu trong Windows Credential Manager, không lưu trong lịch sử hay localStorage.</p>
        </>
      )}
      <button className="button secondary" type="submit" disabled={disabled || (mode === 'private' && (!address.trim() || !password || passwordTooLong))}>
        {saving ? 'Đang lưu...' : 'Lưu cấu hình relay'}
      </button>
      <p className="panel-note" role="status">{message}</p>
    </form>
  )
}