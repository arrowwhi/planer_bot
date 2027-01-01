import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { server } from './server'

const INIT_DATA = 'user=%7B%22id%22%3A1%7D&auth_date=1&hash=test'

/** Запускает приложение заново, как при открытии страницы: данные запуска читаются при загрузке модулей. */
async function launch(hash: string) {
  history.replaceState(null, '', `/${hash}`)
  vi.resetModules()
  const { App } = await import('../app/App')
  const telegram = await import('../lib/telegram')
  return { telegram, show: () => render(<App />) }
}

const seen: (string | null)[] = []

beforeEach(() => {
  seen.length = 0
  server.use(
    http.all('*/api/v1/*', ({ request }) => {
      const auth = request.headers.get('Authorization')
      seen.push(auth)
      if (auth === `tma ${INIT_DATA}`) return undefined
      return HttpResponse.json({ error: { code: 'unauthorized', message: 'Нет доступа' } }, { status: 401 })
    }),
  )
})

afterEach(() => {
  delete window.Telegram
  document.querySelector('#telegram-sdk')?.remove()
})

it('без скрипта Telegram берёт данные для входа из адреса', async () => {
  const { show } = await launch(`#tgWebAppData=${encodeURIComponent(INIT_DATA)}&tgWebAppVersion=8.0`)
  show()
  expect(await screen.findByRole('heading', { name: 'Сегодня' })).toBeVisible()
  // После перехода хэша в адресе уже нет, но вход работает, и «Назад» рисует само приложение.
  await userEvent.click(await screen.findByRole('link', { name: 'Начать другое занятие' }))
  expect(await screen.findByRole('button', { name: '‹ Назад' })).toBeVisible()
  expect(location.hash).toBe('')
  expect(new Set(seen)).toEqual(new Set([`tma ${INIT_DATA}`]))
})

it('после перезагрузки страницы без хэша и скрипта вход сохраняется', async () => {
  await launch(`#tgWebAppData=${encodeURIComponent(INIT_DATA)}`)
  const { show } = await launch('')
  show()
  expect(await screen.findByRole('heading', { name: 'Сегодня' })).toBeVisible()
})

it('свежие данные из адреса и скрипта важнее сохранённых и заменяют их', async () => {
  await launch('#tgWebAppData=old')
  const fromHash = await launch('#tgWebAppData=fresh')
  expect(fromHash.telegram.getInitData()).toBe('fresh')

  window.Telegram = { WebApp: { initData: 'newest' } }
  fromHash.telegram.initTelegram()
  expect(fromHash.telegram.getInitData()).toBe('newest')
  delete window.Telegram
  expect((await launch('')).telegram.getInitData()).toBe('newest')
})

it('подхватывает скрипт Telegram, который загрузился после отказа', async () => {
  const script = document.createElement('script')
  script.id = 'telegram-sdk'
  script.type = 'text/plain'
  document.head.append(script)
  const { telegram, show } = await launch('')
  await telegram.waitForTelegram(0)
  telegram.initTelegram()
  show()
  await screen.findByRole('heading', { name: 'Нет доступа' })

  window.Telegram = { WebApp: { initData: INIT_DATA } }
  act(() => void script.dispatchEvent(new Event('load')))
  expect(await screen.findByRole('heading', { name: 'Сегодня' })).toBeVisible()
})

it('на экране отказа можно повторить вход', async () => {
  const { show } = await launch('')
  show()
  await screen.findByRole('heading', { name: 'Нет доступа' })
  server.resetHandlers()
  await userEvent.click(screen.getByRole('button', { name: 'Повторить' }))
  await waitFor(() => expect(screen.queryByText('Нет доступа')).not.toBeInTheDocument())
  expect(await screen.findByRole('heading', { name: 'Сегодня' })).toBeVisible()
})
