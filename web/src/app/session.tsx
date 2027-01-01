import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useMemo, type ReactNode } from 'react'
import { ApiError } from '../api/client'
import { dayQuery, meQuery } from '../api/queries'
import type { Activity, DayView, Settings } from '../api/types'
import { useNow } from '../lib/clock'
import { useInitData } from '../lib/telegram'
import { dateIn } from '../lib/time'

interface Session {
  settings: Settings
  tz: string
  /** Сегодняшняя дата в поясе пользователя. */
  today: string
  /** Сегодняшний день без фильтра: нужен, чтобы знать, что идёт сейчас, на любом экране. */
  day: DayView | undefined
  current: Activity | null
}

const SessionContext = createContext<Session | null>(null)

function FullScreenNote({ title, text, onRetry }: { title: string; text: string; onRetry?: () => void }) {
  return (
    <div className="full-note">
      <h1>{title}</h1>
      <p>{text}</p>
      {onRetry && (
        <button type="button" className="button accent" onClick={onRetry}>
          Повторить
        </button>
      )}
    </div>
  )
}

/** Загружает пользователя и часы сервера до показа экранов. */
export function SessionProvider({ children }: { children: ReactNode }) {
  const me = useQuery(meQuery)
  const day = useQuery(dayQuery('today'))
  const now = useNow(1000 * 30)
  const settings = me.data?.settings
  const date = settings && dateIn(now, settings.timezone)

  const client = useQueryClient()
  const initData = useInitData()
  // Данные для входа могли появиться позже первого запроса.
  useEffect(() => {
    if (initData) void client.refetchQueries({ predicate: (q) => q.state.status === 'error' })
  }, [client, initData])

  const session = useMemo(
    () =>
      settings && date
        ? { settings, tz: settings.timezone, today: date, day: day.data, current: day.data?.current ?? null }
        : null,
    [settings, date, day.data],
  )

  if (me.error instanceof ApiError && (me.error.status === 401 || me.error.status === 403)) {
    return (
      <FullScreenNote
        title="Нет доступа"
        text="Открой приложение из Telegram"
        onRetry={() => void client.refetchQueries({ type: 'active' })}
      />
    )
  }
  if (me.isError && !session) {
    return (
      <FullScreenNote title="Не получилось загрузить" text="Проверь связь и попробуй ещё раз" onRetry={() => void me.refetch()} />
    )
  }
  if (!session || day.isPending) return <div className="app" aria-busy="true" />
  return <SessionContext value={session}>{children}</SessionContext>
}

export function useSession(): Session {
  const session = useContext(SessionContext)
  if (!session) throw new Error('useSession вызван вне SessionProvider')
  return session
}
