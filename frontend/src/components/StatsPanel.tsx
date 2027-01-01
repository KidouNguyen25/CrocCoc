import { useCallback, useEffect, useRef, useState } from 'react'
import { tr } from '../i18n.ts'
import type { TransferClient, TransferStats } from '../transfer.ts'
import { formatBytes, formatSpeed } from '../utils/formatters.ts'
import '../panels.css'

const SVG_WIDTH = 452
const SVG_HEIGHT = 144
const PAD_X = 16
const TOP_PAD = 10
const BASELINE_Y = 114
const PLOT_HEIGHT = BASELINE_Y - TOP_PAD
const LABEL_Y = 132
const SLOT_WIDTH = 30
const BAR_WIDTH = 10
const BAR_GAP = 2
const BAR_OFFSET = (SLOT_WIDTH - (BAR_WIDTH * 2 + BAR_GAP)) / 2

function formatDayMonth(isoDate: string): string {
  const parts = isoDate.split('-')
  if (parts.length === 3) return `${parts[2]}/${parts[1]}`
  return isoDate
}

function barHeight(bytes: number, maxBytes: number): number {
  if (bytes <= 0) return 0
  return Math.max(2, (bytes / maxBytes) * PLOT_HEIGHT)
}

export function StatsPanel({ client }: { client: TransferClient }) {
  const [stats, setStats] = useState<TransferStats | null>(null)
  const [error, setError] = useState('')
  const [resetting, setResetting] = useState(false)
  const mountedRef = useRef(true)
  const requestIdRef = useRef(0)

  const loadStats = useCallback(async () => {
    if (!client.getTransferStats) return
    const id = ++requestIdRef.current
    try {
      const next = await client.getTransferStats()
      if (!mountedRef.current || id !== requestIdRef.current) return
      setStats(next)
      setError('')
    } catch {
      if (!mountedRef.current || id !== requestIdRef.current) return
      setError(tr('Không thể tải thống kê.'))
    }
  }, [client])

  useEffect(() => {
    mountedRef.current = true
    if (!client.getTransferStats) return
    void loadStats()
    const unsub = client.subscribeEvent?.('queue:update', () => {
      void loadStats()
    })
    return () => {
      mountedRef.current = false
      unsub?.()
    }
  }, [client, loadStats])

  if (!client.getTransferStats) return null

  async function handleReset() {
    if (!client.resetTransferStats || resetting) return
    if (!window.confirm(tr('Xóa toàn bộ thống kê trên máy này?'))) return
    setResetting(true)
    setError('')
    try {
      await client.resetTransferStats()
      await loadStats()
    } catch {
      if (mountedRef.current) setError(tr('Không thể đặt lại thống kê.'))
    } finally {
      if (mountedRef.current) setResetting(false)
    }
  }

  const totalCount = stats
    ? stats.total.sentCount + stats.total.receivedCount + stats.total.failedCount
    : 0
  const days = stats ? stats.days.slice(-14) : []
  const maxBytes = Math.max(1, ...days.flatMap((day) => [day.sentBytes, day.receivedBytes]))
  const labelIndices = days.length > 0
    ? new Set([0, Math.floor((days.length - 1) / 2), days.length - 1])
    : new Set<number>()

  return (
    <section className="panel" aria-labelledby="stats-panel-title">
      <div className="panel-head">
        <h2 id="stats-panel-title">{tr('Thống kê')}</h2>
        {client.resetTransferStats && (
          <button
            type="button"
            className="button secondary compact"
            disabled={resetting}
            onClick={() => void handleReset()}
          >
            {tr('Đặt lại')}
          </button>
        )}
      </div>

      {error && (
        <p className="error-alert" role="alert">
          {error}
        </p>
      )}

      {stats && totalCount === 0 && (
        <p className="empty">{tr('Chưa có dữ liệu. Thống kê chỉ lưu tổng số trên máy này.')}</p>
      )}

      {stats && totalCount > 0 && (
        <div className="stats-body">
          <div className="stats-chart-wrap">
            <svg
              className="stats-chart"
              viewBox={`0 0 ${SVG_WIDTH} ${SVG_HEIGHT}`}
              role="img"
              aria-label={tr(
                `Biểu đồ 14 ngày: đã gửi ${formatBytes(stats.total.sentBytes)} (${stats.total.sentCount} lượt), đã nhận ${formatBytes(stats.total.receivedBytes)} (${stats.total.receivedCount} lượt), thất bại ${stats.total.failedCount} lượt`,
              )}
            >
              {days.map((day, index) => {
                const slotX = PAD_X + index * SLOT_WIDTH
                const sentX = slotX + BAR_OFFSET
                const receivedX = sentX + BAR_WIDTH + BAR_GAP
                const sentH = barHeight(day.sentBytes, maxBytes)
                const receivedH = barHeight(day.receivedBytes, maxBytes)
                return (
                  <g key={day.date || index}>
                    <title>
                      {tr(
                        `${day.date}: đã gửi ${formatBytes(day.sentBytes)}, đã nhận ${formatBytes(day.receivedBytes)}, thất bại ${day.failedCount}`,
                      )}
                    </title>
                    <rect
                      x={sentX}
                      y={BASELINE_Y - sentH}
                      width={BAR_WIDTH}
                      height={sentH}
                      fill="var(--leaf)"
                    />
                    <rect
                      x={receivedX}
                      y={BASELINE_Y - receivedH}
                      width={BAR_WIDTH}
                      height={receivedH}
                      fill="var(--info)"
                    />
                    {labelIndices.has(index) && (
                      <text
                        x={slotX + SLOT_WIDTH / 2}
                        y={LABEL_Y}
                        textAnchor="middle"
                        fontSize={11}
                        fill="var(--faint)"
                      >
                        {formatDayMonth(day.date)}
                      </text>
                    )}
                  </g>
                )
              })}
              <line
                x1={PAD_X}
                y1={BASELINE_Y}
                x2={SVG_WIDTH - PAD_X}
                y2={BASELINE_Y}
                stroke="var(--rule)"
                strokeWidth={1}
              />
            </svg>
            <div className="stats-legend">
              <span className="stats-legend-item">
                <span className="stats-swatch stats-swatch-sent" aria-hidden="true" />
                <span>{tr('Đã gửi')}</span>
              </span>
              <span className="stats-legend-item">
                <span className="stats-swatch stats-swatch-received" aria-hidden="true" />
                <span>{tr('Đã nhận')}</span>
              </span>
            </div>
          </div>

          <dl className="spec-list">
            <div>
              <dt>{tr('Tổng đã gửi')}</dt>
              <dd>{tr(`${formatBytes(stats.total.sentBytes)} (${stats.total.sentCount} lượt)`)}</dd>
            </div>
            <div>
              <dt>{tr('Tổng đã nhận')}</dt>
              <dd>{tr(`${formatBytes(stats.total.receivedBytes)} (${stats.total.receivedCount} lượt)`)}</dd>
            </div>
            <div>
              <dt>{tr('Thất bại')}</dt>
              <dd>{tr(`${stats.total.failedCount} lượt`)}</dd>
            </div>
            <div>
              <dt>{tr('Tốc độ cao nhất')}</dt>
              <dd>{formatSpeed(stats.bestBytesPerSec)}</dd>
            </div>
          </dl>
        </div>
      )}
    </section>
  )
}
