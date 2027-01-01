import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { flushSaves } from '../lib/autosave'
import { dateIn, timeIn } from '../lib/time'
import { db } from '../mocks/db'
import { button, openApp, region } from './app'
import { sentTo, server } from './server'

const TZ = 'Europe/Moscow'
const task = (title: string) => db.tasks.find((t) => t.title === title)!
const activity = (title: string) => db.activities.findLast((a) => a.title === title)!
const segmentOf = (title: string) => db.segments.findLast((s) => s.activity_id === activity(title).id)!
const openSegment = (title: string) => openApp(`/segment/${activity(title).id}/${segmentOf(title).id}`)

describe('отрезок', () => {
  it('при пересечении спрашивает и повторяет запрос с укорачиванием', async () => {
    const user = openSegment('Дорога')
    fireEvent.change(await screen.findByLabelText('Конец'), { target: { value: '2026-12-31T12:30' } })

    const dialog = await screen.findByRole('dialog', { name: 'Отрезок пересекается с другими' })
    expect(dialog).toHaveTextContent('«Обед» 12:20–12:49 будет укорочен до 12:30–12:49')
    expect(timeIn(segmentOf('Дорога').end!, TZ)).toBe('11:35')

    await user.click(within(dialog).getByRole('button', { name: 'Укоротить и сохранить' }))
    expect(await screen.findByText('сегодня, 12:30')).toBeVisible()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(timeIn(segmentOf('Обед').start, TZ)).toBe('12:30')
    expect(sentTo('PATCH', /^\/segments\//).map((r) => r.query)).toEqual(['?on_overlap=reject', '?on_overlap=trim'])
  })

  it('предупреждает, что накрытый отрезок будет удалён вместе с комментарием', async () => {
    segmentOf('Обед').comment = 'суп'
    const user = openSegment('Дорога')
    fireEvent.change(await screen.findByLabelText('Конец'), { target: { value: '2026-12-31T13:00' } })
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('«Обед» 12:20–12:49 будет удалён вместе с комментарием')
    await user.click(within(dialog).getByRole('button', { name: 'Сохранить и изменить эти отрезки' }))
    await waitFor(() => expect(segmentOf('Обед')).toBeUndefined())
  })

  it('предупреждает о делении идущего отрезка и делит его', async () => {
    const { id } = activity('Отчёт за квартал')
    const user = openApp('/segment/new')
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Занятие' }), activity('Обед').id)
    fireEvent.change(screen.getByLabelText('Начало'), { target: { value: '2026-12-31T13:30' } })
    fireEvent.change(screen.getByLabelText('Конец'), { target: { value: '2026-12-31T13:40' } })
    await screen.findByText('сегодня, 13:30')
    await screen.findByText('сегодня, 13:40')
    await user.click(await button('Добавить'))

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent(
      '«Отчёт за квартал» 13:20–сейчас будет разделён на 13:20–13:30 и 13:40–сейчас',
    )
    await user.click(within(dialog).getByRole('button', { name: 'Сохранить и изменить эти отрезки' }))
    await waitFor(() => {
      const parts = db.segments.filter((s) => s.activity_id === id).slice(-2)
      expect(parts.map((s) => [timeIn(s.start, TZ), s.end && timeIn(s.end, TZ)])).toEqual([
        ['13:20', '13:30'],
        ['13:40', null],
      ])
    })
    expect(activity('Отчёт за квартал').state).toBe('running')
  })

  it('отказ в диалоге оставляет всё как было', async () => {
    const user = openSegment('Дорога')
    fireEvent.change(await screen.findByLabelText('Конец'), { target: { value: '2026-12-31T12:30' } })
    await user.click(await button('Отмена'))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(await screen.findByText('сегодня, 11:35')).toBeVisible()
    expect(timeIn(segmentOf('Обед').start, TZ)).toBe('12:20')
  })

  it('«15 мин назад» останавливает идущий таймер', async () => {
    const user = openSegment('Отчёт за квартал')
    await user.click(await button('15 мин назад'))
    await waitFor(() => expect(activity('Отчёт за квартал').state).toBe('paused'))
    expect(timeIn(segmentOf('Отчёт за квартал').end!, TZ)).toBe('13:47')
  })

  it('удалённый отрезок можно вернуть', async () => {
    const user = openSegment('Дорога')
    const { id, start, end } = segmentOf('Дорога')
    await user.click(await button('Удалить отрезок'))
    await screen.findByText('Отрезок удалён')
    await screen.findByRole('heading', { name: 'Сегодня' })
    expect(db.segments.some((s) => s.id === id)).toBe(false)
    await user.click(await button('Отменить'))
    await waitFor(() => expect(db.segments.some((s) => s.start === start && s.end === end)).toBe(true))
  })

  it('новый отрезок добавляется к прошлому занятию', async () => {
    const user = openApp('/segment/new')
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Занятие' }), activity('Обед').id)
    fireEvent.change(screen.getByLabelText('Начало'), { target: { value: '2026-12-31T12:50' } })
    fireEvent.change(screen.getByLabelText('Конец'), { target: { value: '2026-12-31T13:10' } })
    await screen.findByText('сегодня, 12:50')
    await screen.findByText('сегодня, 13:10')
    await user.type(screen.getByRole('textbox', { name: 'Комментарий' }), 'кофе')
    await user.click(await button('Добавить'))
    await waitFor(() => expect(segmentOf('Обед').comment).toBe('кофе'))
    expect(timeIn(segmentOf('Обед').start, TZ)).toBe('12:50')
  })
})

describe('карточка дела', () => {
  it('без времени напоминание недоступно', async () => {
    openApp(`/task/${task('Купить подарки').id}`)
    const remind = await screen.findByRole('group', { name: 'Напомнить заранее' })
    expect(remind).toHaveAttribute('aria-disabled', 'true')
    within(remind).getAllByRole('button').forEach((b) => expect(b).toBeDisabled())
    expect(screen.getByText(/Напоминать не от чего/)).toBeVisible()
  })

  it('после выбора времени напоминание включается', async () => {
    const user = openApp(`/task/${task('Купить подарки').id}`)
    fireEvent.change(await screen.findByLabelText('Время'), { target: { value: '18:00' } })
    const choice = await button('30 мин')
    await waitFor(() => expect(choice).toBeEnabled())
    await user.click(choice)
    await waitFor(() => expect(choice).toHaveAttribute('aria-pressed', 'true'))
    expect(task('Купить подарки')).toMatchObject({ time: '18:00', remind_mode: 'custom', remind_minutes: 30 })
  })

  it('название и теги сохраняются сами', async () => {
    const user = openApp(`/task/${task('Купить подарки').id}`)
    const title = await screen.findByLabelText('Название')
    await user.clear(title)
    await user.type(title, 'Купить ёлку')
    await user.type(screen.getByRole('textbox', { name: 'Теги' }), ' праздник')
    await waitFor(() => expect(task('Купить ёлку')?.tags).toEqual(['дом', 'праздник']))
  })

  it('перенос на завтра убирает дело из сегодняшнего дня', async () => {
    const user = openApp(`/task/${task('Купить подарки').id}`)
    await user.click(await button('Завтра'))
    expect(await screen.findByText('завтра, 1 января')).toBeVisible()
    expect(task('Купить подарки').date).toBe('2027-01-01')
  })

  it('без даты время и длительность недоступны', async () => {
    openApp(`/task/${task('Починить велосипед').id}`)
    for (const name of ['Время', 'Длительность']) {
      const row = await screen.findByRole('group', { name })
      expect(row).toHaveAttribute('aria-disabled', 'true')
      expect(row).toHaveTextContent('сначала назначь день')
      expect(row.querySelector('input, select, button')).toBeNull()
    }
  })

  it('перенос в копилку сбрасывает время одним запросом, «Отменить» возвращает всё', async () => {
    const bodies: unknown[] = []
    server.use(
      http.patch('*/api/v1/tasks/:id', async ({ request }) => {
        bodies.push(await request.clone().json())
      }),
    )
    const user = openApp(`/task/${task('Стоматолог').id}`)
    await user.click(await button('В копилку'))
    await screen.findByText('Перенесено в копилку')
    expect(bodies).toEqual([{ date: null, time: null, duration_minutes: null }])
    expect(task('Стоматолог')).toMatchObject({ date: null, time: null, duration_minutes: null })

    await user.click(await button('Отменить'))
    await waitFor(() =>
      expect(task('Стоматолог')).toMatchObject({ date: '2026-12-31', time: '15:00', duration_minutes: 60 }),
    )
  })

  it('мок не принимает время и длительность без даты', () => {
    const { id } = task('Починить велосипед')
    expect(() => db.patchTask(id, { time: '10:00' })).toThrow('Сначала назначь делу день')
    expect(() => db.patchTask(id, { duration_minutes: 30 })).toThrow('Сначала назначь делу день')
    expect(() => db.patchTask(task('Стоматолог').id, { date: null })).toThrow('Сначала назначь делу день')
  })

  it('удалённое дело можно вернуть', async () => {
    const user = openApp(`/task/${task('Купить подарки').id}`)
    await user.click(await button('Удалить дело'))
    await screen.findByText('Дело удалено')
    await screen.findByRole('heading', { name: 'Сегодня' })
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Купить подарки' })).not.toBeInTheDocument())
    await user.click(await button('Отменить'))
    expect(await screen.findByRole('link', { name: 'Купить подарки' })).toBeVisible()
  })
})

describe('остальные экраны', () => {
  it('регулярное дело создаётся вводом названия, поля появляются следом', async () => {
    const user = openApp('/recurring/new')
    const title = await screen.findByLabelText('Название')
    await user.type(title, 'Растяжка')
    await user.click(await button('пн'))
    await waitFor(() => expect(db.recurring.filter((r) => r.title === 'Растяжка')).toMatchObject([{ weekdays: [1] }]))
    expect(title).toBeInTheDocument()
    expect(sentTo('POST', '/recurring')).toHaveLength(1)
  })

  it('дело из копилки переносится на сегодня и обратно', async () => {
    const user = openApp('/backlog')
    const row = (await screen.findByRole('link', { name: 'Починить велосипед' })).closest<HTMLElement>('.row')!
    await user.click(within(row).getByRole('button', { name: 'Сегодня' }))
    await waitFor(() => expect(task('Починить велосипед').date).toBe(dateIn(db.now(), TZ)))
    await user.click(await button('Отменить'))
    await waitFor(() => expect(task('Починить велосипед').date).toBeNull())
  })

  it('сбой создания регулярного дела повторяет только кнопка', async () => {
    server.use(http.post('*/api/v1/recurring', () => HttpResponse.error()))
    const user = openApp('/recurring/new')
    await user.type(await screen.findByLabelText('Название'), 'Растяжка')
    expect(await screen.findByRole('alert')).toHaveTextContent('Дело не создано')

    fireEvent(window, new Event('online'))
    fireEvent(document, new Event('visibilitychange'))
    await user.type(screen.getByLabelText('Название'), ' утром')
    await user.tab()
    await act(() => flushSaves())
    expect(sentTo('POST', '/recurring')).toHaveLength(1)

    server.resetHandlers()
    await user.click(await button('Создать ещё раз'))
    await region('Дни недели')
    expect(db.recurring.filter((r) => r.title.startsWith('Растяжка'))).toMatchObject([{ title: 'Растяжка утром' }])
    expect(sentTo('POST', '/recurring')).toHaveLength(2)
  })

  it('повторное «+ Добавить» во время создания открывает пустое поле и не создаёт второе дело', async () => {
    let release = () => {}
    const gate = new Promise<void>((resolve) => (release = resolve))
    server.use(
      http.post('*/api/v1/recurring', async () => {
        await gate
      }),
    )
    const user = openApp()
    const add = async () => user.click(await screen.findByRole('link', { name: '+ Добавить' }))
    await add()
    await user.type(await screen.findByLabelText('Название'), 'Растяжка')
    await user.click(await button('‹ Назад'))
    await add()
    expect(await screen.findByLabelText('Название')).toHaveValue('')
    release()
    await waitFor(() => expect(db.recurring.some((r) => r.title === 'Растяжка')).toBe(true))
    await user.click(await button('‹ Назад'))
    expect(await screen.findByRole('link', { name: 'Растяжка' })).toBeVisible()
    await act(() => flushSaves())
    expect(sentTo('POST', '/recurring')).toHaveLength(1)
  })

  it('отмена галочки возвращает дело в копилку', async () => {
    const user = openApp('/backlog')
    await user.click(await button('Выполнено: Починить велосипед'))
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Починить велосипед' })).not.toBeInTheDocument())
    await user.click(await button('Отменить'))
    expect(await screen.findByRole('link', { name: 'Починить велосипед' })).toBeVisible()
    expect(task('Починить велосипед').date).toBeNull()
  })

  it('журнал фильтруется по тегу и переключается на неделю', async () => {
    const user = openApp('/journal')
    const list = within(await region('Занятия'))
    expect(await list.findByText('Обед')).toBeVisible()
    await user.click(within(await region('Время по тегам')).getByRole('button', { name: /#работа/ }))
    await waitFor(() => expect(screen.queryByText('Обед')).not.toBeInTheDocument())
    expect(screen.getByText('Отчёт за квартал')).toBeVisible()

    await user.click(await button('Неделя'))
    expect(await screen.findByText(/28 декабря – 3 января/)).toBeVisible()
  })

  it('настройки сохраняются сразу', async () => {
    const user = openApp('/settings')
    const evening = await screen.findByRole('switch', { name: 'Вечерний итог' })
    await user.click(evening)
    await waitFor(() => expect(evening).toHaveAttribute('aria-checked', 'false'))
    await user.selectOptions(screen.getByLabelText('Забытый таймер'), '5')
    await waitFor(() => expect(db.settings.timer_reminder_hours).toBe(5))
    expect(db.settings.evening_summary).toEqual({ enabled: false, time: '21:30' })
  })
})
