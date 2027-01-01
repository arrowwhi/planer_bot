import { addDays, addMinutes, daysBetween, offsetMinutes, weekday, zoned } from './time'

const MONTHS = [
  'января', 'февраля', 'марта', 'апреля', 'мая', 'июня',
  'июля', 'августа', 'сентября', 'октября', 'ноября', 'декабря',
]
const WEEKDAYS = ['понедельник', 'вторник', 'среда', 'четверг', 'пятница', 'суббота', 'воскресенье']
const SINCE = [
  'с понедельника', 'со вторника', 'со среды', 'с четверга', 'с пятницы', 'с субботы', 'с воскресенья',
]
export const WEEKDAYS_SHORT = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'вс']

export function plural(n: number, one: string, few: string, many: string): string {
  const d = n % 10
  const h = n % 100
  if (d === 1 && h !== 11) return one
  if (d >= 2 && d <= 4 && (h < 12 || h > 14)) return few
  return many
}

export const sessions = (n: number) => `${n} ${plural(n, 'подход', 'подхода', 'подходов')}`

const ORDINALS = ['', 'Первый', 'Второй', 'Третий', 'Четвёртый', 'Пятый', 'Шестой', 'Седьмой', 'Восьмой', 'Девятый', 'Десятый']
export const ordinal = (n: number) => ORDINALS[n] ?? `${n}-й`

/** 5 января */
export const dayMonth = (date: string) => `${Number(date.slice(8))} ${MONTHS[Number(date.slice(5, 7)) - 1]}`
export const weekdayShort = (date: string) => WEEKDAYS_SHORT[weekday(date) - 1]!
/** четверг, 31 декабря */
export const fullDate = (date: string) => `${WEEKDAYS[weekday(date) - 1]}, ${dayMonth(date)}`

/** «сегодня», «вчера», «завтра» или null. */
export function relativeDay(date: string, today: string): string | null {
  switch (daysBetween(today, date)) {
    case 0:
      return 'сегодня'
    case -1:
      return 'вчера'
    case 1:
      return 'завтра'
    default:
      return null
  }
}

export const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** Заголовок экрана дня: «Сегодня» или «5 января». */
export const dayTitle = (date: string, today: string) => capitalize(relativeDay(date, today) ?? dayMonth(date))

/** «сегодня, 13:20» или «28 декабря, 09:10». */
export function moment(ms: number, tz: string, today: string): string {
  const { date, time } = zoned(ms, tz)
  return `${relativeDay(date, today) ?? dayMonth(date)}, ${time}`
}

/** «сегодня, 31 декабря» или «пн, 4 января» — значение поля «День». */
export const dayValue = (date: string, today: string) =>
  `${relativeDay(date, today) ?? weekdayShort(date)}, ${dayMonth(date)}`

/** «со вторника»; сегодняшний день — «сегодня», давние — «с 12 декабря». */
export function since(date: string, today: string): string {
  const days = daysBetween(date, today)
  if (days <= 0) return 'сегодня'
  if (days < 7) return SINCE[weekday(date) - 1]!
  return `с ${dayMonth(date)}`
}

/** Длительность в секундах: 42м, 2ч 02м. */
export function duration(seconds: number): string {
  if (seconds > 0 && seconds < 60) return '<1м'
  const minutes = Math.floor(seconds / 60)
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (!h) return `${m}м`
  return m ? `${h}ч ${String(m).padStart(2, '0')}м` : `${h}ч`
}

/** Минуты словами для полей: 30 мин, 1 ч, 1 ч 30 мин. */
export function minutesLabel(minutes: number): string {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return [h ? `${h} ч` : '', m || !h ? `${m} мин` : ''].filter(Boolean).join(' ')
}

/** Таймер ЧЧ:ММ:СС. */
export function timer(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  return [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map((n) => String(n).padStart(2, '0')).join(':')
}

export const timeRange = (time: string, durationMinutes?: number | null) =>
  durationMinutes ? `${time}–${addMinutes(time, durationMinutes)}` : time

export const hashTags = (tags: string[]) => tags.map((t) => `#${t}`).join(' ')
export const tagName = (tag: string | null) => (tag ? `#${tag}` : 'без тега')

export function parseTags(text: string): string[] {
  const tags = text
    .toLowerCase()
    .split(/[\s,;]+/)
    .map((t) => t.replace(/^#+/, ''))
    .filter(Boolean)
  return [...new Set(tags)]
}

export function weekdaysLabel(days: number[]): string {
  if (days.length === 0 || days.length === 7) return 'каждый день'
  return [...days].sort((a, b) => a - b).map((d) => WEEKDAYS_SHORT[d - 1]).join(', ')
}

/** «28 декабря – 3 января» */
export const weekRange = (from: string, to: string = addDays(from, 6)) => `${dayMonth(from)} – ${dayMonth(to)}`

const CITIES: Record<string, string> = {
  'Europe/Kaliningrad': 'Калининград',
  'Europe/Moscow': 'Москва',
  'Europe/Simferopol': 'Симферополь',
  'Europe/Samara': 'Самара',
  'Europe/Saratov': 'Саратов',
  'Europe/Volgograd': 'Волгоград',
  'Europe/Minsk': 'Минск',
  'Europe/Kiev': 'Киев',
  'Europe/Kyiv': 'Киев',
  'Europe/Istanbul': 'Стамбул',
  'Europe/London': 'Лондон',
  'Europe/Berlin': 'Берлин',
  'Europe/Paris': 'Париж',
  'Europe/Belgrade': 'Белград',
  'Asia/Yekaterinburg': 'Екатеринбург',
  'Asia/Omsk': 'Омск',
  'Asia/Novosibirsk': 'Новосибирск',
  'Asia/Krasnoyarsk': 'Красноярск',
  'Asia/Irkutsk': 'Иркутск',
  'Asia/Yakutsk': 'Якутск',
  'Asia/Vladivostok': 'Владивосток',
  'Asia/Magadan': 'Магадан',
  'Asia/Kamchatka': 'Камчатка',
  'Asia/Almaty': 'Алматы',
  'Asia/Tashkent': 'Ташкент',
  'Asia/Tbilisi': 'Тбилиси',
  'Asia/Yerevan': 'Ереван',
  'Asia/Baku': 'Баку',
  'Asia/Dubai': 'Дубай',
  'Asia/Bangkok': 'Бангкок',
}

export function zoneLabel(tz: string, at: number): string {
  const city = CITIES[tz] ?? tz.split('/').pop()!.replaceAll('_', ' ')
  const offset = offsetMinutes(at, tz)
  const abs = Math.abs(offset)
  const minutes = abs % 60 ? `:${String(abs % 60).padStart(2, '0')}` : ''
  return `${city}, UTC${offset < 0 ? '−' : '+'}${Math.floor(abs / 60)}${minutes}`
}
