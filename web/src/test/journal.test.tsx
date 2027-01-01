import { screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { fromZoned } from '../lib/time'
import { db } from '../mocks/db'
import { openApp, region } from './app'

const at = (date: string, time: string) => fromZoned(date, time, 'Europe/Moscow')

const bars = async () =>
  within(await region('Время по тегам'))
    .getAllByRole('button')
    .map((b) => [b.querySelector('b')!.textContent, b.querySelector<HTMLElement>('.bar > span')!.style.width])

it('полосы тегов не меняются от фильтра, выбранный тег отмечен', async () => {
  const user = openApp('/journal')
  const before = await bars()
  expect(before.map(([name]) => name)).toEqual(['#работа', 'без тега', '#быт', '#учёба'])

  await user.click(await screen.findByRole('button', { name: /^#быт/ }))
  await waitFor(() => expect(screen.queryByRole('article', { name: 'Дорога' })).not.toBeInTheDocument())
  expect(await bars()).toEqual(before)
  const selected = screen.getByRole('button', { name: /^#быт/ })
  expect(selected).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByText('четверг, 31 декабря · 29м')).toBeVisible()

  await user.click(selected)
  expect(await screen.findByRole('article', { name: 'Дорога' })).toBeVisible()
})

it.each([
  ['2026-12-20', 'воскресенье, 20 декабря · 1ч 30м', 2],
  ['2026-12-21', 'понедельник, 21 декабря · 1ч', 1],
])('отрезок 23:00–01:00 даёт дню %s один час, и сумма сходится с заголовком', async (date, subtitle, count) => {
  const night = db.createActivity({ title: 'Ночная смена', state: 'finished' })
  db.addSegment(night.id, at('2026-12-20', '23:00'), at('2026-12-21', '01:00'))
  const day = db.createActivity({ title: 'Уборка', state: 'finished' })
  db.addSegment(day.id, at('2026-12-20', '12:00'), at('2026-12-20', '12:30'))

  openApp(`/journal?date=${date}`)
  const item = await screen.findByRole('article', { name: 'Ночная смена' })
  expect(within(item).getByRole('link')).toHaveTextContent('23:00–01:00 1ч')
  expect(item.querySelector('.journal-item-head')).toHaveTextContent(/^Ночная смена1ч$/)
  expect(screen.getAllByRole('article')).toHaveLength(count)
  expect(screen.getByText(subtitle)).toBeVisible()
})

it('идущее занятие через полночь прибавляет время только сегодняшнему дню', async () => {
  const report = db.activities.find((a) => a.title === 'Отчёт за квартал')!
  db.segments = db.segments.filter((s) => s.activity_id === report.id && s.end === null)
  db.segments[0]!.start = at('2026-12-30', '23:00')

  const user = openApp('/journal')
  expect(await screen.findByText('четверг, 31 декабря · 14ч 02м')).toBeVisible()
  expect(screen.getByRole('link', { name: /23:00–сейчас/ })).toHaveTextContent('14ч 02м')
  await user.click(screen.getByRole('button', { name: 'Предыдущий день' }))
  expect(await screen.findByText('среда, 30 декабря · 1ч')).toBeVisible()
  expect(screen.getByRole('link', { name: /23:00–сейчас/ })).toHaveTextContent('сейчас 1ч')
})
