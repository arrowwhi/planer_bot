import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { suggestQuery } from '../api/queries'
import type { ActivityStart, ActivitySuggestions, DayView, SuggestionItem } from '../api/types'
import { useActions } from '../app/actions'
import { useSession } from '../app/session'
import { useUi } from '../app/ui'
import { Card, QueryState, Screen, Section } from '../components/Screen'
import { Row, Tags } from '../components/rows'
import { PlayIcon } from '../components/icons'
import { dayMonth, duration, relativeDay, sessions, since, timeRange } from '../lib/format'
import { useDebounced } from '../lib/useDebounced'

const SECTIONS = [
  ['paused', 'На паузе'],
  ['today', 'Сегодня'],
  ['backlog', 'Копилка'],
  ['history', 'Раньше'],
] as const satisfies readonly (readonly [keyof ActivitySuggestions, string])[]

const flatten = (s: ActivitySuggestions) => SECTIONS.flatMap(([key]) => s[key])

function startBody(item: SuggestionItem): ActivityStart {
  if (item.id) {
    if (item.kind === 'activity') return { activity_id: item.id }
    if (item.kind === 'task') return { task_id: item.id }
    if (item.kind === 'recurring') return { recurring_id: item.id }
  }
  // Занятие из «Раньше» начинается заново, но с прежними тегами.
  return { title: item.title, tags: item.tags }
}

export function StartScreen() {
  const { current } = useSession()
  const actions = useActions()
  const { showError } = useUi()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const typed = text.trim()
  const debounced = useDebounced(typed, 200)
  // Очищенное поле сразу возвращает обычный список.
  const query = useQuery(suggestQuery(typed && debounced))
  const first = typed && query.data ? flatten(query.data)[0] : undefined

  const start = async (body: ActivityStart) => {
    if (busy) return
    setBusy(true)
    if (await actions.start(body)) navigate('/', { replace: true })
    else setBusy(false)
  }

  /** «Ввод» запускает первое совпадение именно для текущего текста, даже если список ещё не обновился. */
  const submit = async () => {
    if (!typed) return
    try {
      const found = flatten(await client.fetchQuery({ ...suggestQuery(typed), staleTime: 5000 }))[0]
      await start(found ? startBody(found) : { title: typed })
    } catch (error) {
      showError(error)
    }
  }

  return (
    <Screen
      title="Начать занятие"
      subtitle={current ? `«${current.title}» ${current.recurring_id ? 'завершится сам' : 'встанет на паузу сам'}` : undefined}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <input
          className="input"
          aria-label="Найти или вписать новое"
          placeholder="Найти или вписать новое"
          autoFocus
          autoComplete="off"
          enterKeyHint="go"
          maxLength={200}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      </form>
      {!query.data ? (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        SECTIONS.map(([key, title]) => {
          const items = query.data[key]
          const rest = items[0] === first ? items.slice(1) : items
          if (!items.length) return null
          return (
            <Section key={key} title={title}>
              {first && items[0] === first && (
                <Card className="first-match">
                  <SuggestionRow item={first} first onStart={start} />
                </Card>
              )}
              {rest.length > 0 && (
                <Card>
                  {rest.map((item) => (
                    <SuggestionRow key={item.id ?? item.title} item={item} onStart={start} />
                  ))}
                </Card>
              )}
            </Section>
          )
        })
      )}
      {typed && (
        <>
          <Section title="Новое">
            <Card>
              <Row
                title={`Создать «${typed}»`}
                onClick={() => void start({ title: typed })}
                note={<div className="row-note">только по нажатию на эту строку</div>}
                before={<span className="plus">+</span>}
              />
            </Card>
          </Section>
          <p className="hint">
            Кнопка «Ввод» на клавиатуре запускает первое совпадение. Если совпадений нет, она создаёт новое занятие.
          </p>
        </>
      )}
    </Screen>
  )
}

interface SuggestionRowProps {
  item: SuggestionItem
  first?: boolean
  onStart: (body: ActivityStart) => void
}

function SuggestionRow({ item, first, onStart }: SuggestionRowProps) {
  const { today, day } = useSession()
  const { overline, note } = describe(item, today, day)
  return (
    <Row
      title={item.title}
      onClick={() => onStart(startBody(item))}
      overline={overline}
      note={note && <div className="row-note">{note}</div>}
      before={
        <span className="run">
          <span className="run-dot">
            <PlayIcon />
          </span>
        </span>
      }
      after={after(item, first)}
    >
      {item.kind !== 'activity' && <Tags tags={item.tags} />}
    </Row>
  )
}

function after(item: SuggestionItem, first?: boolean): ReactNode {
  if (first) return <span className="enter-mark">Ввод</span>
  if (item.kind === 'activity') return <span className="row-aside">{duration(item.total_seconds ?? 0)}</span>
  return null
}

/** В подсказках нет длительности дела и числа подходов — берём их из сегодняшнего дня. */
function describe(item: SuggestionItem, today: string, day?: DayView): { overline?: string; note?: string } {
  const join = (...parts: (string | false | null | undefined)[]) => parts.filter(Boolean).join(' · ')
  switch (item.kind) {
    case 'activity':
      return { note: join(item.paused_since && since(item.paused_since, today), item.last_comment && `«${item.last_comment}»`) }
    case 'task': {
      const task = day?.timed.find((t) => t.id === item.id)
      return { overline: item.time ? timeRange(item.time, task?.duration_minutes) : undefined }
    }
    case 'recurring': {
      const count = day?.recurring.find((r) => r.recurring.id === item.id)?.entries_count
      return { note: join('регулярное', !!count && `сегодня ${sessions(count)}`) }
    }
    case 'history':
      return {
        note: join(
          item.last_used && (relativeDay(item.last_used, today) ?? dayMonth(item.last_used)),
          !!item.typical_seconds && `обычно ${duration(item.typical_seconds)}`,
        ),
      }
  }
}
