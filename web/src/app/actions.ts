import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import { api, unwrap } from '../api/client'
import { dayQuery } from '../api/queries'
import type { Activity, ActivityStart, RecurringPatch, Task, TaskPatch } from '../api/types'
import { flushSaves } from '../lib/autosave'
import { ordinal } from '../lib/format'
import { haptic } from '../lib/telegram'
import { activityBanner, useUi } from './ui'

type Ui = ReturnType<typeof useUi>

const byId = (id: string) => ({ params: { path: { id } } })

function createActions(client: QueryClient, ui: Ui) {
  /** Выполняет действие: дописывает поля, показывает ошибку, обновляет данные. true — получилось. */
  async function run(action: () => Promise<unknown>): Promise<boolean> {
    try {
      await flushSaves()
      await action()
      return true
    } catch (error) {
      ui.showError(error)
      return false
    } finally {
      void client.invalidateQueries()
    }
  }

  /** Автосохранение: то же, но без ожидания других полей (иначе поле ждало бы само себя). */
  async function save(action: () => Promise<unknown>): Promise<void> {
    try {
      await action()
    } catch (error) {
      ui.showError(error)
    } finally {
      void client.invalidateQueries()
    }
  }

  const patchTask = async (id: string, body: TaskPatch) => {
    const task = await unwrap(api.PATCH('/tasks/{id}', { ...byId(id), body }))
    client.setQueryData(['task', id], task)
  }
  const patchRecurring = async (id: string, body: RecurringPatch) => {
    const recurring = await unwrap(api.PATCH('/recurring/{id}', { ...byId(id), body }))
    client.setQueryData(['recurring', id], recurring)
  }

  const actions = {
    run,

    start: (body: ActivityStart) =>
      run(async () => {
        const { paused } = await unwrap(api.POST('/activities/start', { body }))
        haptic()
        ui.setBanner(paused ? activityBanner(paused) : null)
      }),
    pause: (id: string) =>
      run(async () => {
        ui.setBanner(activityBanner(await unwrap(api.POST('/activities/{id}/pause', byId(id)))))
      }),
    finish: (id: string) =>
      run(async () => {
        ui.setBanner(activityBanner(await unwrap(api.POST('/activities/{id}/finish', byId(id)))))
        haptic()
      }),
    reopenActivity: (id: string) =>
      run(async () => {
        ui.setBanner(activityBanner(await unwrap(api.POST('/activities/{id}/reopen', byId(id)))))
      }),

    completeTask: (task: Task) =>
      run(async () => {
        await unwrap(api.POST('/tasks/{id}/complete', byId(task.id)))
        haptic()
        ui.setBanner(null)
        ui.showToast(`«${task.title}» выполнено`, () => void actions.reopenTask(task.id))
      }),
    reopenTask: (id: string) => run(() => unwrap(api.POST('/tasks/{id}/reopen', byId(id)))),
    patchTask: (id: string, body: TaskPatch) => run(() => patchTask(id, body)),
    saveTask: (id: string, body: TaskPatch) => save(() => patchTask(id, body)),
    /** Перенос в другой день или в копилку с возможностью отменить. */
    moveTask: (task: Task, date: string | null, text: string) =>
      run(async () => {
        await patchTask(task.id, { date })
        const { date: oldDate, time, duration_minutes } = task
        ui.showToast(text, () => void actions.patchTask(task.id, { date: oldDate, time, duration_minutes }))
      }),
    deleteTask: (id: string) =>
      run(async () => {
        await unwrap(api.DELETE('/tasks/{id}', byId(id)))
        client.removeQueries({ queryKey: ['task', id] })
        ui.showToast('Дело удалено', () => void run(() => unwrap(api.POST('/tasks/{id}/restore', byId(id)))))
      }),

    /** Галочка регулярного дела всегда добавляет подход. */
    addEntry: (recurringId: string, title: string, date: string) =>
      run(async () => {
        const entry = await unwrap(api.POST('/recurring/{id}/entries', { ...byId(recurringId), body: { date } }))
        haptic()
        ui.setBanner({ kind: 'entry', recurringId, title, entry })
        const day = await client.fetchQuery({ ...dayQuery(date), staleTime: 0 })
        const count = day.recurring.find((r) => r.recurring.id === recurringId)?.entries_count ?? 1
        if (count > 1) {
          ui.showToast(`${ordinal(count)} подход «${title}» отмечен`, () => void actions.deleteEntry(recurringId, entry.id))
        }
      }),
    deleteEntry: (recurringId: string, entryId: string) =>
      run(async () => {
        const path = { id: recurringId, entryId }
        await unwrap(api.DELETE('/recurring/{id}/entries/{entryId}', { params: { path } }))
        ui.setBanner(null)
        ui.hideToast()
      }),
    saveEntryComment: (recurringId: string, entryId: string, text: string) =>
      save(() =>
        unwrap(
          api.PATCH('/recurring/{id}/entries/{entryId}', {
            params: { path: { id: recurringId, entryId } },
            body: { comment: text.trim() || null },
          }),
        ),
      ),
    patchRecurring: (id: string, body: RecurringPatch) => run(() => patchRecurring(id, body)),
    saveRecurring: (id: string, body: RecurringPatch) => save(() => patchRecurring(id, body)),
    deleteRecurring: (id: string) =>
      run(async () => {
        await unwrap(api.DELETE('/recurring/{id}', byId(id)))
        client.removeQueries({ queryKey: ['recurring', id] })
        client.removeQueries({ queryKey: ['entries', id] })
        ui.showToast(
          'Регулярное дело удалено',
          () => void run(() => unwrap(api.POST('/recurring/{id}/restore', byId(id)))),
        )
      }),

    saveSegmentComment: (segmentId: string, text: string) =>
      save(() => unwrap(api.PATCH('/segments/{id}', { ...byId(segmentId), body: { comment: text.trim() || null } }))),

    save,
  }
  return actions
}

export type Actions = ReturnType<typeof createActions>

export function useActions(): Actions {
  const client = useQueryClient()
  const ui = useUi()
  const { setBanner, showToast, showError, hideToast } = ui
  // Действия зависят только от стабильных функций, но не от текущих тоста и плашки.
  return useMemo(
    () => createActions(client, { toast: null, banner: null, setBanner, showToast, showError, hideToast }),
    [client, setBanner, showToast, showError, hideToast],
  )
}

/** Последний отрезок занятия: к нему относится комментарий в плашке. */
export const lastSegment = (activity: Activity) =>
  activity.segments.reduce<Activity['segments'][number] | undefined>(
    (last, s) => (!last || Date.parse(s.started_at) > Date.parse(last.started_at) ? s : last),
    undefined,
  )
