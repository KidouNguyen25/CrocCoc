export type ThemeMode = 'dark' | 'light' | 'system'

export const THEME_KEY = 'croccoc.theme.v1'

type StorageLike = Pick<Storage, 'getItem' | 'setItem'>

export function loadTheme(storage: Pick<Storage, 'getItem'>): ThemeMode {
  try {
    const value = storage.getItem(THEME_KEY)
    return value === 'light' || value === 'dark' || value === 'system' ? value : 'dark'
  } catch {
    return 'dark'
  }
}

export function saveTheme(storage: StorageLike, mode: ThemeMode): void {
  try {
    storage.setItem(THEME_KEY, mode)
  } catch {
    // Blocked storage only loses the saved choice.
  }
}

export function resolveTheme(mode: ThemeMode): 'dark' | 'light' {
  if (mode === 'light' || mode === 'dark') return mode
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  }
  return 'dark'
}

export function applyTheme(mode: ThemeMode): void {
  if (typeof document === 'undefined') return
  const resolved = resolveTheme(mode)
  document.documentElement.dataset.theme = resolved
  document.documentElement.style.colorScheme = resolved
}
