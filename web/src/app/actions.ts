import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import { api, isNotFound, unwrap } from '../api/client'
import { activityQuery, dayQuery } from '../api/queries'
import type { Activity, ActivityStart, RecurringPatch, SegmentChange, Task, TaskPatch } from '../api/types'
import { flushSaves } from '../lib/autosave'
import { ordinal } from '../lib/format'
import { haptic } from '../lib/telegram'
import { activityBanner, lastSegment, useUi, type Banner } from './ui'

type Ui = Pick<ReturnType<typeof useUi>, 'setBanner' | 'showToast' | 'showError' | 'hideToast'>

const byId = (id: string) => ({ params: { path: { id } } })

function createActions(client: QueryClient, ui: Ui) {
  /** Выполняет действие: дописывает поля, показывает ошибку, обновляет данные. true — получилось. */
  async function run(action: () => Promise<unknown>): Promise<boolean> {
    try {
      if (!(await flushSaves())) {
        ui.showToast('Действие не выполнено: введённый текст ещё не сохранён. Попробуй ещё раз')
        return false
      }
      await action()
      return true
    } catch (error) {
      ui.showError(error)
      return false
    } finally {
      void client.invalidateQueries()
    }
  }

  /**
   * Автосохранение: не ждёт других полей (иначе поле ждало бы само себя).
   * Ошибку отдаёт полю: оно хранит текст и показывает, что он не записан.
   */
  async function save(action: () => Promise<unknown>): Promise<void> {
    await action()
    void client.invalidateQueries()
  }

  /** Убирает плашку, если она о том, чего больше нет. */
  const closeBanner = (isAbout: (b: Banner) => boolean) => ui.setBanner((b) => (b && isAbout(b) ? null : b))

  /** Обновляет занятие в плашке. Она комментирует его последний отрезок, поэтому без этого отрезка закрывается. */
  const updateBanner = (activityId: string, update: (activity: Activity) => Activity) =>
    ui.setBanner((b) => {
      if (!b || b.kind === 'entry' || b.activity.id !== activityId) return b
      const about = lastSegment(b.activity)
      const activity = update(b.activity)
      return about && !activity.segments.some((s) => s.id === about.id) ? null : { ...b, activity }
    })

  /** Кладёт занятие из ответа туда, где оно уже показано: в кэш и в плашку. */
  function applyActivity(activity: Activity): void {
    client.setQueryData(activityQuery(activity.id).queryKey, activity)
    updateBanner(activity.id, () => activity)
  }

  /** Учитывает ответ на правку отрезка вместе с задетыми отрезками других занятий. */
  function applyChange({ activity, trimmed }: SegmentChange): void {
    applyActivity(activity)
    for (const { activity_id, segment } of trimmed) {
      if (activity_id === activity.id) continue
      // Целиком накрытые отрезки сервер удаляет и отдаёт с нулевой длиной.
      const left = segment.started_at === segment.ended_at ? [] : [segment]
      updateBanner(activity_id, (a) => ({ ...a, segments: [...a.segments.filter((s) => s.id !== segment.id), ...left] }))
    }
  }

  /** Сохраняет комментарий с плашки или экрана; если комментировать уже нечего, плашка закрывается. */
  const saveComment = (action: () => Promise<unknown>, isAbout: (b: Banner) => boolean) =>
    save(action).catch((error: unknown) => {
      if (isNotFound(error)) {
        closeBanner(isAbout)
        ui.showToast('Комментарий не сохранён: запись уже удалена')
        void client.invalidateQueries()
      }
      throw error
    })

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
    applyChange,

    /** Удаляет отрезок; плашка о нём закрывается вместе с ним. */
    deleteSegment: async (activityId: string, segmentId: string) => {
      await unwrap(api.DELETE('/segments/{id}', byId(segmentId)))
      const without = (a: Activity) => ({ ...a, segments: a.segments.filter((s) => s.id !== segmentId) })
      client.setQueryData(activityQuery(activityId).queryKey, (a) => a && without(a))
      updateBanner(activityId, without)
    },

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
        const { date: oldDate, time, duration_minutes } = task
        // В копилке у дела нет ни времени, ни длительности.
        await patchTask(task.id, date === null ? { date, time: null, duration_minutes: null } : { date })
        ui.showToast(text, () => void actions.patchTask(task.id, { date: oldDate, time, duration_minutes }))
      }),
    deleteTask: (id: string) =>
      run(async () => {
        await unwrap(api.DELETE('/tasks/{id}', byId(id)))
        client.removeQueries({ queryKey: ['task', id] })
        ui.showToast('Дело удалено', () => void run(() => unwrap(api.POST('/tasks/{id}/restore', byId(id)))))
      }),

    /** Галочка регулярного дела всегда добавляет подход. */
    addEntry: async (recurringId: string, title: string, date: string) => {
      let entryId = ''
      const added = await run(async () => {
        const entry = await unwrap(api.POST('/recurring/{id}/entries', { ...byId(recurringId), body: { date } }))
        entryId = entry.id
        haptic()
        ui.setBanner({ kind: 'entry', recurringId, title, entry })
      })
      if (!added) return
      const undo = () => void actions.deleteEntry(recurringId, entryId)
      // Подход уже записан: если не вышло узнать его номер, это не ошибка отметки.
      const day = await client.fetchQuery({ ...dayQuery(date), staleTime: 0, retry: false }).catch(() => null)
      if (!day) {
        ui.showToast(`Подход «${title}» отмечен`, undo)
        return
      }
      const count = day.recurring.find((r) => r.recurring.id === recurringId)?.entries_count ?? 1
      if (count > 1) ui.showToast(`${ordinal(count)} подход «${title}» отмечен`, undo)
    },
    deleteEntry: (recurringId: string, entryId: string) =>
      run(async () => {
        const path = { id: recurringId, entryId }
        await unwrap(api.DELETE('/recurring/{id}/entries/{entryId}', { params: { path } }))
        ui.setBanner((b) => (b?.kind === 'entry' && b.entry.id === entryId ? null : b))
        ui.hideToast()
      }),
    saveEntryComment: (recurringId: string, entryId: string, text: string) => {
      const isAbout = (b: Banner) => b.kind === 'entry' && b.entry.id === entryId
      return saveComment(async () => {
        const entry = await unwrap(
          api.PATCH('/recurring/{id}/entries/{entryId}', {
            params: { path: { id: recurringId, entryId } },
            body: { comment: text.trim() || null },
          }),
        )
        ui.setBanner((b) => (b?.kind === 'entry' && isAbout(b) ? { ...b, entry } : b))
      }, isAbout)
    },
    patchRecurring: (id: string, body: RecurringPatch) => run(() => patchRecurring(id, body)),
    saveRecurring: (id: string, body: RecurringPatch) => save(() => patchRecurring(id, body)),
    deleteRecurring: (id: string) =>
      run(async () => {
        await unwrap(api.DELETE('/recurring/{id}', byId(id)))
        client.removeQueries({ queryKey: ['recurring', id] })
        client.removeQueries({ queryKey: ['entries', id] })
        closeBanner((b) => b.kind === 'entry' && b.recurringId === id)
        ui.showToast(
          'Регулярное дело удалено',
          () => void run(() => unwrap(api.POST('/recurring/{id}/restore', byId(id)))),
        )
      }),

    saveSegmentComment: (segmentId: string, text: string) =>
      saveComment(
        async () => {
          const body = { comment: text.trim() || null }
          const { activity } = await unwrap(api.PATCH('/segments/{id}', { ...byId(segmentId), body }))
          applyActivity(activity)
        },
        (b) => b.kind !== 'entry' && lastSegment(b.activity)?.id === segmentId,
      ),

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
    () => createActions(client, { setBanner, showToast, showError, hideToast }),
    [client, setBanner, showToast, showError, hideToast],
  )
}
