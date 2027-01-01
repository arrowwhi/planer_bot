import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, unwrap } from '../api/client'
import { activitiesQuery, journalDayQuery } from '../api/queries'
import type { Activity } from '../api/types'
import { useActions } from '../app/actions'
import { useGoBack } from '../app/navigation'
import { useSession } from '../app/session'
import { useOverlapGuard } from '../components/OverlapDialog'
import { Card, EmptyCard, QueryState, Screen, Section } from '../components/Screen'
import { FieldRow, Picker, SelectOverlay } from '../components/fields'
import { serverNow } from '../lib/clock'
import { capitalize, fullDate, moment } from '../lib/format'
import { fromLocalInput, isDate, toLocalInput } from '../lib/time'

const HALF_HOUR = 30 * 60_000

/** Занятия дня первыми, затем остальные, каждое один раз. */
function mergeActivities(day: Activity[], recent: Activity[]): Activity[] {
  const byId = new Map([...day, ...recent].map((a) => [a.id, a]))
  return [...byId.values()]
}

export function NewSegmentScreen() {
  const { tz, today } = useSession()
  const [params] = useSearchParams()
  const dateParam = params.get('date')
  const date = isDate(dateParam) ? dateParam : today
  const goBack = useGoBack()
  const actions = useActions()
  const { attempt, dialog } = useOverlapGuard()
  const day = useQuery(journalDayQuery(date, undefined, false))
  const recent = useQuery(activitiesQuery)

  const [range, setRange] = useState(() => {
    const end = date === today ? serverNow() : fromLocalInput(`${date}T12:30`, tz)
    return { start: toLocalInput(end - HALF_HOUR, tz), end: toLocalInput(end, tz) }
  })
  const [chosen, setChosen] = useState('')
  const [comment, setComment] = useState('')
  const [now] = useState(serverNow)

  const error = day.error ?? recent.error
  if (!day.data || !recent.data) {
    return (
      <Screen title="Новый отрезок">
        <QueryState
          error={error}
          onRetry={() => {
            void day.refetch()
            void recent.refetch()
          }}
        />
      </Screen>
    )
  }

  const activities = mergeActivities(day.data.activities, recent.data)
  const activity = activities.find((a) => a.id === chosen) ?? activities[0]
  const start = fromLocalInput(range.start, tz)
  const end = fromLocalInput(range.end, tz)

  const add = () =>
    void attempt({ start, end }, async (on_overlap) => {
      const change = await unwrap(
        api.POST('/activities/{id}/segments', {
          params: { path: { id: activity!.id }, query: { on_overlap } },
          body: {
            started_at: new Date(start).toISOString(),
            ended_at: new Date(end).toISOString(),
            comment: comment.trim() || null,
          },
        }),
      )
      actions.applyChange(change)
      goBack()
    })

  return (
    <Screen title="Новый отрезок" subtitle={fullDate(date)}>
      {activity ? (
        <>
          <Section
            title="Занятие"
            hint="Отрезок добавляется к занятию, которое уже было. Новое занятие начинается с вкладки «Сегодня»"
          >
            <Card>
              <FieldRow title={activity.title} note={describe(activity)}>
                <SelectOverlay
                  label="Занятие"
                  value={activity.id}
                  options={activities.map((a) => [a.id, `${a.title}${lastUsed(a)}`] as const)}
                  onChange={setChosen}
                />
              </FieldRow>
            </Card>
          </Section>
          <Section title="Время">
            <Card>
              {(['start', 'end'] as const).map((key) => (
                <FieldRow
                  key={key}
                  title={key === 'start' ? 'Начало' : 'Конец'}
                  value={moment(key === 'start' ? start : end, tz, today)}
                >
                  <Picker
                    type="datetime-local"
                    label={key === 'start' ? 'Начало' : 'Конец'}
                    value={range[key]}
                    max={toLocalInput(now, tz)}
                    onCommit={(value) => setRange((r) => ({ ...r, [key]: value }))}
                  />
                </FieldRow>
              ))}
            </Card>
            {end <= start && <p className="hint warn">Конец должен быть позже начала</p>}
          </Section>
          <Section title="Комментарий">
            <textarea
              className="input"
              rows={1}
              aria-label="Комментарий"
              placeholder="Комментарий к подходу"
              value={comment}
              onChange={(e) => setComment(e.target.value)}
            />
          </Section>
          <button type="button" className="button accent" disabled={end <= start} onClick={add}>
            Добавить
          </button>
        </>
      ) : (
        <EmptyCard
          title="Занятий ещё не было"
          text="Отрезок добавляется только к занятию, которое уже было. Сначала начни занятие на вкладке «Сегодня»"
        />
      )}
      {dialog}
    </Screen>
  )

  function lastUsed(a: Activity): string {
    const last = a.segments.at(-1)
    return last ? ` · ${moment(Date.parse(last.started_at), tz, today)}` : ''
  }

  function describe(a: Activity): string {
    return capitalize([a.tags.map((t) => `#${t}`).join(' '), lastUsed(a).slice(3)].filter(Boolean).join(' · '))
  }
}
