import '@testing-library/jest-dom/vitest'
import { cleanup, configure } from '@testing-library/react'
import { afterAll, afterEach, beforeAll, beforeEach, vi } from 'vitest'
import { flushSaves } from '../lib/autosave'
import { db } from '../mocks/db'
import { sent, server } from './server'

// Это предел ожидания, а не пауза: проверка проходит, как только условие выполнено.
configure({ asyncUtilTimeout: 5000 })

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))

beforeEach(() => {
  db.reset()
  sent.length = 0
  sessionStorage.clear()
  history.replaceState(null, '', '/')
})

afterEach(async () => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  // Автосохранение при размонтировании не должно попасть в данные следующего теста.
  server.resetHandlers()
  await flushSaves()
  cleanup()
})

afterAll(() => server.close())
