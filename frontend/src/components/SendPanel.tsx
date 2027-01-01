import { tr } from '../i18n.ts'
import { describeTransferError } from '../utils/transferErrors.ts'
import { useEffect, useRef, useState } from 'react'
import type { DeviceView, DroppedSource, JunkResult, ShareChannel, TransferUpdate } from '../transfer.ts'
import { isRunning } from '../transfer.ts'
import { formatBytes } from '../utils/formatters.ts'
import { FileList } from './FileList.tsx'
import type { SelectedFileItem } from './FileList.tsx'
import { TransferProgress } from './TransferProgress.tsx'
import { ConnectionQR } from './ConnectionQR.tsx'
import { DeviceIcon, deviceStatus, isUsable, SwitchRow } from './common.tsx'

export type SendInput = { paths: string[] } | { text: string }
export type TextKind = 'text' | 'url' | 'contact'

function sourceRootName(path: string): string {
  const trimmed = path.replace(/[/\\]+$/, '')
  return trimmed.split(/[/\\]/).pop() || trimmed
}

function appendDistinctRoots(existing: SelectedFileItem[], incoming: SelectedFileItem[]): SelectedFileItem[] {
  const paths = new Set(existing.map((item) => item.path.replace(/[/\\]+$/, '').replace(/\//g, '\\').toLowerCase()))
  const roots = new Set(existing.map((item) => item.name.trim().toLowerCase()))
  const merged = [...existing]
  for (const item of incoming) {
    const path = item.path.replace(/[/\\]+$/, '').replace(/\//g, '\\').toLowerCase()
    const root = item.name.trim().toLowerCase()
    if (!path || !root || paths.has(path) || roots.has(root)) continue
    paths.add(path)
    roots.add(root)
    merged.push(item)
  }
  return merged
}

function textKind(body: string): TextKind {
  const text = body.trim()
  if (/^https?:\/\/\S+$/i.test(text)) return 'url'
  return text.startsWith('BEGIN:VCARD') ? 'contact' : 'text'
}

interface SendPanelProps {
  hidden: boolean
  update?: TransferUpdate
  connectionCode?: string
  busy: boolean
  isMock: boolean
  devices: DeviceView[]
  zipByDefault: boolean
  /** Files and texts from a drop, a paste, Explorer or another screen. */
  subscribeInput: (handler: (input: SendInput) => void) => () => void
  onStartSend: (paths: string[], zip: boolean) => Promise<void>
  onSendToDevices: (deviceIDs: string[], paths: string[], zip: boolean) => Promise<void>
  onSendText: (deviceIDs: string[], kind: TextKind, body: string) => Promise<void>
  inspectDroppedPaths?: (paths: string[]) => Promise<DroppedSource[]>
  countJunk?: (paths: string[]) => Promise<JunkResult>
  onSelectPaths?: (kind: 'sendFiles' | 'sendDirectory') => Promise<string[]>
  onCopySendCode?: () => Promise<void>
  onShareSendCode?: (channel: ShareChannel) => Promise<void>
  onOpenPairing: () => void
  onCancel: () => void
  onReset: () => void
}

export function SendPanel({
  hidden, update, connectionCode, busy, isMock, devices, zipByDefault, subscribeInput, onStartSend, onSendToDevices,
  onSendText, inspectDroppedPaths, countJunk, onSelectPaths, onCopySendCode, onShareSendCode, onOpenPairing, onCancel, onReset,
}: SendPanelProps) {
  const [mode, setMode] = useState<'files' | 'text'>('files')
  const [items, setItems] = useState<SelectedFileItem[]>([])
  const currentItems = useRef(items)
  currentItems.current = items
  const [text, setText] = useState('')
  const [chosen, setChosen] = useState<string[]>([])
  const [zipChoice, setZipChoice] = useState<boolean>()
  const [junk, setJunk] = useState<JunkResult>()
  const [starting, setStarting] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')
  const [copyStatus, setCopyStatus] = useState('')
  const [sharing, setSharing] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const state = update?.state ?? 'IDLE'
  const activeCode = update?.connectionCode || connectionCode || ''
  const waiting = state === 'WAITING_FOR_PEER' || state === 'PREPARING'
  const targets = devices.filter(isUsable)
  const recipients = targets.filter(device => chosen.includes(device.deviceID))
  const zip = zipChoice ?? zipByDefault
  const hasContent = mode === 'files' ? items.length > 0 : text.trim() !== ''
  const disabled = busy || starting

  const addItems = (incoming: SelectedFileItem[], skipped = 0) => {
    const merged = appendDistinctRoots(currentItems.current, incoming)
    const duplicate = skipped > 0 || merged.length < currentItems.current.length + incoming.length
    currentItems.current = merged
    setItems(merged)
    setMode('files')
    setErrorMsg(duplicate ? tr('Đã bỏ qua mục trùng đường dẫn hoặc tên gốc.') : '')
  }

  useEffect(() => {
    let active = true
    let chain = Promise.resolve()
    const unsubscribe = subscribeInput(input => {
      if ('text' in input) {
        setMode('text')
        setText(input.text)
        setErrorMsg('')
        return
      }
      if (!inspectDroppedPaths) return
      chain = chain.then(async () => {
        try {
          const sources = await inspectDroppedPaths(input.paths)
          if (active) addItems(sources.map(source => ({ ...source, id: source.path })), input.paths.length - sources.length)
        } catch (err) {
          if (active) setErrorMsg(describeTransferError(err, tr('Không thể đọc nguồn kéo thả.')))
        }
      })
    })
    return () => { active = false; unsubscribe() }
  }, [subscribeInput, inspectDroppedPaths])

  // Build output and caches are only worth a hint when a folder is selected.
  const folderKey = items.filter(item => item.isDirectory).map(item => item.path).join('\n')
  useEffect(() => {
    setJunk(undefined)
    if (!folderKey || !countJunk) return
    let active = true
    void countJunk(folderKey.split('\n')).then(result => { if (active) setJunk(result) }).catch(() => undefined)
    return () => { active = false }
  }, [folderKey, countJunk])

  const addBrowserFiles = (files: FileList | File[]) => addItems(Array.from(files).map(file => ({
    id: `${file.name}-${file.size}-${Date.now()}-${Math.random()}`, name: file.name, path: file.name, size: file.size, isDirectory: false,
  })))

  const pick = async (kind: 'sendFiles' | 'sendDirectory') => {
    if (!onSelectPaths) {
      fileInputRef.current?.click()
      return
    }
    try {
      const paths = (await onSelectPaths(kind)).filter(Boolean)
      if (paths.length > 0) {
        addItems(paths.map(path => ({ id: path, path, name: sourceRootName(path), isDirectory: kind === 'sendDirectory' })))
      }
    } catch (err) {
      setErrorMsg(describeTransferError(err, tr('Không thể chọn đường dẫn.')))
    }
  }

  const start = async (toDevices: boolean) => {
    if (!hasContent || disabled) return
    setStarting(true)
    setErrorMsg('')
    setCopyStatus('')
    const ids = toDevices ? recipients.map(device => device.deviceID) : []
    try {
      if (mode === 'text') {
        await onSendText(ids, textKind(text), text)
        setText('')
      } else {
        const paths = items.map(item => item.path)
        await (toDevices ? onSendToDevices(ids, paths, zip) : onStartSend(paths, zip))
        if (toDevices) setItems([])
      }
    } catch (err) {
      setErrorMsg(describeTransferError(err, tr('Không thể bắt đầu phiên gửi.')))
    } finally {
      setStarting(false)
    }
  }

  const handleCopy = async () => {
    if (!activeCode) return
    try {
      if (!isMock && onCopySendCode) await onCopySendCode()
      else await navigator.clipboard.writeText(activeCode)
      setCopyStatus(tr('Đã chép mã.'))
    } catch {
      setCopyStatus(tr('Không thể sao chép an toàn. Vui lòng đọc mã trực tiếp trên màn hình.'))
    }
  }

  const handleShare = async (channel: ShareChannel) => {
    if (!onShareSendCode || state !== 'WAITING_FOR_PEER' || sharing) return
    setSharing(true)
    try {
      await onShareSendCode(channel)
      setCopyStatus(tr('Đã sao chép lời nhắn an toàn. Chọn người nhận và dán (Ctrl+V) để gửi.'))
    } catch {
      setCopyStatus(tr('Không thể chia sẻ mã an toàn. Vui lòng thử lại.'))
    } finally {
      setSharing(false)
    }
  }

  const resetAll = () => {
    onReset()
    setItems([])
    setText('')
    setErrorMsg('')
    setCopyStatus('')
  }

  const totalSize = items.reduce((sum, item) => sum + (item.size ?? 0), 0)
  const selectionSummary = items.length === 0
    ? tr('Chưa chọn tệp')
    : tr(`${items.length} mục${items.every(item => item.size !== undefined) ? ' / ' + formatBytes(totalSize) : ''}`)
  const zipHint = junk && junk.entries > 0
    ? tr(`Bỏ ${junk.entries} thư mục thừa như node_modules, .git và cache, bớt ${formatBytes(junk.bytes)}.`)
    : tr('Bỏ node_modules, .git, cache và tệp tạm. Tệp gốc không thay đổi.')

  return (
    <section className="screen" id="gui" aria-labelledby="send-title" hidden={hidden}>
      <header className="intro intro-row">
        <div>
          <h1 id="send-title" tabIndex={-1}>{tr('Gửi')}</h1>
          <p>{tr('Gửi thẳng tới thiết bị đã ghép đôi, hoặc tạo mã cho người khác.')}</p>
        </div>
        <div className="segmented seg-leaf seg-large" role="group" aria-label={tr('Loại nội dung')}>
          <button type="button" className={mode === 'files' ? 'active' : ''} aria-pressed={mode === 'files'} onClick={() => setMode('files')}>{tr('Tệp')}</button>
          <button type="button" className={mode === 'text' ? 'active' : ''} aria-pressed={mode === 'text'} onClick={() => setMode('text')}>{tr('Văn bản')}</button>
        </div>
      </header>

      <input ref={fileInputRef} type="file" multiple hidden onChange={e => { if (e.target.files) addBrowserFiles(e.target.files); e.target.value = '' }} />

      <div className="send-grid">
        <section className={'panel queue' + (onSelectPaths ? ' native-drop-target' : '')} aria-labelledby="files-title">
          <div className="panel-head">
            <h2 id="files-title">{mode === 'files' ? tr('Tệp cần gửi') : tr('Văn bản cần gửi')}</h2>
            <div className="panel-head-actions">
              {mode === 'files' && <span className="pill pill-round pill-neutral" id="selection" role="status">{selectionSummary}</span>}
              {isMock && mode === 'files' && (
                <button type="button" className="sample" disabled={disabled}
                  onClick={() => addItems([{ id: 'sample-zip', name: 'CrocCoc-demo.zip', path: 'CrocCoc-demo.zip', size: 2654208, isDirectory: false }])}>
                  {tr('Dùng tệp mẫu')}
                </button>
              )}
            </div>
          </div>

          {mode === 'text' ? (
            <textarea className="send-text" rows={9} value={text} aria-label={tr('Văn bản cần gửi')} disabled={disabled}
              placeholder={tr('Nhập văn bản, liên kết hoặc danh thiếp vCard')} onChange={e => { setText(e.target.value); setErrorMsg('') }} />
          ) : (
            <>
              <button type="button" className="drop-banner" data-empty={items.length === 0 ? '' : undefined} disabled={disabled} onClick={() => void pick('sendFiles')}
                onDragOver={e => { if (!onSelectPaths) e.preventDefault() }}
                onDrop={e => { if (!onSelectPaths) { e.preventDefault(); addBrowserFiles(e.dataTransfer.files) } }}>
                <strong>{tr('Kéo thả tệp hoặc thư mục vào đây')}</strong>
                <span>{tr('Bấm để chọn tệp, hoặc dán ảnh chụp màn hình bằng Ctrl+V')}</span>
              </button>
              {items.length > 0 && <FileList items={items} onRemove={id => setItems(prev => prev.filter(item => item.id !== id))} disabled={disabled} />}
              <div className="panel-foot">
                <div className="intro-actions">
                  <button type="button" className="button secondary" onClick={() => void pick('sendFiles')} disabled={disabled}>{tr('Thêm tệp')}</button>
                  <button type="button" className="button secondary" onClick={() => void pick('sendDirectory')} disabled={disabled}>{tr('Thêm thư mục')}</button>
                </div>
                {items.length > 1 && <button type="button" className="button compact quiet" disabled={disabled} onClick={() => setItems([])}>{tr('Bỏ hết')}</button>}
              </div>
              {items.length > 0 && countJunk && (
                <SwitchRow label={tr('Nén gọn thành một tệp ZIP')} hint={zipHint} checked={zip} disabled={disabled} onChange={setZipChoice} />
              )}
            </>
          )}
          {errorMsg && <div className="error-alert" role="alert"><span>{errorMsg}</span></div>}
        </section>

        <section className="panel handoff" aria-labelledby="handoff-title">
          {state !== 'IDLE' ? (
            <>
              <div className="panel-head"><h2 id="handoff-title">{activeCode && waiting ? tr('Mã kết nối') : tr('Phiên gửi')}</h2></div>
              {activeCode && waiting && (
                <>
                  <div className="code-slot">
                    <output id="send-code" aria-label={tr('Mã kết nối')} data-ready="">{activeCode}</output>
                    <button type="button" className="button primary compact" onClick={() => void handleCopy()}>{tr('Chép')}</button>
                  </div>
                  <p className="panel-note" role="status">{copyStatus || tr('Gửi mã này cho người nhận qua kênh bạn tin cậy.')}</p>
                  <ConnectionQR code={activeCode} key={update?.transferID || activeCode}
                    caption={tr('Quét bằng CrocCoc trên điện thoại để tự điền mã. Mã QR là bí mật, không chia sẻ công khai.')} />
                  {onShareSendCode && state === 'WAITING_FOR_PEER' && (
                    <div className="share-grid" role="group" aria-label={tr('Chia sẻ mã qua')}>
                      <button type="button" className="button secondary" disabled={sharing} onClick={() => void handleShare('email')}>Email</button>
                      <button type="button" className="button secondary" disabled={sharing} onClick={() => void handleShare('zalo')}>Zalo</button>
                      <button type="button" className="button secondary" disabled={sharing} onClick={() => void handleShare('messenger')}>Messenger</button>
                    </div>
                  )}
                </>
              )}
              <TransferProgress update={update} connectionCode={connectionCode} direction="send" isDesktop={!isMock} hideQR
                onCopySendCode={onCopySendCode} onCancel={onCancel} onReset={resetAll} />
              {isRunning(state) && (
                <button type="button" className="button secondary block" onClick={resetAll}>{tr('Gửi mục khác trong lúc chờ')}</button>
              )}
            </>
          ) : (
            <>
              <div className="panel-head"><h2 id="handoff-title">{tr('Gửi tới')}</h2></div>
              {targets.length === 0 ? (
                <p className="panel-note">
                  {tr('Chưa có thiết bị ghép đôi.')}{' '}
                  <button type="button" className="link-btn" onClick={onOpenPairing}>{tr('Ghép đôi thiết bị')}</button>
                </p>
              ) : (
                <>
                  <ul className="recipient-list">
                    {targets.map(device => {
                      const picked = chosen.includes(device.deviceID)
                      return (
                        <li key={device.deviceID}>
                          <label className="recipient" data-picked={picked ? '' : undefined}>
                            <input type="checkbox" checked={picked} disabled={disabled || (mode === 'text' && !device.online)}
                              onChange={() => setChosen(prev => picked ? prev.filter(id => id !== device.deviceID) : [...prev, device.deviceID])} />
                            <DeviceIcon device={device} />
                            <span className="recipient-text">
                              <strong>{device.displayName}</strong>
                              <small>{deviceStatus(device)}</small>
                            </span>
                          </label>
                        </li>
                      )
                    })}
                  </ul>
                  <button type="button" className="button primary block" disabled={disabled || !hasContent || recipients.length === 0} onClick={() => void start(true)}>
                    {starting ? tr('Đang chuẩn bị…')
                      : recipients.length === 1 ? tr(`Gửi tới ${recipients[0].displayName}`)
                        : recipients.length > 1 ? tr(`Gửi tới ${recipients.length} thiết bị`) : tr('Chọn thiết bị nhận')}
                  </button>
                  {mode === 'files' && recipients.some(device => !device.online) && (
                    <p className="panel-note">{tr('Thiết bị ngoại tuyến sẽ nhận khi trực tuyến trở lại, trong vòng 7 ngày.')}</p>
                  )}
                  <div className="or-line"><span>{tr('hoặc')}</span></div>
                </>
              )}
              <button type="button" className={`button block ${targets.length === 0 ? 'primary' : 'secondary'}`} disabled={disabled || !hasContent} onClick={() => void start(false)}>
                {starting && recipients.length === 0 ? tr('Đang chuẩn bị…') : tr('Tạo mã cho người khác')}
              </button>
              <p className="panel-note">{tr('Người nhận nhập mã hoặc quét QR. Dữ liệu được mã hóa đầu cuối.')}</p>
            </>
          )}
        </section>
      </div>
    </section>
  )
}
