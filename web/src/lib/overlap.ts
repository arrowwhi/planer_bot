/** Интервал времени в миллисекундах; end === null — ещё идёт. */
export interface Interval {
  start: number
  end: number | null
}

/** Что останется от отрезка, если его место займёт `taken`: ничего, одна часть или две. Правило то же, что в бэкенде. */
export function remainder(segment: Interval, taken: Interval): Interval[] {
  const parts: Interval[] = []
  if (segment.start < taken.start) parts.push({ start: segment.start, end: taken.start })
  if (taken.end !== null && (segment.end === null || segment.end > taken.end)) {
    parts.push({ start: taken.end, end: segment.end })
  }
  return parts
}
