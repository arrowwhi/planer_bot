import { useSyncExternalStore } from 'react'

// Минимальные типы используемой части Telegram.WebApp. Поля необязательны: версии клиентов бывают старые.
interface WebApp {
  initData?: string
  colorScheme?: 'light' | 'dark'
  ready?(): void
  expand?(): void
  disableVerticalSwipes?(): void
  platform?: string
  isVersionAtLeast?(version: string): boolean
  requestFullscreen?(): void
  onEvent?(event: string, handler: () => void): void
  setHeaderColor?(color: string): void
  setBackgroundColor?(color: string): void
  setBottomBarColor?(color: string): void
  BackButton?: {
    show(): void
    hide(): void
    onClick(handler: () => void): void
    offClick(handler: () => void): void
  }
  HapticFeedback?: { impactOccurred(style: 'light'): void }
}

declare global {
  interface Window {
    Telegram?: { WebApp?: WebApp }
  }
}

const webApp = () => window.Telegram?.WebApp

/** Старые клиенты бросают исключение на незнакомых методах, а браузер — на запрещённом хранилище. */
function attempt(fn: () => void): void {
  try {
    fn()
  } catch {
    // Метод не поддерживается этой версией Telegram или хранилище недоступно.
  }
}

/** Telegram передаёт данные запуска в хэше адреса — их видно и без скрипта с telegram.org. */
const launchData = (hash: string) => new URLSearchParams(hash.replace(/^#/, '')).get('tgWebAppData') ?? ''

const STORAGE_KEY = 'planner:init-data'

/** Запоминает данные запуска на время вкладки: после перезагрузки страницы хэша в адресе уже нет. */
function remember(initData: string): string {
  if (initData) attempt(() => sessionStorage.setItem(STORAGE_KEY, initData))
  return initData
}

function recall(): string {
  let saved = ''
  attempt(() => {
    saved = sessionStorage.getItem(STORAGE_KEY) ?? ''
  })
  return saved
}

// Читается при загрузке модуля: дальше роутер меняет адрес, и хэш пропадает.
const launchInitData = remember(launchData(location.hash)) || recall()

export const getInitData = () => webApp()?.initData || launchInitData
export const inTelegram = () => getInitData() !== ''

/** Ждёт загрузки скрипта Telegram, но не дольше `timeout`: без него приложение тоже открывается. */
export function waitForTelegram(timeout: number): Promise<void> {
  const script = document.querySelector<HTMLScriptElement>('#telegram-sdk')
  if (!script || window.Telegram || script.dataset.failed) return Promise.resolve()
  script.addEventListener('load', onLateScript)
  return new Promise((resolve) => {
    script.addEventListener('load', () => resolve())
    script.addEventListener('error', () => resolve())
    setTimeout(resolve, timeout)
  })
}

let started = false
const listeners = new Set<() => void>()

/** Скрипт загрузился, когда приложение уже показано: подключаем то, что пропустили. */
function onLateScript(): void {
  if (!started) return
  initTelegram()
  listeners.forEach((l) => l())
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** Есть ли системная кнопка «Назад». Без скрипта Telegram её нет, и приложение рисует свою ссылку. */
export const useHasBackButton = () => useSyncExternalStore(subscribe, () => inTelegram() && !!webApp()?.BackButton)
export const useInitData = () => useSyncExternalStore(subscribe, getInitData)

type Theme = 'light' | 'dark'

function applyTheme(theme: Theme): void {
  document.documentElement.dataset.theme = theme
  const css = getComputedStyle(document.documentElement)
  const surface = css.getPropertyValue('--surface').trim()
  const bg = css.getPropertyValue('--bg').trim()
  const app = webApp()
  if (!app || !inTelegram() || !surface) return
  attempt(() => app.setHeaderColor?.(surface))
  attempt(() => app.setBackgroundColor?.(bg))
  attempt(() => app.setBottomBarColor?.(surface))
}

function themeOverride(): Theme | null {
  const param = new URLSearchParams(location.search).get('theme')
  if (param === 'light' || param === 'dark') return param
  return null
}

/**
 * На телефоне приложение занимает весь экран, без шапки Telegram: её кнопки остаются поверх,
 * место под них даёт --safe-top. На компьютере окно остаётся обычным.
 */
function requestFullscreen(app: WebApp): void {
  const mobile = app.platform === 'ios' || app.platform === 'android'
  if (!mobile || !app.isVersionAtLeast?.('8.0')) return
  attempt(() => app.requestFullscreen?.())
}

export function initTelegram(): void {
  started = true
  remember(webApp()?.initData ?? '')
  const app = webApp()
  if (app && inTelegram()) {
    attempt(() => app.ready?.())
    attempt(() => app.expand?.())
    attempt(() => app.disableVerticalSwipes?.())
    requestFullscreen(app)
    applyTheme(app.colorScheme ?? 'light')
    attempt(() => app.onEvent?.('themeChanged', () => applyTheme(app.colorScheme ?? 'light')))
    return
  }
  const override = themeOverride()
  const dark = window.matchMedia?.('(prefers-color-scheme: dark)')
  applyTheme(override ?? (dark?.matches ? 'dark' : 'light'))
  if (override) return
  dark?.addEventListener('change', (e) => {
    // Скрипт Telegram мог загрузиться позже: тогда тему задаёт он.
    if (!webApp() || !inTelegram()) applyTheme(e.matches ? 'dark' : 'light')
  })
}

/** Показывает системную кнопку «Назад»; возвращает функцию, которая её убирает. */
export function showBackButton(onBack: () => void): () => void {
  const button = inTelegram() ? webApp()?.BackButton : undefined
  if (!button) return () => {}
  attempt(() => {
    button.onClick(onBack)
    button.show()
  })
  return () =>
    attempt(() => {
      button.offClick(onBack)
      button.hide()
    })
}

export function haptic(): void {
  if (inTelegram()) attempt(() => webApp()?.HapticFeedback?.impactOccurred('light'))
}
