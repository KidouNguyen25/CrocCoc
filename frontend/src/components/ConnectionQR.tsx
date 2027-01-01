import { tr } from '../i18n.ts'
import { useMemo, useState } from 'react'
import { QR_QUIET_ZONE, qrMatrix, qrPath } from '../utils/qr.ts'

interface ConnectionQRProps {
  code: string
  caption?: string
  size?: number
  /** Show the image at once, without the button that keeps secret codes off shared screens. */
  always?: boolean
}

/** Shows a connection code or a pairing text as a scannable QR image. */
export function ConnectionQR({ code, caption, size = 184, always = false }: ConnectionQRProps) {
  const [opened, setOpened] = useState(false)
  const visible = always || opened
  const matrix = useMemo(() => (visible ? qrMatrix(code) : undefined), [visible, code])
  const modules = matrix ? matrix.length + QR_QUIET_ZONE * 2 : 0

  return (
    <div className="qr-card-box">
      {!always && (
        <button type="button" className="button secondary" aria-expanded={visible} onClick={() => setOpened(!opened)}>
          <svg className="icon" aria-hidden="true"><use href="#i-qr" /></svg>
          {visible ? tr('Ẩn mã QR') : tr('Hiện mã QR')}
        </button>
      )}
      {visible && !matrix && <p className="panel-note">{tr('Không thể tạo mã QR cho mã này.')}</p>}
      {matrix && (
        <>
          <svg className="qr-image" viewBox={`0 0 ${modules} ${modules}`} width={size} height={size} role="img" aria-label={always ? tr('Mã QR ghép đôi') : tr('Mã QR chứa mã kết nối')} shapeRendering="crispEdges">
            <rect width={modules} height={modules} fill="#ffffff" />
            <path d={qrPath(matrix)} fill="#000000" />
          </svg>
          <p className="panel-note">{caption || tr('Quét bằng điện thoại để đọc mã, rồi nhập vào máy nhận. Mã QR chứa mã kết nối, đừng chia sẻ công khai.')}</p>
        </>
      )}
    </div>
  )
}
