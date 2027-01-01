import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import type { SegmentConflict } from '../api/types'
import { useActions } from '../app/actions'
import { useSession } from '../app/session'
import { timeIn } from '../lib/time'

interface Pending {
  conflicts: SegmentConflict[]
  retry: () => Promise<unknown>
}

/**
 * Запросы, которые могут задеть чужие отрезки. При ответе 409 спрашивает подтверждение
 * и повторяет тот же запрос с `on_overlap=trim`.
 */
export function useOverlapGuard() {
  const { run } = useActions()
  const [pending, setPending] = useState<Pending | null>(null)

  const attempt = (request: (onOverlap: 'reject' | 'trim') => Promise<unknown>) =>
    run(async () => {
      try {
        await request('reject')
      } catch (error) {
        const conflicts = error instanceof ApiError ? error.conflicts : null
        if (!conflicts) throw error
        setPending({ conflicts, retry: () => run(() => request('trim')) })
      }
    })

  const dialog = pending && (
    <OverlapDialog
      conflicts={pending.conflicts}
      onCancel={() => setPending(null)}
      onConfirm={() => {
        setPending(null)
        void pending.retry()
      }}
    />
  )
  return { attempt, dialog }
}

interface DialogProps {
  conflicts: SegmentConflict[]
  onConfirm: () => void
  onCancel: () => void
}

function OverlapDialog({ conflicts, onConfirm, onCancel }: DialogProps) {
  const { tz } = useSession()
  const dialog = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const before = document.activeElement
    dialog.current?.focus()
    return () => {
      if (before instanceof HTMLElement) before.focus()
    }
  }, [])

  return (
    <div className="dialog-backdrop" onClick={onCancel}>
      <div
        ref={dialog}
        role="dialog"
        aria-modal="true"
        aria-labelledby="overlap-title"
        tabIndex={-1}
        className="dialog"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Escape') onCancel()
        }}
      >
        <h2 id="overlap-title">Отрезок пересекается с другими</h2>
        <ul>
          {conflicts.map(({ segment: s, activity_title }) => (
            <li key={s.id}>
              «{activity_title}» {timeIn(Date.parse(s.started_at), tz)}–
              {s.ended_at ? timeIn(Date.parse(s.ended_at), tz) : 'сейчас'} будет укорочен
            </li>
          ))}
        </ul>
        <button type="button" className="button accent" onClick={onConfirm}>
          Укоротить и сохранить
        </button>
        <button type="button" className="button outline" onClick={onCancel}>
          Отмена
        </button>
      </div>
    </div>
  )
}
