import { describe, expect, it } from 'vitest'
import { dayTitle, duration, minutesLabel, parseTags, sessions, since, timeRange, timer, weekdaysLabel, zoneLabel } from './format'

const TODAY = '2026-12-31'

describe('подписи', () => {
  it.each([
    [0, '0м'],
    [20, '<1м'],
    [42 * 60 + 17, '42м'],
    [3600, '1ч'],
    [2 * 3600 + 2 * 60, '2ч 02м'],
  ])('длительность %i с — «%s»', (seconds, text) => {
    expect(duration(seconds)).toBe(text)
  })

  it('таймер не бывает отрицательным и не обрывается на сутках', () => {
    expect(timer(-5000)).toBe('00:00:00')
    expect(timer((42 * 60 + 17) * 1000 + 999)).toBe('00:42:17')
    expect(timer(25 * 3600 * 1000)).toBe('25:00:00')
  })

  it.each([
    [1, '1 подход'],
    [3, '3 подхода'],
    [11, '11 подходов'],
    [21, '21 подход'],
  ])('склоняет: %i — «%s»', (n, text) => {
    expect(sessions(n)).toBe(text)
  })

  it('называет ближайшие дни словами', () => {
    expect(dayTitle(TODAY, TODAY)).toBe('Сегодня')
    expect(dayTitle('2026-12-30', TODAY)).toBe('Вчера')
    expect(dayTitle('2027-01-05', TODAY)).toBe('5 января')
  })

  it('говорит, с какого дня пауза', () => {
    expect(since(TODAY, TODAY)).toBe('сегодня')
    expect(since('2026-12-29', TODAY)).toBe('со вторника')
    expect(since('2026-12-12', TODAY)).toBe('с 12 декабря')
  })

  it('пишет минуты, интервал и дни недели', () => {
    expect(minutesLabel(90)).toBe('1 ч 30 мин')
    expect(minutesLabel(5)).toBe('5 мин')
    expect(timeRange('15:00', 60)).toBe('15:00–16:00')
    expect(timeRange('15:00', null)).toBe('15:00')
    expect(weekdaysLabel([])).toBe('каждый день')
    expect(weekdaysLabel([5, 1, 3])).toBe('пн, ср, пт')
  })

  it('чистит теги от решёток, регистра и повторов', () => {
    expect(parseTags('#Дом, работа  дом')).toEqual(['дом', 'работа'])
  })

  it('подписывает часовой пояс', () => {
    expect(zoneLabel('Europe/Moscow', 0)).toBe('Москва, UTC+3')
    expect(zoneLabel('Asia/Kolkata', 0)).toMatch(/UTC\+5:30$/)
  })
})
