import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { expect, it } from 'vitest'
import { db } from '../mocks/db'
import { button, nowCard, openApp } from './app'
import { sent, sentTo, server } from './server'

const MISSING = '00000000-0000-4000-8000-999999999999'
const today = () => screen.findByRole('heading', { name: 'Сегодня' })
const activity = (title: string) => db.activities.find((a) => a.title === title)!
const params = () => new URLSearchParams(location.search)

const expectCleanHome = async () => {
  expect(await today()).toBeVisible()
  expect(location.pathname).toBe('/')
  expect(params().has('task') || params().has('activity')).toBe(false)
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(document.querySelector('.toast')).toBeNull()
}

it('?task открывает карточку дела, «Назад» ведёт на «Сегодня»', async () => {
  const { id } = db.tasks.find((t) => t.title === 'Купить подарки')!
  const user = openApp(`/?theme=dark&task=${id}#tgWebAppVersion=8.0`)
  expect(await screen.findByLabelText('Название')).toHaveValue('Купить подарки')
  expect(location.pathname).toBe(`/task/${id}`)

  await user.click(await button('‹ Назад'))
  await expectCleanHome()
  expect(params().get('theme')).toBe('dark')
  expect(location.hash).toBe('#tgWebAppVersion=8.0')

  // Возврат на главный экран не открывает карточку снова.
  await user.click(await screen.findByRole('link', { name: 'Копилка' }))
  await user.click(await screen.findByRole('link', { name: 'Сегодня' }))
  await expectCleanHome()
})

it.each([`task=${MISSING}`, `activity=${MISSING}`])('если запись не найдена (%s), открывает «Сегодня»', async (query) => {
  openApp(`/?${query}`)
  await expectCleanHome()
  expect(sentTo('GET', new RegExp(MISSING))).toHaveLength(1)
})

it.each(['task=../me', 'activity=1', 'task='])('неверный id (%s) не отправляет на сервер', async (query) => {
  openApp(`/?${query}`)
  await expectCleanHome()
  expect(sent.filter((r) => /^\/(tasks|activities)\//.test(r.path))).toHaveLength(0)
})

it('?activity с идущим занятием открывает правку идущего отрезка, «Назад» ведёт на «Сегодня»', async () => {
  const { id } = activity('Отчёт за квартал')
  const running = db.segments.find((s) => s.end === null)!
  const user = openApp(`/?activity=${id}&date=2026-12-29`)
  expect(await screen.findByText('Отчёт за квартал · идёт сейчас')).toBeVisible()
  expect(location.pathname).toBe(`/segment/${id}/${running.id}`)
  expect(await button('15 мин назад')).toBeVisible()

  await user.click(await button('‹ Назад'))
  await expectCleanHome()
  await nowCard('Отчёт за квартал')
})

it('?task при сбое связи открывает карточку с ошибкой и «Повторить»', async () => {
  const { id } = db.tasks.find((t) => t.title === 'Купить подарки')!
  server.use(http.get('*/api/v1/tasks/:id', () => HttpResponse.json({}, { status: 503 })))
  const user = openApp(`/?task=${id}`)
  const retry = await button('Повторить')
  expect(location.pathname).toBe(`/task/${id}`)
  server.resetHandlers()
  await user.click(retry)
  expect(await screen.findByLabelText('Название')).toHaveValue('Купить подарки')
})

it('?activity при сбое связи повторяет запрос и сообщает об ошибке на «Сегодня»', async () => {
  const { id } = activity('Магазин')
  server.use(http.get('*/api/v1/activities/:id', () => HttpResponse.error()))
  openApp(`/?activity=${id}`)
  expect(await screen.findByText(/Не получилось открыть занятие/)).toBeVisible()
  expect(await today()).toBeVisible()
  expect(sentTo('GET', `/activities/${id}`)).toHaveLength(3)
})

it('?activity с занятием на паузе открывает «Сегодня»', async () => {
  openApp(`/?activity=${activity('Разбор почты').id}`)
  await expectCleanHome()
  expect(await screen.findByRole('link', { name: 'Разбор почты' })).toBeVisible()
})

it('?activity с завершённым занятием открывает журнал за день его последнего отрезка', async () => {
  openApp(`/?activity=${activity('Магазин').id}`)
  expect(await screen.findByRole('article', { name: 'Магазин' })).toBeVisible()
  await waitFor(() => expect(location.pathname).toBe('/journal'))
  expect(Object.fromEntries(params())).toEqual({ view: 'day', date: '2026-12-29' })
})

it('?activity без отрезков открывает «Сегодня»', async () => {
  const empty = db.createActivity({ title: 'Пустое', state: 'finished' })
  openApp(`/?activity=${empty.id}`)
  await expectCleanHome()
})
