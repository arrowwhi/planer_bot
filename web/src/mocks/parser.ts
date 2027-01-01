import type { ParseResult } from '../api/types'
import { WEEKDAYS_SHORT, dayMonth, hashTags, parseTags, relativeDay, timeRange, weekdayShort } from '../lib/format'
import { addDays, isDate, weekday } from '../lib/time'

type ErrorCode = NonNullable<ParseResult['error']>['code']

class ParseError extends Error {
  readonly code: ErrorCode
  readonly fragment: string

  constructor(code: ErrorCode, message: string, fragment: string) {
    super(message)
    this.code = code
    this.fragment = fragment
  }
}

const RELATIVE: Record<string, number> = { сегодня: 0, завтра: 1, послезавтра: 2 }

/** Дата из слова или null, если слово не похоже на дату. */
function parseDate(word: string, today: string): string | null {
  const shift = RELATIVE[word]
  if (shift !== undefined) return addDays(today, shift)
  const day = WEEKDAYS_SHORT.indexOf(word) + 1
  if (day) return addDays(today, (day - weekday(today) + 7) % 7)
  const match = /^(\d{1,2})\.(\d{1,2})$/.exec(word)
  if (!match) return null
  const monthDay = `${match[2]!.padStart(2, '0')}-${match[1]!.padStart(2, '0')}`
  const year = Number(today.slice(0, 4))
  const date = [year, year + 1].map((y) => `${y}-${monthDay}`).find((d) => d >= today)!
  // 31.02 превращается в 3 марта — такую дату не принимаем.
  return isDate(date) && addDays(date, 0) === date ? date : null
}

function parseDuration(word: string): number | null {
  const match = /^(?:(\d+)ч)?(?:(\d+)м)?$/.exec(word)
  const minutes = match ? Number(match[1] ?? 0) * 60 + Number(match[2] ?? 0) : 0
  return minutes > 0 ? minutes : null
}

const isTimeLike = (word: string) => /^\d{1,2}:\d{2}$/.test(word)

interface When {
  date: string | null
  time: string | null
  duration: number | null
}

/** Разбирает вторую часть. null — это вообще не дата и не время. */
function parseWhen(part: string, today: string): When | null {
  const words = part.toLowerCase().split(/\s+/)
  if (words.length === 1 && words[0] === 'потом') return { date: null, time: null, duration: null }

  let date = parseDate(words[0]!, today)
  if (date) words.shift()
  else if (isTimeLike(words[0]!)) date = today
  else return null

  const [timeWord, durationWord, ...rest] = words
  if (!timeWord) return { date, time: null, duration: null }
  if (!isTimeLike(timeWord) || rest.length) {
    throw new ParseError('bad_date', `Не понял дату «${part}»`, part)
  }
  const [h = 0, m = 0] = timeWord.split(':').map(Number)
  if (h > 23 || m > 59) throw new ParseError('bad_time', `Не понял время «${timeWord}»`, timeWord)
  const duration = durationWord ? parseDuration(durationWord) : null
  if (durationWord && !duration) {
    throw new ParseError('bad_duration', `Не понял длительность «${durationWord}»`, durationWord)
  }
  return { date, time: timeWord.padStart(5, '0'), duration }
}

function summarize(when: When, tags: string[], today: string): string {
  const { date, time, duration } = when
  const day = date && [relativeDay(date, today), `${weekdayShort(date)} ${dayMonth(date)}`].filter(Boolean).join(', ')
  return [day ?? 'в копилку', time && timeRange(time, duration), hashTags(tags)].filter(Boolean).join(' · ')
}

/** Разбор быстрой строки по правилам docs/spec.md. */
export function parseQuick(text: string, today: string, context: 'today' | 'backlog' = 'today'): ParseResult {
  try {
    const parts = text.split(';').map((p) => p.trim())
    while (parts.length > 1 && !parts.at(-1)) parts.pop()
    const [title = '', second = '', third = ''] = parts
    if (parts.length > 3) {
      throw new ParseError('too_many_parts', 'Слишком много частей: нужно «название; дата; теги»', parts.slice(3).join('; '))
    }
    if (!title) throw new ParseError('empty_title', 'Нет названия дела', text)

    let when: When | null = second ? parseWhen(second, today) : null
    let tags = parseTags(third)
    if (second && !when) {
      if (parts.length === 3) throw new ParseError('bad_date', `Не понял дату «${second}»`, second)
      tags = parseTags(second)
    }
    when ??= { date: context === 'backlog' ? null : today, time: null, duration: null }
    return {
      ok: true,
      title,
      date: when.date,
      time: when.time,
      duration_minutes: when.duration,
      tags,
      backlog: when.date === null,
      summary: summarize(when, tags, today),
      error: null,
    }
  } catch (e) {
    if (!(e instanceof ParseError)) throw e
    return { ok: false, error: { code: e.code, message: e.message, fragment: e.fragment } }
  }
}
