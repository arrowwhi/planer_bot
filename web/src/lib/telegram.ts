// Минимальные типы используемой части Telegram.WebApp. Поля необязательны: версии клиентов бывают старые.
interface WebApp {
  initData?: string
  colorScheme?: 'light' | 'dark'
  ready?(): void
  expand?(): void
  disableVerticalSwipes?(): void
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

/** Старые клиенты бросают исключение на незнакомых методах — это не должно ломать приложение. */
function attempt(fn: () => void): void {
  try {
    fn()
  } catch {
    // Метод не поддерживается этой версией Telegram.
  }
}

export const getInitData = () => webApp()?.initData ?? ''
export const inTelegram = () => getInitData() !== ''

/** Ждёт загрузки скрипта Telegram, но не дольше `timeout`: без него приложение тоже открывается. */
export function waitForTelegram(timeout: number): Promise<void> {
  const script = document.querySelector<HTMLScriptElement>('#telegram-sdk')
  if (!script || window.Telegram || script.dataset.failed) return Promise.resolve()
  return new Promise((resolve) => {
    script.addEventListener('load', () => resolve())
    script.addEventListener('error', () => resolve())
    setTimeout(resolve, timeout)
  })
}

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

export function initTelegram(): void {
  const app = webApp()
  if (app && inTelegram()) {
    attempt(() => app.ready?.())
    attempt(() => app.expand?.())
    attempt(() => app.disableVerticalSwipes?.())
    applyTheme(app.colorScheme ?? 'light')
    attempt(() => app.onEvent?.('themeChanged', () => applyTheme(app.colorScheme ?? 'light')))
    return
  }
  const override = themeOverride()
  const dark = window.matchMedia?.('(prefers-color-scheme: dark)')
  applyTheme(override ?? (dark?.matches ? 'dark' : 'light'))
  if (!override) dark?.addEventListener('change', (e) => applyTheme(e.matches ? 'dark' : 'light'))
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
