import { tr } from '../i18n.ts'
import { useMemo, useState } from 'react'
import { QR_QUIET_ZONE, qrMatrix, qrPath } from '../utils/qr.ts'

interface ConnectionQRProps {
  code: string
}

/** Shows the connection code as a QR image. Hidden until the user asks, because the code is a secret. */
export function ConnectionQR({ code }: ConnectionQRProps) {
  const [visible, setVisible] = useState(false)
  const matrix = useMemo(() => (visible ? qrMatrix(code) : undefined), [visible, code])
  const size = matrix ? matrix.length + QR_QUIET_ZONE * 2 : 0

  return (
    <div className="qr-box">
      <button type="button" className="button secondary" aria-expanded={visible} onClick={() => setVisible(!visible)}>
        {visible ? tr('Ẩn mã QR') : tr('Hiện mã QR')}
      </button>
      {visible && !matrix && <p className="panel-note">{tr('Không thể tạo mã QR cho mã này.')}</p>}
      {matrix && (
        <>
          <svg
            className="qr-image"
            viewBox={`0 0 ${size} ${size}`}
            width="192"
            height="192"
            role="img"
            aria-label={tr('Mã QR chứa mã kết nối')}
            shapeRendering="crispEdges"
          >
            <rect width={size} height={size} fill="#ffffff" />
            <path d={qrPath(matrix)} fill="#000000" />
          </svg>
          <p className="panel-note">{tr('Quét bằng điện thoại để đọc mã, rồi nhập vào máy nhận. Mã QR chứa mã kết nối, đừng chia sẻ công khai.')}</p>
        </>
      )}
    </div>
  )
}
