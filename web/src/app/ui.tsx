import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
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

interface Ui {
  toast: Toast | null
  banner: Banner | null
  setBanner(banner: Banner | null): void
  showToast(text: string, undo?: () => void): void
  showError(error: unknown): void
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
  const showError = useCallback((error: unknown) => showToast(errorText(error)), [showToast])
  const hideToast = useCallback(() => setToast(null), [])

  useEffect(() => {
    if (!toast) return
    const t = setTimeout(hideToast, TOAST_TIME)
    return () => clearTimeout(t)
  }, [toast, hideToast])

  const value = useMemo(
    () => ({ toast, banner, setBanner, showToast, showError, hideToast }),
    [toast, banner, showToast, showError, hideToast],
  )
  return <UiContext value={value}>{children}</UiContext>
}

export function useUi(): Ui {
  const ui = useContext(UiContext)
  if (!ui) throw new Error('useUi вызван вне UiProvider')
  return ui
}
