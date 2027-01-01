import { tr } from '../i18n.ts'
import type { VisibilityMode } from '../transfer.ts'

export type AppRoute = 'home' | 'gui' | 'nhan' | 'phien' | 'tin-cay' | 'engine'

export interface SidebarRailProps {
  activeRoute: AppRoute
  onRouteChange: (route: AppRoute) => void
  isMock: boolean
  crocAvailable?: boolean
  visibility?: VisibilityMode
  lanEnabled?: boolean
  activeCount: number
  queueCount: number
  version: string
}

export function SidebarRail({
  activeRoute, onRouteChange, isMock, crocAvailable = false, visibility = 'everyone', lanEnabled = false, activeCount, queueCount, version,
}: SidebarRailProps) {
  const routes: { id: AppRoute; label: string; iconId: string }[] = [
    { id: 'home', label: tr('Trang chủ'), iconId: 'i-home' },
    { id: 'gui', label: tr('Gửi tệp'), iconId: 'i-send' },
    { id: 'nhan', label: tr('Nhận tệp'), iconId: 'i-receive' },
    { id: 'tin-cay', label: tr('Thiết bị'), iconId: 'i-laptop' },
    { id: 'phien', label: tr('Hoạt động'), iconId: 'i-transfers' },
    { id: 'engine', label: tr('Cài đặt'), iconId: 'i-settings' },
  ]

  const badgeCount = activeCount + queueCount
  const footTitle = activeCount > 0
    ? tr(`Đang truyền (${activeCount})`)
    : isMock ? tr('Chế độ mô phỏng') : crocAvailable ? tr('Sẵn sàng') : tr('Chưa kết nối')
  const footSubtitle = isMock
    ? tr('Bản xem trước cục bộ')
    : !lanEnabled
      ? tr('Dò tìm trong LAN đang tắt')
      : visibility === 'hidden'
        ? tr('Đang ẩn với thiết bị khác')
        : visibility === 'trusted' ? tr('Hiện với thiết bị đã ghép đôi') : tr('Hiện với mọi người trong LAN')

  return (
    <aside className="rail">
      <nav aria-label={tr('Điều hướng')}>
        {routes.map((r) => (
          <button
            key={r.id}
            type="button"
            className={activeRoute === r.id ? 'active' : ''}
            aria-current={activeRoute === r.id ? 'page' : undefined}
            onClick={() => onRouteChange(r.id)}
          >
            <svg className="icon" aria-hidden="true">
              <use href={`#${r.iconId}`} />
            </svg>
            <span className="nav-label">{r.label}</span>
            {r.id === 'phien' && badgeCount > 0 && (
              <span className="nav-count">{badgeCount}</span>
            )}
          </button>
        ))}
      </nav>
      <div className="rail-foot">
        <span className="rail-foot-status">
          <span
            className="rail-foot-dot"
            data-ready={!isMock && crocAvailable && activeCount === 0 ? '' : undefined}
            data-busy={activeCount > 0 ? '' : undefined}
            aria-hidden="true"
          />
          <span>{footTitle}</span>
        </span>
        <small>{footSubtitle}</small>
        <small>v{version}</small>
      </div>
    </aside>
  )
}
