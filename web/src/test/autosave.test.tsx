import { act, screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { db } from '../mocks/db'
import { bannerCard, button, nowCard, openApp } from './app'
import { sentTo, server } from './server'

const REPORT = 'Отчёт за квартал'
const activity = (title: string) => db.activities.findLast((a) => a.title === title)!
const segmentOf = (title: string) => db.segments.findLast((s) => s.activity_id === activity(title).id)!
const segmentPath = (title: string) => `/segment/${activity(title).id}/${segmentOf(title).id}`
const task = (title: string) => db.tasks.find((t) => t.title === title)
const tab = (name: string) => screen.findByRole('link', { name })
const bannerField = async () => (await bannerCard(REPORT)).getByLabelText('Комментарий к подходу')
const pause = async (user: ReturnType<typeof openApp>) =>
  user.click((await nowCard(REPORT)).getByRole('button', { name: 'Пауза' }))

/** Сеть пропадает для запросов PATCH; возвращает функцию, которая её чинит. */
function breakPatch(path: string) {
  server.use(http.patch(`*/api/v1${path}`, () => HttpResponse.error()))
  return () => server.resetHandlers()
}

describe('сохранённый комментарий', () => {
  it('остаётся в плашке паузы после ухода на другую вкладку', async () => {
    const user = openApp()
    await pause(user)
    await user.type(await bannerField(), 'осталась таблица')
    await waitFor(() => expect(segmentOf(REPORT).comment).toBe('осталась таблица'))

    await user.click(await tab('Копилка'))
    await screen.findByRole('heading', { name: 'Копилка' })
    await user.click(await tab('Сегодня'))
    expect(await bannerField()).toHaveValue('осталась таблица')
  })

  it('виден сразу, даже если вернуться раньше ответа сервера', async () => {
    const user = openApp()
    await pause(user)
    await user.type(await bannerField(), 'осталась таблица')
    await user.click(await tab('Копилка'))
    await user.click(await tab('Сегодня'))
    expect(await bannerField()).toHaveValue('осталась таблица')
    await waitFor(() => expect(segmentOf(REPORT).comment).toBe('осталась таблица'))
  })

  it('остаётся в плашке отмеченного подхода', async () => {
    const user = openApp()
    await user.click(await button('Отметить подход: Зарядка'))
    const field = async () => (await bannerCard('Зарядка')).getByLabelText('Комментарий к подходу')
    await user.type(await field(), 'десять минут')
    await waitFor(() => expect(db.checks.at(-1)!.comment).toBe('десять минут'))
    await user.click(await tab('Копилка'))
    await user.click(await tab('Сегодня'))
    expect(await field()).toHaveValue('десять минут')
  })

  it('виден при повторном открытии отрезка после ухода назад без потери фокуса', async () => {
    const user = openApp()
    await user.click(await tab('Журнал'))
    const open = async () =>
      user.click(await within(await screen.findByRole('article', { name: 'Дорога' })).findByRole('link'))
    await open()
    await user.type(await screen.findByRole('textbox', { name: 'Комментарий' }), 'пробка')
    act(() => history.back())
    await screen.findByRole('heading', { name: 'Журнал' })
    await waitFor(() => expect(segmentOf('Дорога').comment).toBe('пробка'))

    await open()
    expect(await screen.findByRole('textbox', { name: 'Комментарий' })).toHaveValue('пробка')
  })

  it('введённый в плашке виден на экране отрезка, который уже открывали', async () => {
    const path = segmentPath(REPORT)
    const user = openApp(path)
    expect(await screen.findByRole('textbox', { name: 'Комментарий' })).toHaveValue('')
    await user.click(await button('‹ Назад'))
    await pause(user)
    await user.type(await bannerField(), 'осталась таблица')
    await waitFor(() => expect(segmentOf(REPORT).comment).toBe('осталась таблица'))

    await user.click(await tab('Журнал'))
    const report = within(await screen.findByRole('article', { name: REPORT }))
    await user.click(report.getAllByRole('link').find((a) => a.getAttribute('href') === path)!)
    const field = await screen.findByRole('textbox', { name: 'Комментарий' })
    await waitFor(() => expect(field).toHaveValue('осталась таблица'))
  })
})

describe('сбой сохранения', () => {
  it('оставляет текст в поле, сообщает о нём и сохраняет при повторе', async () => {
    const fix = breakPatch('/segments/:id')
    const user = openApp(segmentPath('Дорога'))
    const field = await screen.findByRole('textbox', { name: 'Комментарий' })
    await user.type(field, 'пробка')
    expect(await screen.findByRole('alert')).toHaveTextContent('Не сохранено')
    expect(field).toHaveValue('пробка')

    fix()
    await user.click(await button('Сохранить'))
    await waitFor(() => expect(segmentOf('Дорога').comment).toBe('пробка'))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })

  it('останавливает действие, которое зависит от текста', async () => {
    const fix = breakPatch('/segments/:id')
    const user = openApp(segmentPath('Дорога'))
    await user.type(await screen.findByRole('textbox', { name: 'Комментарий' }), 'пробка')
    await user.click(await button('Удалить отрезок'))
    expect(await screen.findByText(/Действие не выполнено/)).toBeVisible()
    expect(sentTo('DELETE', /^\/segments\//)).toHaveLength(0)

    fix()
    await user.click(await button('Удалить отрезок'))
    await waitFor(() => expect(sentTo('DELETE', /^\/segments\//)).toHaveLength(1))
  })

  it('не теряет текст при уходе с экрана', async () => {
    const fix = breakPatch('/tasks/:id')
    const user = openApp(`/task/${task('Купить подарки')!.id}`)
    const title = await screen.findByLabelText('Название')
    await user.clear(title)
    await user.type(title, 'Купить ёлку')
    await user.click(await button('‹ Назад'))
    expect(await screen.findByText(/Текст ещё не сохранён/)).toBeVisible()

    await user.click(await screen.findByRole('link', { name: 'Купить подарки' }))
    expect(await screen.findByLabelText('Название')).toHaveValue('Купить ёлку')
    fix()
    await user.click(await button('‹ Назад'))
    expect(await screen.findByRole('link', { name: 'Купить ёлку' })).toBeVisible()
  })
})

describe('отказ сервера', () => {
  const refuse = () =>
    server.use(
      http.patch('*/api/v1/segments/:id', () =>
        HttpResponse.json({ error: { code: 'validation', message: 'Слишком длинный комментарий' } }, { status: 422 }),
      ),
    )

  it('виден под полем без обещания повтора и не мешает другим действиям', async () => {
    refuse()
    const user = openApp()
    await pause(user)
    await user.type(await bannerField(), 'осталась таблица')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('Не сохранено. Слишком длинный комментарий')
    expect(within(alert).queryByRole('button')).not.toBeInTheDocument()
    const attempts = sentTo('PATCH', /^\/segments\//).length

    await user.click(await button('Выполнено: Купить подарки'))
    expect(await button('Снять отметку: Купить подарки')).toBeVisible()
    await user.click(await button(`Начать: ${REPORT}`))
    await nowCard(REPORT)
    expect(sentTo('PATCH', /^\/segments\//)).toHaveLength(attempts)
  })

  it('исправленный текст отправляется снова', async () => {
    refuse()
    const user = openApp(segmentPath('Дорога'))
    const field = await screen.findByRole('textbox', { name: 'Комментарий' })
    await user.type(field, 'пробка')
    await screen.findByRole('alert')
    server.resetHandlers()
    await user.type(field, ' у моста')
    await waitFor(() => expect(segmentOf('Дорога').comment).toBe('пробка у моста'))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })
})

describe('плашка о том, чего больше нет', () => {
  it('закрывается вместе с удалённым отрезком', async () => {
    const user = openApp()
    await pause(user)
    await bannerCard(REPORT)
    const path = segmentPath(REPORT)
    await user.click(await tab('Журнал'))
    const report = within(await screen.findByRole('article', { name: REPORT }))
    await user.click(report.getAllByRole('link').find((a) => a.getAttribute('href') === path)!)
    await user.click(await button('Удалить отрезок'))
    await screen.findByText('Отрезок удалён')
    await screen.findByRole('heading', { name: 'Журнал' })

    await user.click(await tab('Сегодня'))
    expect(await button(`Завершить занятие: ${REPORT}`)).toBeVisible()
    expect(screen.queryByLabelText('Комментарий к подходу')).not.toBeInTheDocument()
  })

  it('закрывается, если сервер не нашёл отрезок при сохранении комментария', async () => {
    const user = openApp()
    await pause(user)
    const field = await bannerField()
    db.segments = db.segments.filter((s) => s !== segmentOf(REPORT))
    await user.type(field, 'поздно')
    expect(await screen.findByText('Комментарий не сохранён: запись уже удалена')).toBeVisible()
    await waitFor(() => expect(screen.queryByLabelText('Комментарий к подходу')).not.toBeInTheDocument())
    await user.click(await button('Выполнено: Купить подарки'))
    expect(await button('Снять отметку: Купить подарки')).toBeVisible()
  })

  it('закрывается вместе с удалённым регулярным делом', async () => {
    const user = openApp()
    await user.click(await button('Отметить подход: Зарядка'))
    await bannerCard('Зарядка')
    await user.click(await screen.findByRole('link', { name: 'Зарядка' }))
    await user.click(await button('Удалить регулярное дело'))
    await screen.findByRole('heading', { name: 'Сегодня' })
    await waitFor(() => expect(screen.queryByLabelText('Комментарий к подходу')).not.toBeInTheDocument())
  })
})

it('отмена удаления отрезка возвращает только что введённый комментарий', async () => {
  const user = openApp(segmentPath('Дорога'))
  await user.type(await screen.findByRole('textbox', { name: 'Комментарий' }), 'пробка')
  await user.click(await button('Удалить отрезок'))
  await screen.findByText('Отрезок удалён')
  await screen.findByRole('heading', { name: 'Сегодня' })
  await user.click(await button('Отменить'))
  await waitFor(() => expect(segmentOf('Дорога').comment).toBe('пробка'))
})
