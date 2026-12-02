import { useCallback, useEffect, useRef, useState } from 'react'

type TrustResult = { state: string; version: string; expiresAt?: string }
type TrustHost = { go?: { main?: { App?: { VerifyRelease?: () => Promise<TrustResult> } } } }
const messages: Record<string, string> = {
  verified: 'Tệp ứng dụng khớp bản phát hành chính thức.',
  store_package: 'Đã nhận diện gói MSIX CrocCoc. Kiểm tra giấy phép Microsoft Store tại mục bên dưới.',
  mismatch: 'Cảnh báo: tệp ứng dụng không khớp bản phát hành chính thức.',
  revoked: 'Cảnh báo: phiên bản đã bị thu hồi. Hãy tải bản mới từ website.',
  invalid_signature: 'Chữ ký phát hành không hợp lệ.',
  invalid_manifest: 'Thông tin bản phát hành không hợp lệ.',
  expired: 'Thông tin xác thực đã hết hạn.',
  unavailable: 'Chưa xác thực: không thể kết nối hoặc đọc tệp.',
  unpublished: 'Chưa có thông tin xác thực cho phiên bản này.',
  unconfigured: 'Bản build này chưa được cấu hình xác thực.',
}
export function useReleaseTrust(enabled: boolean) {
  const [result, setResult] = useState<TrustResult>()
  const [checking, setChecking] = useState(false)
  const inFlight = useRef(false)
  const check = useCallback(async () => {
    if (!enabled || inFlight.current) return
    const app = (window as Window & TrustHost).go?.main?.App
    if (!app?.VerifyRelease) {
      setResult({ state: 'unconfigured', version: '' })
      return
    }
    inFlight.current = true
    setChecking(true)
    setResult(undefined)
    try { setResult(await app.VerifyRelease()) }
    catch { setResult({ state: 'unavailable', version: '' }) }
    finally { inFlight.current = false; setChecking(false) }
  }, [enabled])
  useEffect(() => { if (enabled) void check() }, [enabled, check])
  return { result, checking, check }
}
export function ReleaseTrustPanel({ trust, openWebsite }: { trust: ReturnType<typeof useReleaseTrust>; openWebsite: () => void }) {
  return (
    <div style={{ marginTop: '16px' }}>
      <strong>Xác thực ứng dụng</strong>
      <p className="panel-note" role="status" aria-live="polite">
        {trust.checking ? 'Đang kiểm tra với website CrocCoc…' : trust.result ? messages[trust.result.state] ?? 'Chưa xác thực.' : 'Chưa xác thực.'}
      </p>
      <div className="alert-actions" style={{ flexWrap: 'wrap' }}>
        <button type="button" className="button secondary" disabled={trust.checking} onClick={() => void trust.check()}>
          {trust.checking ? 'Đang xác thực…' : 'Kiểm tra tính xác thực'}
        </button>
        <button type="button" className="button secondary" onClick={openWebsite}>Website chính thức</button>
      </div>
      <p className="panel-note">Không gửi tệp lên máy chủ. Đây không phải chữ ký Authenticode của Windows.</p>
    </div>
  )
}
