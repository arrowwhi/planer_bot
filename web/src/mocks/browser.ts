import { setupWorker } from 'msw/browser'
import { handlers } from './handlers'

/** Запускает моки. Если не вышло, объясняет это на странице и возвращает false. */
export async function startMocks(root: HTMLElement): Promise<boolean> {
  try {
    await setupWorker(...handlers).start({ quiet: true, onUnhandledFrame: 'bypass' })
    return true
  } catch (error) {
    console.error(error)
    const note = document.createElement('div')
    note.className = 'full-note'
    note.setAttribute('role', 'alert')
    const title = document.createElement('h1')
    title.textContent = 'Моки не запустились'
    const text = document.createElement('p')
    text.textContent =
      'Браузер не зарегистрировал service worker. Открой страницу по адресу localhost в обычном окне и обнови её. ' +
      `Ошибка: ${error instanceof Error ? error.message : String(error)}`
    note.append(title, text)
    root.replaceChildren(note)
    return false
  }
}
