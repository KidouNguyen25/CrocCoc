import { useSyncExternalStore } from 'react'
import { EN } from './i18n.en.ts'

export type Language = 'vi' | 'en'

export const LANGUAGE_KEY = 'croccoc.language.v1'

type StorageLike = Pick<Storage, 'getItem' | 'setItem'>

let current: Language = 'vi'
const listeners = new Set<() => void>()

/** Read a saved language. Anything other than a known value gives Vietnamese. */
export function loadLanguage(storage: Pick<Storage, 'getItem'>): Language {
  try {
    return storage.getItem(LANGUAGE_KEY) === 'en' ? 'en' : 'vi'
  } catch {
    return 'vi'
  }
}

export function getLanguage(): Language {
  return current
}

export function setLanguage(language: Language, storage?: StorageLike): void {
  if (language !== 'vi' && language !== 'en') return
  current = language
  try {
    storage?.setItem(LANGUAGE_KEY, language)
  } catch {
    // Blocked storage only loses the saved choice.
  }
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** Re-render the calling component when the language changes. */
export function useLanguage(): Language {
  return useSyncExternalStore(subscribe, getLanguage, getLanguage)
}

const exact = new Map<string, string>()
const patterns: { regex: RegExp; template: string; fixed: number }[] = []

for (const [vi, en] of Object.entries(EN)) {
  if (vi.includes('{0}')) {
    const source = vi.replace(/[.*+?^$()|[\]\\]/g, '\\$&').replace(/\{(\d+)\}/g, () => '(.*?)')
    patterns.push({ regex: new RegExp(`^${source}$`, 's'), template: en, fixed: vi.replace(/\{\d+\}/g, '').length })
  } else {
    exact.set(vi, en)
  }
}
// The pattern with the most fixed text is the most specific one, so try it first.
patterns.sort((a, b) => b.fixed - a.fixed)

/**
 * Translate a Vietnamese UI text. Vietnamese is the source language, so it is returned
 * unchanged in Vietnamese mode and for any text that has no English entry.
 * Entries containing {0}, {1}, ... match any text in those positions, so already
 * interpolated strings such as "Gửi 3 mục" can be translated at the point of display.
 */
export function tr(text: string): string {
  if (current === 'vi' || !text) return text
  const direct = exact.get(text)
  if (direct !== undefined) return direct
  for (const { regex, template } of patterns) {
    const match = regex.exec(text)
    if (match) return template.replace(/\{(\d+)\}/g, (_, index) => match[Number(index) + 1] ?? '')
  }
  return text
}

/** Locale for dates and numbers. */
export function locale(): string {
  return current === 'en' ? 'en-US' : 'vi-VN'
}
