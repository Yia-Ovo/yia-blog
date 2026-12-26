import { weatherMessages } from './weather'
import { dailyQuoteMessages } from './dailyQuote'
import { useSyncExternalStore } from 'react'
import { novelMessages } from './novel'
import { commonMessages } from './common'
import { publicMessages } from './public'

export const locales = ['zh-CN', 'en', 'ja', 'vi'] as const
export type Locale = typeof locales[number]
export const localeNames: Record<Locale, string> = { 'zh-CN': '中文', en: 'English', ja: '日本語', vi: 'Tiếng Việt' }
export const localeStorageKey = 'yia.locale'
export type MessageTranslations = { en: string; ja: string; vi: string }
export type MessageDictionary = Record<string, MessageTranslations>
export type MessageModule = 'news' | 'ai' | 'ai-workspace' | 'ai-study' | 'homeUpdates' | 'account' | 'accountManagement' | 'editor'
const moduleOrder: readonly MessageModule[] = ['news', 'ai', 'ai-workspace', 'ai-study', 'homeUpdates', 'account', 'accountManagement', 'editor']
const registeredMessages = new Map<MessageModule, MessageDictionary>()
const coreMessages: MessageDictionary = {
  ...dailyQuoteMessages, ...weatherMessages, ...novelMessages, ...publicMessages, ...commonMessages,
}
export const messages: MessageDictionary = Object.assign(Object.create(null), coreMessages)
export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (locales as readonly string[]).includes(value)
}
export function readSavedLocale(): Locale {
  try {
    const saved = localStorage.getItem(localeStorageKey)
    return isLocale(saved) ? saved : 'zh-CN'
  } catch { return 'zh-CN' }
}
let locale = readSavedLocale()
const listeners = new Set<() => void>()
export const getLocale = () => locale
let snapshot = { locale, revision: 0 }
const serverSnapshot = { locale: 'zh-CN' as Locale, revision: 0 }
const getSnapshot = () => snapshot
const getServerSnapshot = () => serverSnapshot

function sameMessages(left: MessageDictionary, right: MessageDictionary): boolean {
  const keys = Object.keys(left)
  return keys.length === Object.keys(right).length && keys.every(key => {
    const before = left[key], after = right[key]
    return !!before && !!after && before.en === after.en && before.ja === after.ja && before.vi === after.vi
  })
}

/** 页面词条同步注册；按固定顺序合并，共用文案始终以核心词典为准。 */
export function registerMessages(moduleID: MessageModule, entries: MessageDictionary): void {
  const nextModule = Object.fromEntries(Object.entries(entries).map(([key, value]) => [key, { ...value }]))
  const previous = registeredMessages.get(moduleID)
  if (previous && sameMessages(previous, nextModule)) return
  registeredMessages.set(moduleID, nextModule)
  const next: MessageDictionary = Object.create(null)
  for (const id of moduleOrder) {
    const values = registeredMessages.get(id)
    if (values) Object.assign(next, values)
  }
  Object.assign(next, coreMessages)
  if (sameMessages(messages, next)) return
  // 同名模块替换时移除旧词条，避免热更新留下已删除的文案。
  for (const key of Object.keys(messages)) if (!Object.hasOwn(next, key)) delete messages[key]
  Object.assign(messages, next)
  snapshot = { locale, revision: snapshot.revision + 1 }
  listeners.forEach(listener => listener())
}

function applyLocale(next: Locale) {
  const changed = next !== locale
  locale = next
  if (typeof document !== 'undefined') document.documentElement.lang = locale
  if (changed) {
    snapshot = { locale, revision: snapshot.revision }
    listeners.forEach((listener) => listener())
  }
}
applyLocale(locale)

export function setLocale(next: Locale) {
  if (!isLocale(next)) return
  applyLocale(next)
  try { localStorage.setItem(localeStorageKey, next) } catch { /* 禁用存储时仍可在当前页面切换。 */ }
}
function onStorage(event: StorageEvent) {
  if (event.key !== localeStorageKey && event.key !== null) return
  try { if (event.storageArea && event.storageArea !== localStorage) return } catch { return }
  const value = event.key === null ? null : event.newValue
  applyLocale(isLocale(value) ? value : 'zh-CN')
}
export function subscribeLocale(listener: () => void) {
  if (listeners.size === 0 && typeof window !== 'undefined') window.addEventListener('storage', onStorage)
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0 && typeof window !== 'undefined') window.removeEventListener('storage', onStorage)
  }
}
/** 中文原文作为词条键；只用于界面文案，用户正文等内容不传入翻译。 */
export function t(source: string, params: Record<string, string | number> = {}): string {
  const translation = Object.hasOwn(messages, source) ? messages[source] : undefined
  const text = locale === 'zh-CN' ? source : translation?.[locale] || source
  return text.replace(/\{(\w+)\}/g, (placeholder, key: string) => Object.hasOwn(params, key) ? String(params[key]) : placeholder)
}
export function useI18n() {
  const current = useSyncExternalStore(subscribeLocale, getSnapshot, getServerSnapshot)
  return { locale: current.locale, setLocale, t }
}
