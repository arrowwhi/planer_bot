import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { journalDayQuery, journalWeekQuery } from '../api/queries'
import type { Activity, Segment, TagTime } from '../api/types'
import { useParamsState } from '../app/navigation'
import { useSession } from '../app/session'
import { Arrows, Card, EmptyCard, QueryState, Screen, Section } from '../components/Screen'
import { Chevron } from '../components/icons'
import { totalSeconds } from '../components/NowCard'
import { FilterBar, Tags } from '../components/rows'
import { useNow } from '../lib/clock'
import { duration, fullDate, tagName, weekRange, weekdayShort } from '../lib/format'
import { addDays, isDate, timeIn, weekStart } from '../lib/time'

export function JournalScreen() {
  const { today } = useSession()
  const [params, update] = useParamsState()
  const week = params.get('view') === 'week'
  const dateParam = params.get('date')
  const date = isDate(dateParam) ? dateParam : today
  const go = (next: string) => update({ date: next === today ? undefined : next })
  const step = week ? 7 : 1

  const controls = (
    <div className="journal-controls">
      <div className="segmented" role="group" aria-label="Период">
        <button type="button" aria-pressed={!week} onClick={() => update({ view: undefined })}>
          День
        </button>
        <button type="button" aria-pressed={week} onClick={() => update({ view: 'week' })}>
          Неделя
        </button>
      </div>
      <Arrows
        unit={week ? 'week' : 'day'}
        onPrev={() => go(addDays(date, -step))}
        onNext={() => go(addDays(date, step))}
      />
    </div>
  )

  return week ? (
    <WeekJournal date={date} controls={controls} />
  ) : (
    <DayJournal
      date={date}
      controls={controls}
      tag={params.get('tag') ?? undefined}
      onTag={(tag) => update({ tag })}
    />
  )
}

interface DayProps {
  date: string
  controls: ReactNode
  /** Пустая строка — занятия без тегов. */
  tag: string | undefined
  onTag: (tag: string | undefined) => void
}

function DayJournal({ date, controls, tag, onTag }: DayProps) {
  const { today } = useSession()
  const query = useQuery(journalDayQuery(date, tag, date === today))
  const journal = query.data
  const total = journal?.total_seconds
  return (
    <Screen title="Журнал" subtitle={[fullDate(date), total ? duration(total) : ''].filter(Boolean).join(' · ')}>
      {controls}
      {tag !== undefined && <FilterBar tag={tag} onClear={() => onTag(undefined)} />}
      {!journal ? (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <>
          {journal.by_tag.length > 0 && (
            <Section
              title="Время по тегам"
              hint="Нажатие на тег фильтрует журнал. Занятие с двумя тегами считается в каждом из них"
            >
              <TagBars items={journal.by_tag} total={journal.total_seconds} onTag={onTag} />
            </Section>
          )}
          <Section
            title="Занятия"
            action={
              <Link to={`/segment/new?date=${date}`} className="section-action">
                + Добавить отрезок
              </Link>
            }
          >
            {journal.activities.length ? (
              <Card>
                {journal.activities.map((a) => (
                  <JournalActivity key={a.id} activity={a} onTag={onTag} />
                ))}
              </Card>
            ) : (
              <EmptyCard title="Занятий нет" text="Здесь появится всё, что ты запускал в этот день" />
            )}
          </Section>
        </>
      )}
    </Screen>
  )
}

function JournalActivity({ activity, onTag }: { activity: Activity; onTag: (tag: string) => void }) {
  const now = useNow(60_000)
  const { title, tags, state, recurring_id, segments } = activity
  const running = state === 'running' && segments.some((s) => s.ended_at === null)
  return (
    <article className="journal-item" aria-label={title}>
      <div className="journal-item-head">
        <strong>{title}</strong>
        <strong>{duration(totalSeconds(activity, now))}</strong>
      </div>
      <div className="journal-item-tags">
        {tags.length ? <Tags tags={tags} onTag={onTag} /> : <span>без тега</span>}
        {running && <b className="accent">идёт</b>}
        {recurring_id && <b>регулярное</b>}
      </div>
      <div>
        {segments.map((s) => (
          <SegmentLink key={s.id} segment={s} now={now} />
        ))}
      </div>
    </article>
  )
}

function SegmentLink({ segment: s, now }: { segment: Segment; now: number }) {
  const { tz } = useSession()
  const start = Date.parse(s.started_at)
  const end = s.ended_at && Date.parse(s.ended_at)
  const seconds = end ? s.seconds : (now - start) / 1000
  return (
    <Link to={`/segment/${s.activity_id}/${s.id}`} className="segment">
      <span className="segment-main">
        <span className="segment-time">
          <b>
            {timeIn(start, tz)}–{end ? timeIn(end, tz) : 'сейчас'}
          </b>{' '}
          <span>{duration(seconds)}</span>
        </span>
        {s.comment && <span className="segment-comment">«{s.comment}»</span>}
      </span>
      <Chevron />
    </Link>
  )
}

function WeekJournal({ date, controls }: { date: string; controls: ReactNode }) {
  const { today } = useSession()
  const query = useQuery(journalWeekQuery(date))
  const week = query.data
  const max = Math.max(1, ...(week?.days.map((d) => d.seconds) ?? []))
  const range = weekRange(week?.from ?? weekStart(date), week?.to)
  return (
    <Screen title="Журнал" subtitle={[range, week?.total_seconds && duration(week.total_seconds)].filter(Boolean).join(' · ')}>
      {controls}
      {!week ? (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <>
          <Section title="По дням">
            <Card className="week">
              {week.days.map((d) => (
                <Link
                  key={d.date}
                  to={d.date === today ? '/journal' : `/journal?date=${d.date}`}
                  className={d.date === today ? 'week-day today' : 'week-day'}
                  aria-label={`${fullDate(d.date)}: ${d.seconds ? duration(d.seconds) : 'нет занятий'}`}
                >
                  <b>
                    {weekdayShort(d.date)} {Number(d.date.slice(8))}
                  </b>
                  <Bar share={d.seconds / max} />
                  <span>{d.seconds ? duration(d.seconds) : '—'}</span>
                  <Chevron />
                </Link>
              ))}
            </Card>
          </Section>
          {week.by_tag.length > 0 && (
            <Section title="Время по тегам">
              <TagBars items={week.by_tag} total={week.total_seconds} />
            </Section>
          )}
        </>
      )}
    </Screen>
  )
}

const Bar = ({ share }: { share: number }) => (
  <span className="bar" aria-hidden="true">
    <span style={{ width: `${Math.min(100, share * 100)}%` }} />
  </span>
)

interface TagBarsProps {
  items: TagTime[]
  total: number
  /** Без обработчика строки не нажимаются: у недели нет фильтра по тегу. */
  onTag?: (tag: string) => void
}

function TagBars({ items, total, onTag }: TagBarsProps) {
  return (
    <Card className="tag-bars">
      {items.map(({ tag, seconds }) => {
        const content = (
          <>
            <span className="tag-bar-text">
              <b>{tagName(tag)}</b> <span>{duration(seconds)}</span>
            </span>
            <Bar share={total ? seconds / total : 0} />
          </>
        )
        return onTag ? (
          <button key={tag ?? ''} type="button" className="tag-bar" onClick={() => onTag(tag ?? '')}>
            {content}
          </button>
        ) : (
          <div key={tag ?? ''} className="tag-bar">
            {content}
          </div>
        )
      })}
    </Card>
  )
}
