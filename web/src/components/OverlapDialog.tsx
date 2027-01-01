import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import type { SegmentConflict } from '../api/types'
import { useActions } from '../app/actions'
import { useSession } from '../app/session'
import { remainder, type Interval } from '../lib/overlap'
import { timeIn } from '../lib/time'

interface Pending {
  conflicts: SegmentConflict[]
  /** Границы сохраняемого отрезка: по ним видно, что станет с остальными. */
  taken: Interval
  retry: () => Promise<unknown>
}

/**
 * Запросы, которые могут задеть чужие отрезки. При ответе 409 спрашивает подтверждение
 * и повторяет тот же запрос с `on_overlap=trim`.
 */
export function useOverlapGuard() {
  const { run } = useActions()
  const [pending, setPending] = useState<Pending | null>(null)

  const attempt = (taken: Interval, request: (onOverlap: 'reject' | 'trim') => Promise<unknown>) =>
    run(async () => {
      try {
        await request('reject')
      } catch (error) {
        const conflicts = error instanceof ApiError ? error.conflicts : null
        if (!conflicts) throw error
        setPending({ conflicts, taken, retry: () => run(() => request('trim')) })
      }
    })

  const dialog = pending && (
    <OverlapDialog
      conflicts={pending.conflicts}
      taken={pending.taken}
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
  taken: Interval
  onConfirm: () => void
  onCancel: () => void
}

function OverlapDialog({ conflicts, taken, onConfirm, onCancel }: DialogProps) {
  const { tz } = useSession()
  const dialog = useRef<HTMLDivElement>(null)
  const range = ({ start, end }: Interval) => `${timeIn(start, tz)}–${end === null ? 'сейчас' : timeIn(end, tz)}`
  const changes = conflicts.map(({ segment: s, activity_title }) => {
    const interval = { start: Date.parse(s.started_at), end: s.ended_at ? Date.parse(s.ended_at) : null }
    const parts = remainder(interval, taken)
    const outcome =
      parts.length === 0
        ? `будет удалён${s.comment ? ' вместе с комментарием' : ''}`
        : `будет ${parts.length === 1 ? 'укорочен до' : 'разделён на'} ${parts.map(range).join(' и ')}`
    return { id: s.id, parts, text: `«${activity_title}» ${range(interval)} ${outcome}` }
  })
  const onlyTrims = changes.every((c) => c.parts.length === 1)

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
          {changes.map((c) => (
            <li key={c.id}>{c.text}</li>
          ))}
        </ul>
        <button type="button" className="button accent" onClick={onConfirm}>
          {onlyTrims ? 'Укоротить и сохранить' : 'Сохранить и изменить эти отрезки'}
        </button>
        <button type="button" className="button outline" onClick={onCancel}>
          Отмена
        </button>
      </div>
    </div>
  )
}
