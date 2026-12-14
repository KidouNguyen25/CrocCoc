import { tr } from '../i18n.ts'
import { useCallback, useEffect, useRef, useState } from 'react'

type TrustResult = { state: string; version: string; expiresAt?: string }
type TrustHost = { go?: { main?: { App?: { VerifyRelease?: () => Promise<TrustResult> } } } }
const messages: Record<string, string> = {
  verified: tr('Tệp ứng dụng khớp bản phát hành chính thức.'),
  store_package: tr('Đã nhận diện gói MSIX CrocCoc. Kiểm tra giấy phép Microsoft Store tại mục bên dưới.'),
  mismatch: tr('Cảnh báo: tệp ứng dụng không khớp bản phát hành chính thức.'),
  revoked: tr('Cảnh báo: phiên bản đã bị thu hồi. Hãy tải bản mới từ website.'),
  invalid_signature: tr('Chữ ký phát hành không hợp lệ.'),
  invalid_manifest: tr('Thông tin bản phát hành không hợp lệ.'),
  expired: tr('Thông tin xác thực đã hết hạn.'),
  unavailable: tr('Chưa xác thực: không thể kết nối hoặc đọc tệp.'),
  unpublished: tr('Chưa có thông tin xác thực cho phiên bản này.'),
  unconfigured: tr('Bản build này chưa được cấu hình xác thực.'),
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
      <strong>{tr('Xác thực ứng dụng')}</strong>
      <p className="panel-note" role="status" aria-live="polite">
        {trust.checking ? tr('Đang kiểm tra với website CrocCoc…') : trust.result ? messages[trust.result.state] ?? tr('Chưa xác thực.') : tr('Chưa xác thực.')}
      </p>
      <div className="alert-actions" style={{ flexWrap: 'wrap' }}>
        <button type="button" className="button secondary" disabled={trust.checking} onClick={() => void trust.check()}>
          {trust.checking ? tr('Đang xác thực…') : tr('Kiểm tra tính xác thực')}
        </button>
        <button type="button" className="button secondary" onClick={openWebsite}>{tr('Website chính thức')}</button>
      </div>
      <p className="panel-note">{tr('Không gửi tệp lên máy chủ. Đây không phải chữ ký Authenticode của Windows.')}</p>
    </div>
  )
}
