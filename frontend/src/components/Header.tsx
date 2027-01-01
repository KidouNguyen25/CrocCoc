import { tr, useLanguage, setLanguage } from '../i18n.ts'
import type { Language } from '../i18n.ts'
import type { CrocInfo } from '../transfer.ts'
import type { ThemeMode } from '../utils/theme.ts'
import logoMark from '../assets/croccoc-mark.svg'

interface HeaderProps {
  deviceName?: string
  crocInfo?: CrocInfo
  isDesktop: boolean
  themeMode: ThemeMode
  resolvedTheme: 'dark' | 'light'
  onThemeChange: (mode: ThemeMode) => void
  onBrandClick?: () => void
}

export function Header({
  deviceName,
  crocInfo,
  isDesktop,
  themeMode,
  resolvedTheme,
  onThemeChange,
  onBrandClick,
}: HeaderProps) {
  const language = useLanguage()
  const isAvailable = Boolean(crocInfo?.available)
  const nextTheme: ThemeMode = themeMode === 'dark' ? 'light' : themeMode === 'light' ? 'system' : 'dark'
  const themeLabel = themeMode === 'system'
    ? tr('Hệ thống')
    : (resolvedTheme === 'dark' ? tr('Tối') : tr('Sáng'))

  const metaText = deviceName
    ? `${deviceName} · ${isDesktop ? 'Windows' : tr('Bản mô phỏng')}`
    : (isDesktop ? tr('Ứng dụng desktop') : tr('Bản mô phỏng'))

  return (
    <header className="topbar">
      <div className="topbar-left">
        <a
          href="#home"
          className="brand"
          aria-label={tr('CrocCoc — Trang chủ')}
          onClick={(e) => {
            if (onBrandClick) {
              e.preventDefault()
              onBrandClick()
            }
          }}
        >
          <span className="brand-mark-box" aria-hidden="true">
            <img className="brand-mark" src={logoMark} width="22" height="22" alt="" />
          </span>
          <span className="brand-wordmark-text">
            <span className="brand-word-croc">Croc</span>
            <span className="brand-word-coc">Coc</span>
          </span>
        </a>
        <span className="topbar-divider" aria-hidden="true" />
        <span className="topbar-meta">{metaText}</span>
      </div>

      <div className="topbar-right">
        {(!isDesktop || (crocInfo && !isAvailable)) && (
          <span className="engine-pill">
            <span className="engine-pill-dot" aria-hidden="true" />
            <span>{isDesktop ? tr('Bộ truyền tệp chưa sẵn sàng') : tr('Bản xem trước')}</span>
          </span>
        )}

        <div className="segmented" role="group" aria-label={tr('Ngôn ngữ')}>
          <button
            type="button"
            className={language === 'vi' ? 'active' : ''}
            aria-pressed={language === 'vi'}
            onClick={() => setLanguage('vi' as Language, window.localStorage)}
          >
            VI
          </button>
          <button
            type="button"
            className={language === 'en' ? 'active' : ''}
            aria-pressed={language === 'en'}
            onClick={() => setLanguage('en' as Language, window.localStorage)}
          >
            EN
          </button>
        </div>

        <button
          type="button"
          className="theme-btn"
          aria-label={tr('Giao diện')}
          title={tr('Giao diện')}
          onClick={() => onThemeChange(nextTheme)}
        >
          <svg className="icon" aria-hidden="true">
            <use href={resolvedTheme === 'dark' ? '#i-moon' : '#i-sun'} />
          </svg>
          <span>{themeLabel}</span>
        </button>
      </div>
    </header>
  )
}
