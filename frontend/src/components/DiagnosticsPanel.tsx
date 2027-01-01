import { useEffect, useRef, useState } from 'react'
import { tr } from '../i18n.ts'
import type { DiagnosticCheck, TransferClient } from '../transfer.ts'
import '../panels.css'

function checkName(id: DiagnosticCheck['id']): string {
  switch (id) {
    case 'engine':
      return tr('Bộ truyền tệp')
    case 'relay':
      return tr('Máy chủ relay')
    case 'network':
      return tr('Mạng nội bộ')
    case 'ring':
      return tr('Kênh gọi thiết bị')
    case 'lanRelay':
      return tr('Truyền thẳng trong LAN')
    case 'devices':
      return tr('Thiết bị đang trực tuyến')
    case 'receiveDir':
      return tr('Thư mục nhận')
  }
}

function checkAdvice(id: DiagnosticCheck['id']): string {
  switch (id) {
    case 'engine':
      return tr('Cài lại CrocCoc hoặc kiểm tra phần mềm diệt virus.')
    case 'relay':
      return tr('Không tới được relay. Kiểm tra Internet, tường lửa hoặc đổi relay.')
    case 'network':
      return tr('Máy này chưa có địa chỉ mạng nội bộ. Hãy kết nối Wi-Fi hoặc dây mạng.')
    case 'ring':
      return tr('Ghép đôi một thiết bị và bật dò tìm để nhận yêu cầu gửi trực tiếp.')
    case 'lanRelay':
      return tr('Tệp sẽ đi qua relay công cộng. Bật Truyền thẳng trong LAN để nhanh hơn.')
    case 'devices':
      return tr('Mở CrocCoc trên thiết bị kia và dùng chung mạng.')
    case 'receiveDir':
      return tr('Chọn thư mục nhận khác trong phần Nhận tệp.')
  }
}

function levelLabel(level: DiagnosticCheck['level']): string {
  switch (level) {
    case 'ok':
      return tr('Tốt')
    case 'warn':
      return tr('Lưu ý')
    case 'fail':
      return tr('Lỗi')
  }
}

function levelPillClass(level: DiagnosticCheck['level']): string {
  switch (level) {
    case 'ok':
      return 'pill-leaf'
    case 'warn':
      return 'pill-amber'
    case 'fail':
      return 'pill-danger'
  }
}

export function DiagnosticsPanel({ client }: { client: TransferClient }) {
  const [checks, setChecks] = useState<DiagnosticCheck[] | null>(null)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    setChecks(null)
    setError('')
    return () => {
      mountedRef.current = false
    }
  }, [client])

  if (!client.runDiagnostics) return null

  async function handleRun() {
    if (!client.runDiagnostics || running) return
    setRunning(true)
    setError('')
    try {
      const next = await client.runDiagnostics()
      if (mountedRef.current) setChecks(next)
    } catch (err) {
      if (mountedRef.current) {
        setError(err instanceof Error && err.message ? err.message : tr('Không thể chạy kiểm tra kết nối.'))
      }
    } finally {
      if (mountedRef.current) setRunning(false)
    }
  }

  return (
    <section className="panel" aria-labelledby="diagnostics-panel-title">
      <div className="panel-head">
        <h2 id="diagnostics-panel-title">{tr('Kiểm tra kết nối')}</h2>
        <button
          type="button"
          className="button secondary compact"
          disabled={running}
          onClick={() => void handleRun()}
        >
          {running ? tr('Đang kiểm tra…') : tr('Chạy kiểm tra')}
        </button>
      </div>

      <div aria-live="polite">
        {error && (
          <p className="error-alert" role="alert">
            {error}
          </p>
        )}

        {checks && (
          <ul className="file-list">
            {checks.map((check) => (
              <li key={check.id} className="diag-row">
                <div className="diag-row-main">
                  <div className="diag-row-info">
                    <span className="diag-name">{checkName(check.id)}</span>
                    <span className="diag-detail">{check.detail}</span>
                  </div>
                  <span className={`pill pill-round ${levelPillClass(check.level)}`}>
                    {levelLabel(check.level)}
                  </span>
                </div>
                {check.level !== 'ok' && (
                  <p className="diag-advice">{checkAdvice(check.id)}</p>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}
