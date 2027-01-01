import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { db } from '../mocks/db'
import { bannerCard, button, nowCard, openApp, region } from './app'
import { sentTo, server } from './server'

const activity = (title: string) => db.activities.findLast((a) => a.title === title)!
const lastSegment = (title: string) => db.segments.findLast((s) => s.activity_id === activity(title).id)!

describe('быстрый ввод', () => {
  it('показывает разбор до сохранения, а после Enter добавляет дело в список', async () => {
    const user = openApp()
    const input = await screen.findByLabelText('Новое дело')
    await user.type(input, 'Забрать посылку; сегодня 18:00 30м; дом')

    const parse = await screen.findByRole('status', { name: 'Разбор строки' })
    await waitFor(() => expect(parse).toHaveTextContent('18:00–18:30 · #дом'))
    expect(sentTo('POST', '/tasks/quick')).toHaveLength(0)

    await user.keyboard('{Enter}')
    const list = await region('По времени')
    expect(await within(list).findByRole('link', { name: 'Забрать посылку' })).toBeVisible()
    expect(input).toHaveValue('')
  })

  it('объясняет ошибку и не создаёт дело', async () => {
    const user = openApp()
    const input = await screen.findByLabelText('Новое дело')
    await user.type(input, 'Дело; завтра в три')
    const parse = await screen.findByRole('status', { name: 'Разбор строки' })
    await waitFor(() => expect(parse).toHaveTextContent('Не понял дату «завтра в три»'))

    const before = db.tasks.length
    await user.keyboard('{Enter}')
    expect(sentTo('POST', '/tasks/quick')).toHaveLength(0)
    expect(db.tasks).toHaveLength(before)
    expect(input).toHaveValue('Дело; завтра в три')
  })

  it('показывает ошибку сервера, если Enter нажат раньше разбора', async () => {
    const user = openApp()
    const before = db.tasks.length
    await user.type(await screen.findByLabelText('Новое дело'), 'Дело; завтра в три{Enter}')
    expect(await screen.findByRole('status', { name: 'Разбор строки' })).toHaveTextContent('Не понял дату')
    expect(db.tasks).toHaveLength(before)
  })
})

describe('занятия', () => {
  it('новое занятие с экрана «Начать занятие» ставит текущее на паузу', async () => {
    const user = openApp()
    await user.click(await screen.findByRole('link', { name: 'Начать другое занятие' }))
    expect(await screen.findByText('«Отчёт за квартал» встанет на паузу сам')).toBeVisible()
    await user.click(await button('Купить подарки'))

    await nowCard('Купить подарки')
    await bannerCard('Отчёт за квартал')
    expect(activity('Отчёт за квартал').state).toBe('paused')
    expect(activity('Купить подарки').state).toBe('running')
  })

  it('Enter без совпадений создаёт новое занятие', async () => {
    const user = openApp('/start')
    await user.type(await screen.findByLabelText('Найти или вписать новое'), 'Полить цветы{Enter}')
    await nowCard('Полить цветы')
    expect(activity('Полить цветы').state).toBe('running')
  })

  it('занятие из «Раньше» начинается с прежними тегами, а новое — без тегов', async () => {
    const user = openApp('/start')
    await user.type(await screen.findByLabelText('Найти или вписать новое'), 'Презент')
    const past = within(await region('Раньше'))
    await user.click(await past.findByRole('button', { name: 'Презентация' }))
    await nowCard('Презентация')
    expect(activity('Презентация').tags).toEqual(['работа'])

    await user.click(await screen.findByRole('link', { name: 'Начать другое занятие' }))
    await user.type(await screen.findByLabelText('Найти или вписать новое'), 'Полить цветы{Enter}')
    await nowCard('Полить цветы')
    expect(activity('Полить цветы').tags).toEqual([])
  })

  it('комментарий на плашке паузы сохраняется в отрезке', async () => {
    const user = openApp()
    await user.click((await nowCard('Отчёт за квартал')).getByRole('button', { name: 'Пауза' }))
    const banner = await bannerCard('Отчёт за квартал')
    expect(banner.getByRole('heading')).toHaveTextContent('На паузе')

    await user.type(banner.getByLabelText('Комментарий к подходу'), 'осталась таблица')
    await waitFor(() => expect(lastSegment('Отчёт за квартал').comment).toBe('осталась таблица'))
    expect(lastSegment('Отчёт за квартал').end).not.toBeNull()
  })

  it('завершение можно отменить', async () => {
    const user = openApp()
    await user.click((await nowCard('Отчёт за квартал')).getByRole('button', { name: 'Завершить' }))
    const banner = await bannerCard('Отчёт за квартал')
    expect(banner.getByRole('heading')).toHaveTextContent('Занятие завершено')
    expect(activity('Отчёт за квартал').state).toBe('finished')

    await user.click(banner.getByRole('button', { name: 'Отменить завершение' }))
    await waitFor(() => expect(activity('Отчёт за квартал').state).toBe('paused'))
    await user.click(await button('Продолжить'))
    await nowCard('Отчёт за квартал')
  })

  it('таймер считает от начала отрезка по часам сервера, а не по числу тиков', async () => {
    openApp()
    const timer = await screen.findByRole('timer', { name: 'Время подхода' })
    expect(timer).toHaveTextContent(/^00:42:\d\d$/)

    const realNow = Date.now
    vi.spyOn(Date, 'now').mockImplementation(() => realNow() + 3600_000)
    fireEvent(document, new Event('visibilitychange'))
    await waitFor(() => expect(timer).toHaveTextContent(/^01:42:\d\d$/))
  })
})

describe('список дня', () => {
  it('повторная галочка регулярного дела добавляет второй подход, «Отменить» убирает его', async () => {
    const user = openApp()
    const list = within(await region('Регулярные'))
    expect(await list.findByText('сегодня 1 подход · 25м')).toBeVisible()

    await user.click(await button('Отметить подход: Английский'))
    expect(await list.findByText('сегодня 2 подхода · 25м')).toBeVisible()
    expect(await screen.findByText('Второй подход «Английский» отмечен')).toBeVisible()

    await user.click(await button('Отменить'))
    expect(await list.findByText('сегодня 1 подход · 25м')).toBeVisible()
    expect(screen.queryByText('Подход отмечен')).not.toBeInTheDocument()
  })

  it('подход, отмеченный на другом дне, отменяется там же и не всплывает на «Сегодня»', async () => {
    const user = openApp('/?date=2026-12-29')
    await user.click(await button('Отметить подход: Зарядка'))
    const banner = await bannerCard('Зарядка')
    expect(await banner.findByText('1 подход')).toBeVisible()
    expect(db.checks.at(-1)!.date).toBe('2026-12-29')
    const count = db.checks.length

    await user.click(await button('Вернуться к сегодня'))
    await screen.findByRole('heading', { name: 'Сегодня' })
    await region('Регулярные')
    expect(screen.queryByText('Подход отмечен')).not.toBeInTheDocument()

    await user.click(await button('Предыдущий день'))
    await user.click(await button('Предыдущий день'))
    await user.click((await bannerCard('Зарядка')).getByRole('button', { name: 'Отменить отметку' }))
    await waitFor(() => expect(db.checks).toHaveLength(count - 1))
    await waitFor(() => expect(screen.queryByText('Подход отмечен')).not.toBeInTheDocument())
  })

  it('сбой обновления после галочки не выглядит как сбой отметки', async () => {
    const user = openApp()
    const check = await button('Отметить подход: Зарядка')
    server.use(http.get('*/api/v1/days/:date', () => HttpResponse.error()))
    await user.click(check)
    expect(await screen.findByText('Подход «Зарядка» отмечен')).toBeVisible()
    expect(screen.queryByText(/Попробуй ещё раз/)).not.toBeInTheDocument()
    expect(sentTo('POST', /entries$/)).toHaveLength(1)
    await user.click(await button('Отменить'))
    await waitFor(() => expect(sentTo('DELETE', /entries/)).toHaveLength(1))
  })

  it('нажатие на тег фильтрует список, крестик снимает фильтр', async () => {
    const user = openApp()
    const tasks = within(await region('На сегодня'))
    await user.click(tasks.getByRole('button', { name: 'Показать только #дом' }))

    await waitFor(() => expect(screen.queryByText('Оплатить интернет')).not.toBeInTheDocument())
    expect(screen.getByRole('link', { name: 'Купить подарки' })).toBeVisible()
    expect(screen.getByText(/показано 1 из \d+/)).toBeVisible()

    await user.click(await button('Убрать фильтр #дом'))
    expect(await screen.findByRole('link', { name: 'Оплатить интернет' })).toBeVisible()
  })

  it('отметку о выполнении дела можно отменить', async () => {
    const user = openApp()
    await user.click(await button('Выполнено: Купить подарки'))
    expect(await button('Снять отметку: Купить подарки')).toBeVisible()
    await user.click(await button('Отменить'))
    expect(await button('Выполнено: Купить подарки')).toBeVisible()
  })

  it('стрелка открывает другой день', async () => {
    const user = openApp()
    await user.click(await button('Предыдущий день'))
    expect(await screen.findByRole('heading', { name: 'Вчера' })).toBeVisible()
    await user.click(await button('Вернуться к сегодня'))
    expect(await screen.findByRole('heading', { name: 'Сегодня' })).toBeVisible()
  })
})

it('без доступа просит открыть приложение из Telegram', async () => {
  server.use(
    http.get('*/api/v1/me', () =>
      HttpResponse.json({ error: { code: 'unauthorized', message: 'Нет доступа' } }, { status: 401 }),
    ),
  )
  openApp()
  expect(await screen.findByRole('heading', { name: 'Нет доступа' })).toBeVisible()
})
