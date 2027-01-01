import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { errorText } from '../api/client'
import type { Activity, RecurringEntry } from '../api/types'

const TOAST_TIME = 6000

export interface Toast {
  id: number
  text: string
  undo?: () => void
}

/** Плашка вверху «Сегодня» после паузы, завершения или галочки регулярного дела. */
export type Banner =
  | { kind: 'paused' | 'finished'; activity: Activity }
  | { kind: 'entry'; recurringId: string; title: string; entry: RecurringEntry }

/** Сервер может завершить занятие вместо паузы, поэтому вид плашки определяется состоянием. */
export const activityBanner = (activity: Activity): Banner => ({
  kind: activity.state === 'finished' ? 'finished' : 'paused',
  activity,
})

/** Последний отрезок занятия: к нему относится комментарий в плашке. */
export const lastSegment = (activity: Activity) =>
  activity.segments.reduce<Activity['segments'][number] | undefined>(
    (last, s) => (!last || Date.parse(s.started_at) > Date.parse(last.started_at) ? s : last),
    undefined,
  )

interface Ui {
  toast: Toast | null
  banner: Banner | null
  setBanner: Dispatch<SetStateAction<Banner | null>>
  showToast(text: string, undo?: () => void): void
  showError(error: unknown): void
  /** Второстепенное сообщение: не закрывает тост с кнопкой «Отменить». */
  showNotice(text: string): void
  hideToast(): void
}

const UiContext = createContext<Ui | null>(null)

export function UiProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<Toast | null>(null)
  const [banner, setBanner] = useState<Banner | null>(null)
  const nextId = useRef(0)

  const showToast = useCallback((text: string, undo?: () => void) => {
    nextId.current += 1
    setToast({ id: nextId.current, text, undo })
  }, [])
  const showNotice = useCallback((text: string) => {
    nextId.current += 1
    const id = nextId.current
    setToast((shown) => (shown?.undo ? shown : { id, text }))
  }, [])
  const showError = useCallback((error: unknown) => showToast(errorText(error)), [showToast])
  const hideToast = useCallback(() => setToast(null), [])

  useEffect(() => {
    if (!toast) return
    const t = setTimeout(hideToast, TOAST_TIME)
    return () => clearTimeout(t)
  }, [toast, hideToast])

  const value = useMemo(
    () => ({ toast, banner, setBanner, showToast, showError, showNotice, hideToast }),
    [toast, banner, showToast, showError, showNotice, hideToast],
  )
  return <UiContext value={value}>{children}</UiContext>
}

export function useUi(): Ui {
  const ui = useContext(UiContext)
  if (!ui) throw new Error('useUi вызван вне UiProvider')
  return ui
}
