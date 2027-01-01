import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { dayQuery } from '../api/queries'
import type { Activity, RecurringDay, Task } from '../api/types'
import { useActions } from '../app/actions'
import { useParamsState } from '../app/navigation'
import { useSession } from '../app/session'
import { lastSegment, useUi } from '../app/ui'
import { BannerCard } from '../components/BannerCard'
import { NowCard } from '../components/NowCard'
import { QuickInput } from '../components/QuickInput'
import { Arrows, Card, EmptyCard, QueryState, Screen, Section } from '../components/Screen'
import { CheckButton, FilterBar, Row, RunButton, Tags } from '../components/rows'
import { dayTitle, duration, fullDate, minutesLabel, sessions, since, timeRange } from '../lib/format'
import { addDays, isDate } from '../lib/time'

/** Куда ведёт нажатие на строку занятия: в карточку дела, а без дела — в последний отрезок. */
function activityLink(activity: Activity): string | undefined {
  if (activity.task_id) return `/task/${activity.task_id}`
  if (activity.recurring_id) return `/recurring/${activity.recurring_id}`
  const segment = lastSegment(activity)
  return segment && `/segment/${activity.id}/${segment.id}`
}

export function TodayScreen() {
  const { today, current } = useSession()
  const ui = useUi()
  const [params, update] = useParamsState()
  const dateParam = params.get('date')
  const date = isDate(dateParam) ? dateParam : today
  const isToday = date === today
  const tag = params.get('tag') || undefined
  const query = useQuery(dayQuery(isToday ? 'today' : date, tag))
  const day = query.data
  const setTag = (next: string | undefined) => update({ tag: next })
  const go = (next: string) => update({ date: next === today ? undefined : next })

  // Плашка подхода показывается на том дне, где его отметили, остальные — только на сегодняшнем.
  const bannerDate = ui.banner?.kind === 'entry' ? ui.banner.entry.date : today
  const banner = bannerDate === date ? ui.banner : null
  // Занятие из плашки не повторяем в списке под ней.
  const bannerActivity = banner && banner.kind !== 'entry' ? banner.activity.id : null
  const paused = day?.paused.filter((a) => a.id !== bannerActivity) ?? []

  return (
    <Screen
      title={dayTitle(date, today)}
      subtitle={fullDate(date)}
      aside={<Arrows unit="day" onPrev={() => go(addDays(date, -1))} onNext={() => go(addDays(date, 1))} />}
      dock={<QuickInput context="today" />}
    >
      {!isToday && (
        <button type="button" className="text-button to-today" onClick={() => go(today)}>
          Вернуться к сегодня
        </button>
      )}
      {tag && (
        <FilterBar
          tag={tag}
          text={day && `показано ${day.counts.shown} из ${day.counts.total} · нажми на тег в любой строке`}
          onClear={() => setTag(undefined)}
        />
      )}
      {day?.current && <NowCard activity={day.current} />}
      {isToday && !current && !banner && (
        <Link to="/start" className="start-big">
          Начать занятие
        </Link>
      )}
      {banner && <BannerCard banner={banner} />}
      {!day ? (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <>
          {paused.length > 0 && (
            <Section title="На паузе">
              <Card>
                {paused.map((a) => (
                  <PausedRow key={a.id} activity={a} onTag={setTag} />
                ))}
              </Card>
            </Section>
          )}
          {day.timed.length > 0 && (
            <Section title="По времени">
              <Card>
                {day.timed.map((t) => (
                  <TaskRow key={t.id} task={t} onTag={setTag} />
                ))}
              </Card>
            </Section>
          )}
          {day.tasks.length > 0 && (
            <Section title={isToday ? 'На сегодня' : 'На весь день'}>
              <Card>
                {day.tasks.map((t) => (
                  <TaskRow key={t.id} task={t} onTag={setTag} />
                ))}
              </Card>
            </Section>
          )}
          {!tag && !day.timed.length && !day.tasks.length && (
            <EmptyCard
              title={isToday ? 'На сегодня дел нет' : 'На этот день дел нет'}
              text="Добавь дело строкой внизу или возьми из копилки"
            />
          )}
          {(day.recurring.length > 0 || !tag) && (
            <Section
              title="Регулярные"
              action={
                <Link to="/recurring/new" className="section-action">
                  + Добавить
                </Link>
              }
            >
              {day.recurring.length > 0 && (
                <Card>
                  {day.recurring.map((r) => (
                    <RecurringRow key={r.recurring.id} row={r} date={date} isToday={isToday} onTag={setTag} />
                  ))}
                </Card>
              )}
            </Section>
          )}
        </>
      )}
    </Screen>
  )
}

type OnTag = (tag: string) => void

function PausedRow({ activity, onTag }: { activity: Activity; onTag: OnTag }) {
  const actions = useActions()
  const { today } = useSession()
  const { title, paused_since, total_seconds, last_comment } = activity
  const note = [
    `на паузе${paused_since ? ` ${since(paused_since, today)}` : ''}`,
    duration(total_seconds),
    last_comment && `«${last_comment}»`,
  ]
  return (
    <Row
      title={title}
      to={activityLink(activity)}
      note={<div className="row-note">{note.filter(Boolean).join(' · ')}</div>}
      before={<RunButton title={title} onClick={() => void actions.start({ activity_id: activity.id })} />}
      after={<CheckButton label={`Завершить занятие: ${title}`} onClick={() => void actions.finish(activity.id)} />}
    >
      <Tags tags={activity.tags} onTag={onTag} />
    </Row>
  )
}

function TaskRow({ task, onTag }: { task: Task; onTag: OnTag }) {
  const actions = useActions()
  const { current } = useSession()
  const running = current?.task_id === task.id ? current : null
  const done = task.status === 'done'
  return (
    <Row
      title={task.title}
      muted={done}
      to={`/task/${task.id}`}
      overline={task.time && timeRange(task.time, task.duration_minutes)}
      note={
        !done && (
          <>
            {task.effective_remind_minutes && (
              <div className="row-note">напомнить за {minutesLabel(task.effective_remind_minutes)}</div>
            )}
            {task.carried_days > 0 && (
              <div className="row-note strong warn">перенесено, {task.carried_days + 1}-й день</div>
            )}
          </>
        )
      }
      before={
        running ? (
          <RunButton title={task.title} mode="pause" onClick={() => void actions.pause(running.id)} />
        ) : (
          <RunButton title={task.title} onClick={() => void actions.start({ task_id: task.id })} />
        )
      }
      after={
        <CheckButton
          label={`${done ? 'Снять отметку' : 'Выполнено'}: ${task.title}`}
          checked={done}
          onClick={() => void (done ? actions.reopenTask(task.id) : actions.completeTask(task))}
        />
      }
    >
      <Tags tags={task.tags} onTag={onTag} />
    </Row>
  )
}

interface RecurringRowProps {
  row: RecurringDay
  date: string
  isToday: boolean
  onTag: OnTag
}

function RecurringRow({ row, date, isToday, onTag }: RecurringRowProps) {
  const actions = useActions()
  const { current } = useSession()
  const { id, title, tags } = row.recurring
  const running = current?.recurring_id === id ? current : null
  const count = row.entries_count
  const note = [`${isToday ? 'сегодня ' : ''}${sessions(count)}`, row.seconds > 0 && duration(row.seconds)]
  return (
    <Row
      title={title}
      to={`/recurring/${id}`}
      note={count > 0 && <div className="row-note">{note.filter(Boolean).join(' · ')}</div>}
      before={
        running ? (
          <RunButton title={title} mode="stop" onClick={() => void actions.finish(running.id)} />
        ) : (
          <RunButton title={title} onClick={() => void actions.start({ recurring_id: id })} />
        )
      }
      after={
        <CheckButton
          label={`Отметить подход: ${title}`}
          checked={count > 0}
          onClick={() => void actions.addEntry(id, title, date)}
        />
      }
    >
      <Tags tags={tags} onTag={onTag} />
    </Row>
  )
}
