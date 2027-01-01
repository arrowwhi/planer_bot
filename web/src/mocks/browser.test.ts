import { expect, it, vi } from 'vitest'
import { startMocks } from './browser'

vi.mock('msw/browser', () => ({
  setupWorker: () => ({ start: () => Promise.reject(new Error('регистрация запрещена')) }),
}))

it('если моки не запустились, объясняет это на странице', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const root = document.createElement('div')
  expect(await startMocks(root)).toBe(false)
  expect(root).toHaveTextContent('Моки не запустились')
  expect(root).toHaveTextContent('регистрация запрещена')
})
