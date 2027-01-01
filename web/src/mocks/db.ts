import type {
  Activity,
  ActivityStart,
  ActivitySuggestions,
  DayView,
  ErrorBody,
  JournalDay,
  JournalWeek,
  Recurring,
  RecurringEntry,
  RecurringPatch,
  Segment,
  SegmentConflict,
  Settings,
  SuggestionItem,
  TagStat,
  TagTime,
  Task,
  TaskPatch,
} from '../api/types'
import { addDays, dateIn, dayBounds, daysBetween, secondsWithin, weekStart, weekday } from '../lib/time'
import { remainder } from '../lib/overlap'
import { seed } from './seed'

/** Закреплённое «сейчас» моков: четверг, 31 декабря 2026, 14:02:17 по Москве. */
export const MOCK_NOW = Date.parse('2026-12-31T11:02:17Z')

export interface TaskRow {
  id: string
  title: string
  date: string | null
  origin_date: string | null
  time: string | null
  duration_minutes: number | null
  remind_mode: Task['remind_mode']
  remind_minutes: Task['remind_minutes']
  tags: string[]
  completed_at: number | null
  deleted: boolean
  created_at: number
}

export interface RecurringRow {
  id: string
  title: string
  weekdays: number[]
  time: string | null
  remind_mode: Recurring['remind_mode']
  remind_minutes: Recurring['remind_minutes']
  tags: string[]
  note: string
  deleted_at: number | null
  created_at: number
}

export interface ActivityRow {
  id: string
  title: string
  task_id: string | null
  recurring_id: string | null
  tags: string[]
  state: Activity['state']
  finished_at: number | null
  created_at: number
}

export interface SegmentRow {
  id: string
  activity_id: string
  start: number
  end: number | null
  comment: string | null
}

export interface CheckRow {
  id: string
  recurring_id: string
  date: string
  comment: string | null
  created_at: number
}

export class MockError extends Error {
  readonly status: number
  readonly body: { error: ErrorBody; conflicts?: SegmentConflict[] }

  constructor(status: number, code: string, message: string, conflicts?: SegmentConflict[]) {
    super(message)
    this.status = status
    this.body = { error: { code, message }, ...(conflicts && { conflicts }) }
  }
}

const notFound = () => new MockError(404, 'not_found', 'Не найдено')
const invalid = (message: string) => new MockError(422, 'validation', message)
const conflict = (message: string) => new MockError(409, 'conflict', message)

/** У дела из копилки нет ни времени, ни длительности. */
function checkBacklog({ date, time, duration_minutes }: TaskPatch): void {
  if (!date && (time || duration_minutes)) throw invalid('Сначала назначь делу день')
}

const iso = (ms: number) => new Date(ms).toISOString()
const isoOrNull = (ms: number | null) => (ms === null ? null : iso(ms))
const sum = (ns: number[]) => ns.reduce((a, b) => a + b, 0)

export class Db {
  settings!: Settings
  tasks: TaskRow[] = []
  recurring: RecurringRow[] = []
  activities: ActivityRow[] = []
  segments: SegmentRow[] = []
  checks: CheckRow[] = []
  private startedAt = 0
  private nextId = 0

  constructor() {
    this.reset()
  }

  /** Возвращает начальные данные и часы. */
  reset(): void {
    this.startedAt = Date.now()
    this.nextId = 0
    this.tasks = []
    this.recurring = []
    this.activities = []
    this.segments = []
    this.checks = []
    seed(this)
  }

  now = () => MOCK_NOW + Date.now() - this.startedAt
  today = () => dateIn(this.now(), this.settings.timezone)
  dateOf = (ms: number) => dateIn(ms, this.settings.timezone)

  id(): string {
    this.nextId += 1
    return `00000000-0000-4000-8000-${String(this.nextId).padStart(12, '0')}`
  }

  // --- Дела ---

  task(id: string): TaskRow {
    const row = this.tasks.find((t) => t.id === id)
    if (!row) throw notFound()
    return row
  }

  liveTask(id: string): TaskRow {
    const row = this.task(id)
    if (row.deleted) throw notFound()
    return row
  }

  private remind(row: TaskRow | RecurringRow): number | null {
    if (!row.time || row.remind_mode === 'off') return null
    return row.remind_mode === 'custom' ? row.remind_minutes : this.settings.default_remind_minutes
  }

  /** День, в котором дело видно сейчас: невыполненное из прошлого переезжает на сегодня. */
  private shownDate(row: TaskRow): string | null {
    if (!row.date || row.completed_at !== null) return row.date
    return row.date < this.today() ? this.today() : row.date
  }

  taskView(row: TaskRow): Task {
    const date = this.shownDate(row)
    const unfinished = this.activities.find((a) => a.task_id === row.id && a.state !== 'finished')
    const own = this.activities.filter((a) => a.task_id === row.id)
    return {
      id: row.id,
      title: row.title,
      date,
      origin_date: row.origin_date,
      carried_days: date && row.origin_date ? Math.max(0, daysBetween(row.origin_date, date)) : 0,
      time: row.time,
      duration_minutes: row.duration_minutes,
      remind_mode: row.remind_mode,
      remind_minutes: row.remind_minutes,
      effective_remind_minutes: this.remind(row),
      tags: row.tags,
      status: row.completed_at === null ? 'open' : 'done',
      completed_at: isoOrNull(row.completed_at),
      tracked_seconds: sum(own.map((a) => this.activityView(a).total_seconds)),
      activity_state: unfinished?.state ?? null,
      created_at: iso(row.created_at),
      updated_at: iso(row.created_at),
    }
  }

  listTasks(filter: { date?: string; backlog?: boolean; status?: string; tag?: string }): Task[] {
    return this.tasks
      .filter((t) => !t.deleted)
      .map((t) => this.taskView(t))
      .filter((t) => (filter.backlog ? t.date === null : !filter.date || t.date === filter.date))
      .filter((t) => !filter.status || t.status === filter.status)
      .filter((t) => !filter.tag || t.tags.includes(filter.tag))
  }

  createTask(fields: { title: string; date: string | null } & TaskPatch): TaskRow {
    checkBacklog(fields)
    const row: TaskRow = {
      id: this.id(),
      title: fields.title,
      date: fields.date,
      origin_date: fields.date,
      time: fields.time ?? null,
      duration_minutes: fields.duration_minutes ?? null,
      remind_mode: fields.remind_mode ?? 'default',
      remind_minutes: fields.remind_minutes ?? null,
      tags: fields.tags ?? [],
      completed_at: null,
      deleted: false,
      created_at: this.now(),
    }
    this.tasks.push(row)
    return row
  }

  patchTask(id: string, patch: TaskPatch): TaskRow {
    const row = this.liveTask(id)
    if (patch.title !== undefined && !patch.title.trim()) throw invalid('Название не может быть пустым')
    checkBacklog({ ...row, ...patch })
    Object.assign(row, patch)
    if (patch.date !== undefined) row.origin_date = patch.date
    if (patch.remind_mode && patch.remind_mode !== 'custom') row.remind_minutes = null
    return row
  }

  completeTask(id: string): TaskRow {
    const row = this.liveTask(id)
    row.date = this.shownDate(row)
    row.completed_at ??= this.now()
    return row
  }

  // --- Регулярные дела ---

  recurringRow(id: string, withDeleted = false): RecurringRow {
    const row = this.recurring.find((r) => r.id === id)
    if (!row || (row.deleted_at !== null && !withDeleted)) throw notFound()
    return row
  }

  recurringView(row: RecurringRow): Recurring {
    return {
      ...row,
      effective_remind_minutes: this.remind(row),
      deleted_at: isoOrNull(row.deleted_at),
      created_at: iso(row.created_at),
      updated_at: iso(row.created_at),
    }
  }

  createRecurring(fields: { title: string } & RecurringPatch): RecurringRow {
    const row: RecurringRow = {
      id: this.id(),
      title: fields.title,
      weekdays: fields.weekdays ?? [],
      time: fields.time ?? null,
      remind_mode: fields.remind_mode ?? 'default',
      remind_minutes: fields.remind_minutes ?? null,
      tags: fields.tags ?? [],
      note: fields.note ?? '',
      deleted_at: null,
      created_at: this.now(),
    }
    this.recurring.push(row)
    return row
  }

  patchRecurring(id: string, patch: RecurringPatch): RecurringRow {
    const row = this.recurringRow(id)
    if (patch.title !== undefined && !patch.title.trim()) throw invalid('Название не может быть пустым')
    Object.assign(row, patch)
    if (patch.remind_mode && patch.remind_mode !== 'custom') row.remind_minutes = null
    return row
  }

  checkView(c: CheckRow): RecurringEntry {
    return {
      id: c.id,
      recurring_id: c.recurring_id,
      date: c.date,
      kind: 'check',
      activity_id: null,
      started_at: null,
      seconds: 0,
      comment: c.comment,
      created_at: iso(c.created_at),
    }
  }

  /** Подходы: галочки и завершённые занятия, новые сверху. */
  entries(recurringId: string): RecurringEntry[] {
    const fromActivities = this.activities
      .filter((a) => a.recurring_id === recurringId && a.state === 'finished')
      .flatMap((a): RecurringEntry[] => {
        const view = this.activityView(a)
        const first = view.segments[0]
        if (!first) return []
        return [
          {
            id: a.id,
            recurring_id: recurringId,
            date: this.dateOf(Date.parse(first.started_at)),
            kind: 'activity',
            activity_id: a.id,
            started_at: first.started_at,
            seconds: view.total_seconds,
            comment: view.last_comment ?? null,
            created_at: first.started_at,
          },
        ]
      })
    const checks = this.checks.filter((c) => c.recurring_id === recurringId).map((c) => this.checkView(c))
    return [...checks, ...fromActivities].sort(
      (a, b) => b.date.localeCompare(a.date) || b.created_at.localeCompare(a.created_at),
    )
  }

  addCheck(recurringId: string, date = this.today(), comment: string | null = null): CheckRow {
    this.recurringRow(recurringId)
    const row: CheckRow = { id: this.id(), recurring_id: recurringId, date, comment, created_at: this.now() }
    this.checks.push(row)
    return row
  }

  check(id: string): CheckRow {
    const row = this.checks.find((c) => c.id === id)
    if (row) return row
    if (this.activities.some((a) => a.id === id)) throw conflict('Этот подход создан занятием')
    throw notFound()
  }

  // --- Занятия ---

  activity(id: string): ActivityRow {
    const row = this.activities.find((a) => a.id === id)
    if (!row) throw notFound()
    return row
  }

  segment(id: string): SegmentRow {
    const row = this.segments.find((s) => s.id === id)
    if (!row) throw notFound()
    return row
  }

  current = () => this.activities.find((a) => a.state === 'running')

  segmentView(s: SegmentRow): Segment {
    return {
      id: s.id,
      activity_id: s.activity_id,
      started_at: iso(s.start),
      ended_at: isoOrNull(s.end),
      seconds: Math.floor(((s.end ?? this.now()) - s.start) / 1000),
      comment: s.comment,
    }
  }

  private segmentsOf = (activityId: string) =>
    this.segments.filter((s) => s.activity_id === activityId).sort((a, b) => a.start - b.start)

  activityView(row: ActivityRow): Activity {
    const rows = this.segmentsOf(row.id)
    const last = rows.at(-1)
    const segments = rows.map((s) => this.segmentView(s))
    const note = row.recurring_id ? this.recurring.find((r) => r.id === row.recurring_id)?.note : ''
    return {
      id: row.id,
      title: row.title,
      task_id: row.task_id,
      recurring_id: row.recurring_id,
      tags: row.tags,
      state: row.state,
      total_seconds: sum(segments.map((s) => s.seconds)),
      segments_count: segments.length,
      last_comment: last?.comment ?? null,
      note_preview: note?.split('\n')[0] || null,
      paused_since: row.state === 'paused' ? this.dateOf(last?.end ?? row.created_at) : null,
      segments,
      finished_at: isoOrNull(row.finished_at),
      created_at: iso(row.created_at),
    }
  }

  createActivity(fields: Pick<ActivityRow, 'title'> & Partial<ActivityRow>): ActivityRow {
    const row: ActivityRow = {
      id: this.id(),
      task_id: null,
      recurring_id: null,
      tags: [],
      state: 'paused',
      finished_at: null,
      created_at: this.now(),
      ...fields,
    }
    this.activities.push(row)
    return row
  }

  addSegment(activityId: string, start: number, end: number | null, comment: string | null = null): SegmentRow {
    const row: SegmentRow = { id: this.id(), activity_id: activityId, start, end, comment }
    this.segments.push(row)
    return row
  }

  /** Закрывает идущий отрезок. Подход регулярного дела при этом завершается. */
  stop(row: ActivityRow, state: 'paused' | 'finished', input: { comment?: string | null; ended_at?: string } = {}): void {
    const running = this.segmentsOf(row.id).find((s) => s.end === null)
    if (running) {
      const end = input.ended_at ? Date.parse(input.ended_at) : this.now()
      if (end <= running.start) throw invalid('Конец должен быть позже начала')
      running.end = end
      if (input.comment !== undefined) running.comment = input.comment
    }
    row.state = row.recurring_id ? 'finished' : state
    row.finished_at = row.state === 'finished' ? this.now() : null
  }

  pause(id: string, input?: { comment?: string | null; ended_at?: string }): ActivityRow {
    const row = this.activity(id)
    if (row.state !== 'running') throw conflict('Занятие не идёт')
    this.stop(row, 'paused', input)
    return row
  }

  start(input: Partial<ActivityStart>): { activity: ActivityRow; paused: ActivityRow | null } {
    const given = [input.activity_id, input.task_id, input.recurring_id, input.title].filter((v) => v !== undefined)
    if (given.length !== 1) throw invalid('Нужно ровно одно: activity_id, task_id, recurring_id или title')
    const target = this.startTarget(input)
    const current = this.current()
    if (current === target) return { activity: target, paused: null }
    if (current) this.stop(current, 'paused')
    target.state = 'running'
    target.finished_at = null
    this.addSegment(target.id, this.now(), null)
    return { activity: target, paused: current ?? null }
  }

  private startTarget(input: Partial<ActivityStart>): ActivityRow {
    if (input.activity_id) return this.activity(input.activity_id)
    if (input.task_id) {
      const task = this.liveTask(input.task_id)
      return (
        this.activities.find((a) => a.task_id === task.id && a.state !== 'finished') ??
        this.createActivity({ title: task.title, task_id: task.id, tags: [...task.tags] })
      )
    }
    if (input.recurring_id) {
      const rec = this.recurringRow(input.recurring_id)
      return this.createActivity({ title: rec.title, recurring_id: rec.id, tags: [...rec.tags] })
    }
    const title = input.title!.trim()
    if (!title) throw invalid('Название не может быть пустым')
    const resumable = this.activities.find(
      (a) =>
        a.title === title &&
        a.state !== 'finished' &&
        this.segmentsOf(a.id).some((s) => this.dateOf(s.end ?? this.now()) === this.today()),
    )
    return resumable ?? this.createActivity({ title, tags: input.tags ?? [] })
  }

  reopenActivity(id: string): ActivityRow {
    const row = this.activity(id)
    row.state = 'paused'
    row.finished_at = null
    return row
  }

  /** Проверяет границы и освобождает под них место; без trim при пересечении бросает 409. */
  private claim(start: number, end: number | null, trim: boolean, self?: SegmentRow): SegmentConflict[] {
    const stop = end ?? this.now()
    if (stop <= start) throw invalid('Конец должен быть позже начала')
    if (stop > this.now()) throw invalid('Отрезок не может заканчиваться в будущем')
    const touched = this.segments
      .filter((s) => s !== self && s.start < stop && (s.end ?? this.now()) > start)
      .sort((x, y) => x.start - y.start)
    const describe = (s: SegmentRow): SegmentConflict => ({
      segment: this.segmentView(s),
      activity_id: s.activity_id,
      activity_title: this.activity(s.activity_id).title,
    })
    if (touched.length && !trim) {
      throw new MockError(409, 'segment_overlap', 'Отрезок пересекается с другими', touched.map(describe))
    }
    return touched.flatMap((s) => {
      const [first, second] = remainder(s, { start, end })
      if (!first) {
        this.segments = this.segments.filter((x) => x !== s)
        return [describe({ ...s, end: s.start })]
      }
      Object.assign(s, first)
      if (!second) return [describe(s)]
      return [describe(s), describe(this.addSegment(s.activity_id, second.start, second.end, s.comment))]
    })
  }

  insertSegment(
    activityId: string,
    input: { started_at: string; ended_at: string; comment?: string | null },
    trim: boolean,
  ): SegmentConflict[] {
    this.activity(activityId)
    const start = Date.parse(input.started_at)
    const end = Date.parse(input.ended_at)
    const trimmed = this.claim(start, end, trim)
    this.addSegment(activityId, start, end, input.comment ?? null)
    return trimmed
  }

  patchSegment(
    id: string,
    patch: { started_at?: string; ended_at?: string; comment?: string | null },
    trim: boolean,
  ): { activity: ActivityRow; trimmed: SegmentConflict[] } {
    const row = this.segment(id)
    const activity = this.activity(row.activity_id)
    let trimmed: SegmentConflict[] = []
    if (patch.started_at || patch.ended_at) {
      const start = patch.started_at ? Date.parse(patch.started_at) : row.start
      const end = patch.ended_at ? Date.parse(patch.ended_at) : row.end
      trimmed = this.claim(start, end, trim, row)
      row.start = start
      if (row.end === null && end !== null) this.stop(activity, 'paused', { ended_at: iso(end) })
      else row.end = end
    }
    if (patch.comment !== undefined) row.comment = patch.comment
    return { activity, trimmed }
  }

  deleteSegment(id: string): void {
    const row = this.segment(id)
    if (row.end === null) throw conflict('Идущий отрезок удалить нельзя — сначала останови таймер')
    this.segments = this.segments.filter((s) => s !== row)
  }

  deleteActivity(id: string): void {
    const row = this.activity(id)
    this.activities = this.activities.filter((a) => a !== row)
    this.segments = this.segments.filter((s) => s.activity_id !== id)
  }

  // --- Сводные виды ---

  day(date: string, tag?: string): DayView {
    const today = this.today()
    const isToday = date === today
    const tasks = this.listTasks({ date }).filter((t) => date >= today || t.status === 'done')
    const running = this.current()
    const byTime = (a: Task, b: Task) => (a.time ?? '').localeCompare(b.time ?? '')
    const all = {
      current: isToday && running ? [this.activityView(running)] : [],
      paused: isToday ? this.activities.filter((a) => a.state === 'paused').map((a) => this.activityView(a)) : [],
      timed: tasks.filter((t) => t.time).sort(byTime),
      tasks: tasks.filter((t) => !t.time),
      recurring: this.recurring
        .filter((r) => r.deleted_at === null && (!r.weekdays.length || r.weekdays.includes(weekday(date))))
        .map((r) => {
          const entries = this.entries(r.id).filter((e) => e.date === date)
          return {
            recurring: this.recurringView(r),
            entries_count: entries.length,
            seconds: sum(entries.map((e) => e.seconds)),
            running: isToday && running?.recurring_id === r.id,
          }
        }),
    }
    const has = (tags: string[]) => !tag || tags.includes(tag)
    const shown = {
      current: all.current.filter((a) => has(a.tags)),
      paused: all.paused.filter((a) => has(a.tags)),
      timed: all.timed.filter((t) => has(t.tags)),
      tasks: all.tasks.filter((t) => has(t.tags)),
      recurring: all.recurring.filter((r) => has(r.recurring.tags)),
    }
    // Как в бэкенде: текущее занятие показано плашкой и строкой списка не считается.
    const count = (v: typeof all) => v.paused.length + v.timed.length + v.tasks.length + v.recurring.length
    return {
      date,
      is_today: isToday,
      server_time: iso(this.now()),
      ...shown,
      current: shown.current[0] ?? null,
      counts: { total: count(all), shown: count(shown) },
    }
  }

  suggest(q = ''): ActivitySuggestions {
    const query = q.trim().toLowerCase()
    const matches = (s: SuggestionItem) => s.title.toLowerCase().includes(query)
    const today = this.day(this.today())
    const taskItem = (t: Task): SuggestionItem => ({ kind: 'task', id: t.id, title: t.title, tags: t.tags, time: t.time })
    const free = (t: Task) => t.status === 'open' && !t.activity_state
    const paused = today.paused.map(
      (a): SuggestionItem => ({
        kind: 'activity',
        id: a.id,
        title: a.title,
        tags: a.tags,
        total_seconds: a.total_seconds,
        last_comment: a.last_comment,
        paused_since: a.paused_since,
      }),
    )
    const todays = [
      ...[...today.timed, ...today.tasks].filter(free).map(taskItem),
      ...today.recurring.map(
        ({ recurring: r }): SuggestionItem => ({ kind: 'recurring', id: r.id, title: r.title, tags: r.tags, time: r.time }),
      ),
    ]
    const backlog = this.listTasks({ backlog: true, status: 'open' }).filter(free).map(taskItem)
    return {
      paused: paused.filter(matches),
      today: todays.filter(matches),
      backlog: backlog.filter(matches),
      history: query ? this.history().filter(matches) : [],
    }
  }

  /** Прошлые занятия сами по себе, по одному на название, свежие сверху. */
  private history(): SuggestionItem[] {
    const byTitle = new Map<string, ActivityRow[]>()
    for (const a of this.activities) {
      if (a.state !== 'finished' || a.recurring_id) continue
      byTitle.set(a.title, [...(byTitle.get(a.title) ?? []), a])
    }
    return [...byTitle.values()]
      .map((rows): SuggestionItem => {
        const views = rows.map((r) => this.activityView(r))
        const totals = views.map((v) => v.total_seconds).sort((a, b) => a - b)
        const lastStart = Math.max(...views.flatMap((v) => v.segments.map((s) => Date.parse(s.started_at))))
        return {
          kind: 'history',
          title: rows[0]!.title,
          tags: rows.at(-1)!.tags,
          last_used: this.dateOf(lastStart),
          typical_seconds: totals.length > 1 ? totals[Math.floor(totals.length / 2)]! : null,
        }
      })
      .sort((a, b) => b.last_used!.localeCompare(a.last_used!))
  }

  private byTag(activities: Activity[]): TagTime[] {
    const seconds = new Map<string | null, number>()
    for (const a of activities) {
      for (const tag of a.tags.length ? a.tags : [null]) {
        seconds.set(tag, (seconds.get(tag) ?? 0) + a.total_seconds)
      }
    }
    return [...seconds].map(([tag, s]) => ({ tag, seconds: s })).sort((a, b) => b.seconds - a.seconds)
  }

  /** Отрезок через полночь входит в оба дня; время занятий и тегов обрезается по суткам. */
  journalDay(date: string, tag?: string): JournalDay {
    const bounds = dayBounds(date, this.settings.timezone)
    const within = (s: SegmentRow) => secondsWithin(s.start, s.end ?? this.now(), bounds)
    const all = this.activities
      .map((a) => {
        const rows = this.segmentsOf(a.id).filter((s) => within(s) > 0 || this.dateOf(s.start) === date)
        const segments = rows.map((s) => this.segmentView(s))
        return { ...this.activityView(a), segments, total_seconds: sum(rows.map(within)) }
      })
      .filter((a) => a.segments.length)
      .sort((a, b) => b.segments.at(-1)!.started_at.localeCompare(a.segments.at(-1)!.started_at))
    const activities = all.filter((a) => tag === undefined || (tag ? a.tags.includes(tag) : !a.tags.length))
    return {
      date,
      total_seconds: sum(activities.map((a) => a.total_seconds)),
      // Теги считаются по всему дню, фильтр на них не влияет.
      by_tag: this.byTag(all),
      activities,
    }
  }

  journalWeek(date: string): JournalWeek {
    const from = weekStart(date)
    const dates = Array.from({ length: 7 }, (_, i) => addDays(from, i))
    const days = dates.map((d) => this.journalDay(d))
    const byTag = new Map<string | null, number>()
    for (const { tag, seconds } of days.flatMap((d) => d.by_tag)) byTag.set(tag, (byTag.get(tag) ?? 0) + seconds)
    return {
      from,
      to: dates[6]!,
      total_seconds: sum(days.map((d) => d.total_seconds)),
      days: days.map((d) => ({ date: d.date, seconds: d.total_seconds })),
      by_tag: [...byTag].map(([tag, seconds]) => ({ tag, seconds })).sort((a, b) => b.seconds - a.seconds),
    }
  }

  tags(prefix = ''): TagStat[] {
    const counts = new Map<string, number>()
    const rows = [
      ...this.tasks.filter((t) => !t.deleted),
      ...this.recurring.filter((r) => r.deleted_at === null),
      ...this.activities,
    ]
    for (const tag of rows.flatMap((r) => r.tags)) counts.set(tag, (counts.get(tag) ?? 0) + 1)
    return [...counts]
      .filter(([name]) => name.startsWith(prefix))
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count)
  }
}

export const db = new Db()
