import { tr } from '../i18n.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { normalizeReceiveCode } from '../utils/receiveCode.ts'
import { useRef, useState } from 'react'
import type { TransferUpdate } from '../transfer.ts'
import { isRunning } from '../transfer.ts'
import { SAMPLE_CODE } from '../mockTransfer.ts'
import { TransferProgress } from './TransferProgress.tsx'

interface ReceivePanelProps {
  update?: TransferUpdate
  busy: boolean
  isMock: boolean
  initialCode?: string
  outputDir: string
  collisionPolicy?: 'rename' | 'reject'
  onOutputDirChange: (path: string) => void
  onStartReceive: (code: string, outputDir: string) => Promise<void>
  onSelectReceiveDirectory?: () => Promise<string[]>
  onOpenFolder?: (transferID: string) => void
  onCancel: () => void
  onReset: () => void
}

export function ReceivePanel({
  update, busy, isMock, initialCode = '', outputDir, collisionPolicy = 'rename', onOutputDirChange,
  onStartReceive, onSelectReceiveDirectory, onOpenFolder, onCancel, onReset,
}: ReceivePanelProps) {
  const codeInputRef = useRef<HTMLInputElement>(null)
  const [code, setCode] = useState(initialCode)
  const [errorMsg, setErrorMsg] = useState('')
  const [feedback, setFeedback] = useState('')

  const state = update?.state ?? 'IDLE'

  const handlePasteCode = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (!text) return
      const normalized = normalizeReceiveCode(text)
      if (!normalized) {
        setErrorMsg(tr('Lời nhắn chia sẻ không chứa mã CrocCoc hợp lệ.'))
        return
      }
      setCode(normalized)
      setErrorMsg('')
      setFeedback(tr('Đã dán mã từ clipboard.'))
    } catch {
      setErrorMsg(tr('Không thể đọc bộ nhớ tạm. Hãy dán mã thủ công.'))
    }
  }

  const handleFillSample = () => {
    setCode(SAMPLE_CODE)
    setErrorMsg('')
    setFeedback(tr('Đã điền mã mẫu. Chọn Kiểm tra mã để tiếp tục.'))
    codeInputRef.current?.focus()
  }

  const handleSelectFolder = async () => {
    if (!onSelectReceiveDirectory) return
    try {
      const paths = await onSelectReceiveDirectory()
      if (paths.length > 0) {
        onOutputDirChange(paths[0])
        setErrorMsg('')
      }
    } catch (err) {
      setErrorMsg(describeTransferError(err, tr('Không thể chọn thư mục nhận.')))
    }
  }

  const handleStart = async (e: React.FormEvent) => {
    e.preventDefault()
    if (busy) return
    const trimmedCode = normalizeReceiveCode(code)
    const trimmedDir = outputDir.trim()

    if (!trimmedCode) {
      setErrorMsg(isMock ? tr('Nhập mã hoặc chọn Dùng mã mẫu.') : tr('Nhập mã kết nối.'))
      codeInputRef.current?.focus()
      return
    }
    if (!trimmedDir) {
      setErrorMsg(tr('Vui lòng chọn thư mục lưu tệp nhận.'))
      return
    }

    setErrorMsg('')
    try {
      await onStartReceive(trimmedCode, trimmedDir)
      setCode('')
      if (isMock) setFeedback(tr('Đã nhận diện mã mẫu. Không có tệp nào được tải xuống.'))
    } catch (err) {
      setErrorMsg(describeTransferError(err, tr('Không thể bắt đầu phiên nhận.')))
    }
  }

  const handleResetAll = () => {
    onReset()
    setCode('')
    setErrorMsg('')
    setFeedback('')
  }

  return (
    <section className="screen" id="nhan" aria-labelledby="receive-title">
      <header className="intro">
        <h1 id="receive-title" tabIndex={-1}>
          {tr('Nhận tệp')}
        </h1>
        <p>{tr('Nhập mã của người gửi. Thiết bị đã ghép đôi gửi thẳng, không cần mã.')}</p>
      </header>

      <form
        className={isMock ? 'panel receive-form form-panel preview-form' : 'panel receive-form form-panel'}
        id="receive-form"
        onSubmit={e => void handleStart(e)}
        noValidate
      >
        <div className="panel-head">
          <h2>{tr('Kết nối với người gửi')}</h2>
          {isMock && (
            <button type="button" className="sample" id="fill-code" onClick={handleFillSample} disabled={busy}>
              {tr('Dùng mã mẫu')}
            </button>
          )}
        </div>

        <div className="receive-fields">
          <div className="receive-field">
            <label htmlFor="receive-code">{tr('Mã kết nối')}</label>
            <div className="code-input-group">
              <input
                id="receive-code"
                ref={codeInputRef}
                type="text"
                placeholder={tr('Nhập mã hoặc dán lời nhắn chia sẻ')}
                value={code}
                onChange={(e) => {
                  setCode(e.target.value)
                  setErrorMsg('')
                  setFeedback('')
                }}
                autoComplete="off"
                spellCheck="false"
                maxLength={96}
                disabled={busy}
                aria-invalid={Boolean(errorMsg)}
                aria-describedby="receive-feedback"
              />
              {!isMock && (
                <button type="button" className="button tonal-leaf" onClick={() => void handlePasteCode()} disabled={busy} title={tr('Dán từ clipboard')}>
                  {tr('Dán')}
                </button>
              )}
            </div>
          </div>

          {!isMock && (
            <div className="receive-field">
              <label htmlFor="receive-dir">
                {tr('Thư mục lưu tệp')} · {collisionPolicy === 'reject' ? tr('Từ chối ghi đè') : tr('Tự động đổi tên')}
              </label>
              <div className="dir-input-group">
                <input
                  id="receive-dir"
                  type="text"
                  placeholder={onSelectReceiveDirectory ? tr('Chọn thư mục lưu trên máy tính') : tr('Thư mục nhận (VD: Downloads)')}
                  value={outputDir}
                  onChange={(e) => onOutputDirChange(e.target.value)}
                  disabled={busy}
                />
                {onSelectReceiveDirectory && (
                  <button type="button" className="button secondary" onClick={() => void handleSelectFolder()} disabled={busy}>
                    {tr('Chọn')}
                  </button>
                )}
              </div>
            </div>
          )}
        </div>

        <p className="panel-note" id="receive-feedback" role="status" data-error={errorMsg ? '' : undefined}>
          {errorMsg || feedback || (isMock ? tr('Mã nhập chỉ được kiểm tra trong bản xem trước.') : tr('Bạn xem danh sách tệp và đồng ý trước khi tải về.'))}
        </p>

        <div className="panel-foot">
          <span />
          <button
            className="button primary"
            type="submit"
            disabled={busy || (!isMock && (!normalizeReceiveCode(code) || !outputDir.trim()))}
          >
            {isRunning(state) ? tr('Tạo phiên nhận khác') : isMock ? tr('Kiểm tra mã') : tr('Nhận tệp')}
            <svg className="icon" aria-hidden="true">
              <use href="#i-arrow" />
            </svg>
          </button>
        </div>
      </form>

      {state !== 'IDLE' && state !== 'AWAITING_ACCEPTANCE' && (
        <div className={isMock ? 'panel receive-form preview-form' : 'panel receive-form'}>
          <TransferProgress update={update} direction="receive" isDesktop={!isMock} onCancel={onCancel} onReset={handleResetAll} />
          {state === 'COMPLETED' && onOpenFolder && update && (
            <div className="panel-foot">
              <span />
              <button type="button" className="button tonal-leaf" onClick={() => onOpenFolder(update.transferID)}>{tr('Mở thư mục')}</button>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
