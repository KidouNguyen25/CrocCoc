import { tr } from '../i18n.ts'
import { useCallback, useEffect, useRef, useState } from 'react'

export type StoreVerificationResult = {
  channel: string
  state: string
  packageFamilyName?: string
  licenseActive?: boolean
  trial?: boolean
}

type StoreHost = {
  go?: { main?: { App?: { VerifyStoreDistribution?: () => Promise<StoreVerificationResult> } } }
}

const messages: Record<string, string> = {
  verified: tr('Gói CrocCoc có Package Family Name hợp lệ và giấy phép Microsoft Store đang hoạt động.'),
  trial: tr('Gói CrocCoc đã được nhận diện. Tài khoản hiện có giấy phép dùng thử Microsoft Store.'),
  license_inactive: tr('Danh tính gói đúng nhưng Microsoft Store chưa trả về giấy phép đang hoạt động. Hãy đăng nhập đúng tài khoản Store và đồng bộ lại thư viện.'),
  license_unavailable: tr('Chưa truy vấn được giấy phép Microsoft Store. Ứng dụng vẫn hoạt động; hãy kết nối mạng/Store rồi kiểm tra lại.'),
  identity_mismatch: tr('Gói MSIX này không khớp danh tính CrocCoc đã đăng ký trên Partner Center.'),
  identity_unavailable: tr('Windows không cung cấp được danh tính gói ứng dụng.'),
  not_store_package: tr('Đây là bản tải trực tiếp. Tính xác thực của bản này được kiểm tra bằng CrocCoc Web Trust ở phía trên.'),
  not_supported: tr('Kiểm tra Microsoft Store chỉ được hỗ trợ trên Windows.'),
}

export function useStoreVerification(enabled: boolean) {
  const [result, setResult] = useState<StoreVerificationResult>()
  const [checking, setChecking] = useState(false)
  const inFlight = useRef(false)

  const check = useCallback(async () => {
    if (!enabled || inFlight.current) return
    const app = (window as Window & StoreHost).go?.main?.App
    if (!app?.VerifyStoreDistribution) {
      setResult({ channel: 'unknown', state: 'unavailable' })
      return
    }
    inFlight.current = true
    setChecking(true)
    try {
      setResult(await app.VerifyStoreDistribution())
    } catch {
      setResult({ channel: 'unknown', state: 'license_unavailable' })
    } finally {
      inFlight.current = false
      setChecking(false)
    }
  }, [enabled])

  useEffect(() => {
    if (enabled) void check()
  }, [enabled, check])

  return { result, checking, check }
}

export function StoreVerificationPanel({
  verification,
}: {
  verification: ReturnType<typeof useStoreVerification>
}) {
  const state = verification.result?.state
  const isStoreChannel = verification.result?.channel === 'microsoft-store'

  return (
    <div style={{ marginTop: '16px' }}>
      <strong>{tr('Xác thực Microsoft Store')}</strong>
      <p className="panel-note" role="status" aria-live="polite">
        {verification.checking
          ? tr('Đang kiểm tra danh tính gói và giấy phép Microsoft Store…')
          : state
            ? messages[state] ?? tr('Chưa thể xác định trạng thái Microsoft Store.')
            : tr('Chưa kiểm tra Microsoft Store.')}
      </p>
      {isStoreChannel && verification.result?.packageFamilyName && (
        <p className="panel-note">Package Family Name: <code>{verification.result.packageFamilyName}</code></p>
      )}
      <div className="alert-actions" style={{ flexWrap: 'wrap' }}>
        <button
          type="button"
          className="button secondary"
          disabled={verification.checking}
          onClick={() => void verification.check()}
        >
          {verification.checking ? tr('Đang kiểm tra…') : tr('Kiểm tra giấy phép Store')}
        </button>
      </div>
      <p className="panel-note">
        {tr('Bản Store dùng package identity và giấy phép do Microsoft cấp. Lỗi truy vấn tạm thời không khóa chức năng truyền tệp; bản tải trực tiếp tiếp tục dùng Web Trust.')}
      </p>
    </div>
  )
}
