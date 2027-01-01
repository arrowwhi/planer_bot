import { describe, expect, it } from 'vitest'
import { parseQuick } from './parser'

const TODAY = '2026-12-31' // четверг
const parse = (text: string, context?: 'today' | 'backlog') => parseQuick(text, TODAY, context)

describe('разбор быстрой строки', () => {
  it('понимает название, дату, время, длительность и теги', () => {
    expect(parse('Созвон с Олей; завтра 15:00 1ч; работа')).toMatchObject({
      ok: true,
      title: 'Созвон с Олей',
      date: '2027-01-01',
      time: '15:00',
      duration_minutes: 60,
      tags: ['работа'],
      summary: 'завтра, пт 1 января · 15:00–16:00 · #работа',
    })
  })

  it('без даты ставит сегодня, а в копилке оставляет без даты', () => {
    expect(parse('Молоко')).toMatchObject({ date: TODAY, backlog: false })
    expect(parse('Молоко', 'backlog')).toMatchObject({ date: null, backlog: true })
  })

  it('«потом» отправляет дело в копилку', () => {
    expect(parse('Велосипед; потом')).toMatchObject({ date: null, backlog: true })
  })

  it('считает вторую часть тегами, если это не дата', () => {
    expect(parse('Молоко; #Дом магазин')).toMatchObject({ date: TODAY, tags: ['дом', 'магазин'] })
  })

  it.each([
    ['сегодня', '2026-12-31'],
    ['послезавтра', '2027-01-02'],
    ['чт', '2026-12-31'],
    ['ср', '2027-01-06'],
    ['12.01', '2027-01-12'],
    ['31.12', '2026-12-31'],
  ])('дата «%s» — это %s', (word, date) => {
    expect(parse(`Дело; ${word}`)).toMatchObject({ ok: true, date })
  })

  it.each([
    ['1ч', 60],
    ['45м', 45],
    ['1ч30м', 90],
  ])('длительность «%s» — %i минут', (word, minutes) => {
    expect(parse(`Дело; завтра 9:00 ${word}`)).toMatchObject({ time: '09:00', duration_minutes: minutes })
  })

  it.each([
    ['', 'empty_title'],
    ['; завтра', 'empty_title'],
    ['Дело; завтра в три', 'bad_date'],
    ['Дело; 31.02; дом', 'bad_date'],
    ['Дело; завтра 25:00', 'bad_time'],
    ['Дело; завтра 15:00 долго', 'bad_duration'],
    ['Дело; завтра; дом; ещё', 'too_many_parts'],
  ])('строка «%s» — ошибка %s', (text, code) => {
    expect(parse(text)).toMatchObject({ ok: false, error: { code } })
  })
})
