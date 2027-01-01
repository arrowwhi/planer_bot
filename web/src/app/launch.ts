import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { errorText, isNotFound } from '../api/client'
import { activityQuery, taskQuery } from '../api/queries'
import { dateIn } from '../lib/time'
import { useSession } from './session'
import { lastSegment, useUi } from './ui'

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
    try {
      await client.fetchQuery({ ...taskQuery(id), retry: false })
    } catch (error) {
      // При сбое связи открываем карточку всё равно: на ней есть ошибка и «Повторить».
      if (isNotFound(error)) return HOME
    }
    return { ...HOME, open: `/task/${id}` }
  }
  const activity = await client.fetchQuery({
    ...activityQuery(id),
    retry: (count, error) => !isNotFound(error) && count < 2,
    retryDelay: 500,
  })
  // Сюда ведёт кнопка «Указать другое время» из сообщения о забытом таймере.
  const running = activity.segments.find((s) => s.ended_at === null)
  if (running) return { ...HOME, open: `/segment/${id}/${running.id}` }
  const segment = lastSegment(activity)
  if (activity.state !== 'finished' || !segment) return HOME
  return { path: '/journal', params: { view: 'day', date: dateIn(Date.parse(segment.started_at), tz) } }
}

/**
 * Параметры запуска из бота: `/?task=<id>` и `/?activity=<id>`. Срабатывают один раз, при открытии
 * приложения. Если запись не нашлась, открывается «Сегодня» без сообщения об ошибке; о сбое связи говорим.
 * Возвращает true, пока решается, какой экран показать.
 */
export function useLaunchParams(): boolean {
  const location = useLocation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { tz } = useSession()
  const { showToast } = useUi()
  const [launch] = useState(() => readLaunch(location))
  const pending = launch !== null && launch.key === location.key
  const { search, hash } = location

  useEffect(() => {
    if (!pending) return
    let stale = false
    void resolve(launch, client, tz)
      .catch((error: unknown) => {
        if (!stale && !isNotFound(error)) showToast(`Не получилось открыть занятие. ${errorText(error)}`)
        return HOME
      })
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
  }, [pending, launch, client, tz, search, hash, navigate, showToast])

  return pending
}
