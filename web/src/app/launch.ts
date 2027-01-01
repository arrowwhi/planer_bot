import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { activityQuery, taskQuery } from '../api/queries'
import { dateIn } from '../lib/time'
import { lastSegment } from './actions'
import { useSession } from './session'

const UUID = /^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i

interface Launch {
  kind: 'task' | 'activity'
  id: string
  /** Ключ записи истории, с которой приложение открыли. */
  key: string
}

interface Target {
  /** Чем заменить адрес запуска: путь и параметры, которые надо добавить. */
  path: '/' | '/journal'
  params?: Record<string, string>
  /** Экран поверх него: «Назад» вернёт на `path`. */
  open?: string
}

const HOME: Target = { path: '/' }

function readLaunch({ pathname, search, key }: ReturnType<typeof useLocation>): Launch | null {
  if (pathname !== '/') return null
  const params = new URLSearchParams(search)
  for (const kind of ['task', 'activity'] as const) {
    const id = params.get(kind)
    if (id !== null) return { kind, id, key }
  }
  return null
}

async function resolve({ kind, id }: Launch, client: QueryClient, tz: string): Promise<Target> {
  if (!UUID.test(id)) return HOME
  if (kind === 'task') {
    await client.fetchQuery({ ...taskQuery(id), retry: false })
    return { ...HOME, open: `/task/${id}` }
  }
  const activity = await client.fetchQuery({ ...activityQuery(id), retry: false })
  const segment = lastSegment(activity)
  if (activity.state !== 'finished' || !segment) return HOME
  return { path: '/journal', params: { view: 'day', date: dateIn(Date.parse(segment.started_at), tz) } }
}

/**
 * Параметры запуска из бота: `/?task=<id>` и `/?activity=<id>`. Срабатывают один раз, при открытии
 * приложения. Если запись не нашлась, открывается «Сегодня» без сообщения об ошибке.
 * Возвращает true, пока решается, какой экран показать.
 */
export function useLaunchParams(): boolean {
  const location = useLocation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { tz } = useSession()
  const [launch] = useState(() => readLaunch(location))
  const pending = launch !== null && launch.key === location.key
  const { search, hash } = location

  useEffect(() => {
    if (!pending) return
    let stale = false
    void resolve(launch, client, tz)
      .catch(() => HOME)
      .then(({ path, params, open }) => {
        if (stale) return
        const next = new URLSearchParams(search)
        for (const name of ['task', 'activity', 'date', 'tag']) next.delete(name)
        for (const [name, value] of Object.entries(params ?? {})) next.set(name, value)
        void navigate({ pathname: path, search: next.toString(), hash }, { replace: true })
        if (open) void navigate(open)
      })
    return () => {
      stale = true
    }
  }, [pending, launch, client, tz, search, hash, navigate])

  return pending
}
