import '@fontsource-variable/inter'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app/App'
import { initTelegram, waitForTelegram } from './lib/telegram'
import { initViewport } from './lib/viewport'
import './styles.css'

const TELEGRAM_TIMEOUT = 3000

async function main() {
  if (import.meta.env.MODE === 'mock') {
    const { startMocks } = await import('./mocks/browser')
    await startMocks()
  }
  await waitForTelegram(TELEGRAM_TIMEOUT)
  initTelegram()
  initViewport()
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
}

void main()
