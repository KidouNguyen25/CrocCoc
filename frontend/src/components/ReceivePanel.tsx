import { tr } from '../i18n.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { normalizeReceiveCode } from '../utils/receiveCode.ts'
import { useRef, useState } from 'react'
import type { TransferUpdate } from '../transfer.ts'
import { isRunning } from '../transfer.ts'
import { SAMPLE_CODE } from '../mockTransfer.ts'
import { TransferProgress } from './TransferProgress.tsx'
import { ReceiveOfferDialog } from './ReceiveOfferDialog.tsx'

interface ReceivePanelProps {
  update?: TransferUpdate
  busy: boolean
  isMock: boolean
  outputDir: string
  onOutputDirChange: (path: string) => void
  sessionDirectory: string
  decisionPending: boolean
  decisionError: string
  onStartReceive: (code: string, outputDir: string) => Promise<void>
  onSelectReceiveDirectory?: () => Promise<string[]>
  onDecideReceive?: (accept: boolean, paths?: string[]) => Promise<void>
  onCancel: () => void
  onReset: () => void
}

export function ReceivePanel({
  update,
  busy,
  isMock,
  outputDir,
  onOutputDirChange,
  sessionDirectory,
  decisionPending,
  decisionError,
  onStartReceive,
  onSelectReceiveDirectory,
  onDecideReceive,
  onCancel,
  onReset,
}: ReceivePanelProps) {
  const codeInputRef = useRef<HTMLInputElement>(null)
  const [code, setCode] = useState('')
  const [errorMsg, setErrorMsg] = useState('')
  const [feedback, setFeedback] = useState('')
  const [folderCopied, setFolderCopied] = useState(false)

  const state = update?.state ?? 'IDLE'
  const activeRunning = isRunning(state)
  const isAwaiting = state === 'AWAITING_ACCEPTANCE' && !!update?.receiveOffer

  const handlePasteCode = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (text) {
        const normalized = normalizeReceiveCode(text)
        if (!normalized) {
          setErrorMsg(tr('Lời nhắn chia sẻ không chứa mã CrocCoc hợp lệ.'))
          return
        }
        setCode(normalized)
        setErrorMsg('')
        setFeedback(tr('Đã dán mã từ clipboard.'))
      }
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

  const handleStart = async (e?: React.FormEvent) => {
    if (e) e.preventDefault()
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
      setCode('') // Do not retain the secret passphrase in the input field
      if (isMock) setFeedback(tr('Đã nhận diện mã mẫu. Không có tệp nào được tải xuống.'))
    } catch (err) {
      setErrorMsg(describeTransferError(err, tr('Không thể bắt đầu phiên nhận.')))
    }
  }

  const handleCopyFolderPath = async () => {
    try {
      await navigator.clipboard.writeText(sessionDirectory)
      setFolderCopied(true)
      setTimeout(() => setFolderCopied(false), 2000)
    } catch {
      setErrorMsg(tr('Không thể sao chép đường dẫn. Hãy sao chép thủ công.'))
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
        <p>{tr('Nhập mã do người gửi cung cấp để bắt đầu.')}</p>
      </header>

      <form
        className={isMock ? 'panel receive-form form-panel preview-form' : 'panel receive-form form-panel'}
        id="receive-form"
        onSubmit={handleStart}
        noValidate
      >
        <div className="panel-head">
          <h2>{tr('Kết nối với người gửi')}</h2>
          {isMock && (
            <button
              type="button"
              className="sample"
              id="fill-code"
              onClick={handleFillSample}
              disabled={busy}
            >
              {tr('Dùng mã mẫu')}
            </button>
          )}
        </div>

        <div className="receive-fields">
          <div className="receive-field">
            <label htmlFor="receive-code">{tr('Mã Croc')}</label>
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
                <button
                  type="button"
                  className="button secondary"
                  onClick={() => void handlePasteCode()}
                  disabled={busy}
                  title={tr('Dán từ clipboard')}
                >
                  {tr('Dán')}
                </button>
              )}
            </div>
          </div>

          {!isMock && (
            <div className="receive-field">
              <label htmlFor="receive-dir">{tr('Thư mục lưu tệp')}</label>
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
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => void handleSelectFolder()}
                    disabled={busy}
                  >
                    {tr('Chọn')}
                  </button>
                )}
              </div>
            </div>
          )}
        </div>

        {errorMsg ? (
          <p className="panel-note" id="receive-feedback" role="status" data-error="">
            {errorMsg}
          </p>
        ) : (
          <p className="panel-note" id="receive-feedback" role="status">
            {feedback || (isMock ? tr('Mã nhập chỉ được kiểm tra trong bản xem trước.') : tr('Nhập mã kết nối an toàn.'))}
          </p>
        )}

        <div className="panel-foot">
          <span />
          <button
            className="button primary"
            type="submit"
            disabled={busy || (!isMock && (!normalizeReceiveCode(code) || !outputDir.trim()))}
          >
            {activeRunning ? tr('Tạo phiên nhận khác') : isMock ? tr('Kiểm tra mã') : tr('Nhận tệp')}
            <svg className="icon" aria-hidden="true">
              <use href="#i-arrow" />
            </svg>
          </button>
        </div>
      </form>

      {/* Progress and results */}
      {state !== 'IDLE' && !isAwaiting && (
        <div className="panel narrow" style={{ marginTop: '16px' }}>
          <TransferProgress
            update={update}
            direction="receive"
            isDesktop={!isMock}
            onCancel={onCancel}
            onReset={handleResetAll}
          />

          {state === 'COMPLETED' && !isMock && sessionDirectory && (
            <div style={{ marginTop: '16px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '12px' }}>
              <span style={{ fontSize: '13px', color: 'var(--muted)' }}>
                {tr('Đã lưu tại:')} <code style={{ color: 'var(--leaf)' }}>{sessionDirectory}</code>
              </span>
              <button
                type="button"
                className="button secondary"
                onClick={() => void handleCopyFolderPath()}
              >
                {folderCopied ? tr('Đã sao chép') : tr('Sao chép đường dẫn')}
              </button>
            </div>
          )}
        </div>
      )}

      {/* Offer dialog when awaiting user decision */}
      {isAwaiting && update?.receiveOffer && (
        <ReceiveOfferDialog
          key={update.receiveOffer.offerID}
          offer={update.receiveOffer}
          onDecide={(accept, paths) => {
            if (onDecideReceive) {
              void onDecideReceive(accept, paths)
            } else if (!accept) {
              onCancel()
            }
          }}
          disabled={decisionPending}
          error={decisionError}
        />
      )}
    </section>
  )
}