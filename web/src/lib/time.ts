// Даты — строки YYYY-MM-DD, время суток — HH:MM, моменты — миллисекунды эпохи.

const formatters = new Map<string, Intl.DateTimeFormat>()

function formatter(tz: string): Intl.DateTimeFormat {
  let f = formatters.get(tz)
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', {
      timeZone: tz,
      hourCycle: 'h23',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    })
    formatters.set(tz, f)
  }
  return f
}

const pad = (n: number) => String(n).padStart(2, '0')

export interface ZonedParts {
  date: string
  time: string
}

/** Дата и время суток момента в указанном поясе. */
export function zoned(ms: number, tz: string): ZonedParts {
  const p: Record<string, string> = {}
  for (const { type, value } of formatter(tz).formatToParts(ms)) p[type] = value
  return { date: `${p.year}-${p.month}-${p.day}`, time: `${p.hour}:${p.minute}` }
}

export const dateIn = (ms: number, tz: string) => zoned(ms, tz).date
export const timeIn = (ms: number, tz: string) => zoned(ms, tz).time

/** Смещение пояса от UTC в минутах на данный момент. */
export function offsetMinutes(ms: number, tz: string): number {
  const minute = Math.floor(ms / 60_000) * 60_000
  const { date, time } = zoned(minute, tz)
  return (Date.parse(`${date}T${time}:00Z`) - minute) / 60_000
}

/** «Дата + время в поясе» → момент. Несуществующее время (перевод часов) сдвигается вперёд. */
export function fromZoned(date: string, time: string, tz: string): number {
  const asUtc = Date.parse(`${date}T${time}:00Z`)
  const first = asUtc - offsetMinutes(asUtc, tz) * 60_000
  return asUtc - offsetMinutes(first, tz) * 60_000
}

const utc = (date: string) => Date.parse(`${date}T00:00:00Z`)

export function addDays(date: string, days: number): string {
  const d = new Date(utc(date) + days * 86_400_000)
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}

/** Сколько дней от `from` до `to`. */
export const daysBetween = (from: string, to: string) => Math.round((utc(to) - utc(from)) / 86_400_000)

/** Границы суток в поясе: начало этого дня и начало следующего. */
export const dayBounds = (date: string, tz: string): [number, number] => [
  fromZoned(date, '00:00', tz),
  fromZoned(addDays(date, 1), '00:00', tz),
]

/** Сколько целых секунд интервала попадает в границы. */
export const secondsWithin = (start: number, end: number, [from, to]: readonly [number, number]) =>
  Math.max(0, Math.floor((Math.min(end, to) - Math.max(start, from)) / 1000))

/** День недели: 1 — понедельник, 7 — воскресенье. */
export const weekday = (date: string) => new Date(utc(date)).getUTCDay() || 7

export const weekStart = (date: string) => addDays(date, 1 - weekday(date))

export const isDate = (s: string | null | undefined): s is string =>
  !!s && /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(utc(s))

/** Значение поля datetime-local в поясе пользователя. */
export function toLocalInput(ms: number, tz: string): string {
  const { date, time } = zoned(ms, tz)
  return `${date}T${time}`
}

export function fromLocalInput(value: string, tz: string): number {
  const [date = '', time = ''] = value.split('T')
  return fromZoned(date, time.slice(0, 5), tz)
}

/** HH:MM плюс минуты, с переходом через полночь. */
export function addMinutes(time: string, minutes: number): string {
  const [h = 0, m = 0] = time.split(':').map(Number)
  const total = (h * 60 + m + minutes) % 1440
  return `${pad(Math.floor(total / 60))}:${pad(total % 60)}`
}
