import { describe, expect, it } from 'vitest'
import {
  addDays,
  addMinutes,
  dayBounds,
  daysBetween,
  fromLocalInput,
  fromZoned,
  isDate,
  offsetMinutes,
  secondsWithin,
  toLocalInput,
  weekStart,
  weekday,
  zoned,
} from './time'

const MSK = 'Europe/Moscow'

describe('даты и пояса', () => {
  it('переводит момент в дату и время пояса', () => {
    const ms = Date.parse('2026-12-31T21:30:00Z')
    expect(zoned(ms, MSK)).toEqual({ date: '2027-01-01', time: '00:30' })
    expect(zoned(ms, 'America/New_York')).toEqual({ date: '2026-12-31', time: '16:30' })
  })

  it('возвращает тот же момент из поля ввода', () => {
    const ms = Date.parse('2026-12-31T10:20:00Z')
    expect(toLocalInput(ms, MSK)).toBe('2026-12-31T13:20')
    expect(fromLocalInput('2026-12-31T13:20', MSK)).toBe(ms)
  })

  it('учитывает перевод часов', () => {
    expect(new Date(fromZoned('2026-03-28', '12:00', 'Europe/Berlin')).toISOString()).toBe('2026-03-28T11:00:00.000Z')
    expect(new Date(fromZoned('2026-03-29', '12:00', 'Europe/Berlin')).toISOString()).toBe('2026-03-29T10:00:00.000Z')
  })

  it('знает дробные смещения', () => {
    expect(offsetMinutes(0, 'Asia/Kolkata')).toBe(330)
  })

  it('считает дни через границу года', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(daysBetween('2026-12-29', '2027-01-01')).toBe(3)
  })

  it('начинает неделю с понедельника', () => {
    expect(weekday('2027-01-03')).toBe(7)
    expect(weekStart('2027-01-03')).toBe('2026-12-28')
    expect(weekStart('2026-12-28')).toBe('2026-12-28')
  })

  it('считает часть интервала внутри суток пояса', () => {
    const bounds = dayBounds('2026-12-31', MSK)
    const start = fromZoned('2026-12-31', '23:00', MSK)
    expect(secondsWithin(start, start + 2 * 3600_000, bounds)).toBe(3600)
    expect(secondsWithin(bounds[1], bounds[1] + 1000, bounds)).toBe(0)
    // В день перевода часов вперёд — 23 часа.
    const [from, to] = dayBounds('2026-03-29', 'Europe/Berlin')
    expect(to - from).toBe(23 * 3600_000)
  })

  it('прибавляет минуты с переходом через полночь', () => {
    expect(addMinutes('23:30', 60)).toBe('00:30')
  })

  it('отличает дату от мусора', () => {
    expect(isDate('2026-12-31')).toBe(true)
    expect(isDate('2026-13-01')).toBe(false)
    expect(isDate('вчера')).toBe(false)
    expect(isDate(null)).toBe(false)
  })
})
