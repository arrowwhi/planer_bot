import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { syncServerTime } from '../lib/clock'
import { api, unwrap } from './client'
import type { Task } from './types'

const MINUTE = 60_000

export const meQuery = queryOptions({ queryKey: ['me'], queryFn: () => unwrap(api.GET('/me')) })

/** `date` — дата или слово today: сервер сам решает, какой сейчас день у пользователя. */
export const dayQuery = (date: string, tag?: string) =>
  queryOptions({
    queryKey: ['day', date, tag ?? null],
    queryFn: async () => {
      const day = await unwrap(api.GET('/days/{date}', { params: { path: { date }, query: { tag } } }))
      syncServerTime(day.server_time)
      return day
    },
    refetchInterval: date === 'today' ? MINUTE : false,
    // При смене фильтра старые строки остаются до прихода новых, при смене дня — нет.
    placeholderData: (previous, query) => (query?.queryKey[1] === date ? previous : undefined),
  })

export const backlogQuery = (tag?: string) =>
  queryOptions({
    queryKey: ['backlog', tag ?? null],
    queryFn: async () => {
      const items: Task[] = []
      let cursor: string | undefined
      do {
        const query = { backlog: true, status: 'open' as const, tag, limit: 200, cursor }
        const page = await unwrap(api.GET('/tasks', { params: { query } }))
        items.push(...page.items)
        cursor = page.next_cursor ?? undefined
      } while (cursor)
      return items
    },
    placeholderData: (previous) => previous,
  })

export const taskQuery = (id: string) =>
  queryOptions({
    queryKey: ['task', id],
    queryFn: () => unwrap(api.GET('/tasks/{id}', { params: { path: { id } } })),
  })

export const recurringListQuery = queryOptions({
  queryKey: ['recurring'],
  queryFn: async () => (await unwrap(api.GET('/recurring'))).items,
})

export const recurringQuery = (id: string) =>
  queryOptions({
    queryKey: ['recurring', id],
    queryFn: () => unwrap(api.GET('/recurring/{id}', { params: { path: { id } } })),
  })

export const entriesQuery = (id: string) =>
  infiniteQueryOptions({
    queryKey: ['entries', id],
    queryFn: ({ pageParam: cursor }) =>
      unwrap(api.GET('/recurring/{id}/entries', { params: { path: { id }, query: { limit: 30, cursor } } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  })

export const activityQuery = (id: string) =>
  queryOptions({
    queryKey: ['activity', id],
    queryFn: () => unwrap(api.GET('/activities/{id}', { params: { path: { id } } })),
  })

export const activitiesQuery = queryOptions({
  queryKey: ['activities'],
  queryFn: async () => (await unwrap(api.GET('/activities', { params: { query: { limit: 100 } } }))).items,
})

export const suggestQuery = (q: string) =>
  queryOptions({
    queryKey: ['suggest', q],
    queryFn: () => unwrap(api.GET('/activities/suggest', { params: { query: { q: q || undefined } } })),
    placeholderData: (previous) => previous,
  })

export const journalDayQuery = (date: string, tag: string | undefined, live: boolean) =>
  queryOptions({
    queryKey: ['journal', 'day', date, tag ?? null],
    queryFn: () => unwrap(api.GET('/journal/day', { params: { query: { date, tag } } })),
    refetchInterval: live ? MINUTE : false,
    placeholderData: (previous, query) => (query?.queryKey[2] === date ? previous : undefined),
  })

export const journalWeekQuery = (date: string) =>
  queryOptions({
    queryKey: ['journal', 'week', date],
    queryFn: () => unwrap(api.GET('/journal/week', { params: { query: { date } } })),
  })

export const tagsQuery = queryOptions({
  queryKey: ['tags'],
  queryFn: async () => (await unwrap(api.GET('/tags'))).items,
})
