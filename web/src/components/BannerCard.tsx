import { useQuery } from '@tanstack/react-query'
import { dayQuery } from '../api/queries'
import { lastSegment, useActions } from '../app/actions'
import { useSession } from '../app/session'
import { useUi, type Banner } from '../app/ui'
import { duration, sessions } from '../lib/format'
import { serverNow } from '../lib/clock'
import { CommentField } from './fields'
import { CrossIcon } from './icons'
import { totalSeconds } from './NowCard'

const PLACEHOLDER = 'Комментарий к подходу. Необязательно, сохраняется сам'

/** Плашка с полем комментария после паузы, завершения или галочки регулярного дела. */
export function BannerCard({ banner }: { banner: Banner }) {
  const { setBanner } = useUi()
  const { today } = useSession()
  const date = banner.kind === 'entry' ? banner.entry.date : today
  const day = useQuery(dayQuery(date === today ? 'today' : date)).data
  const actions = useActions()

  const countText = (recurringId: string) => {
    const row = day?.recurring.find((r) => r.recurring.id === recurringId)
    if (!row?.entries_count) return null
    return [`${date === today ? 'сегодня ' : ''}${sessions(row.entries_count)}`, row.seconds > 0 && duration(row.seconds)].filter(Boolean).join(', ')
  }

  const view = describe(banner)
  return (
    <section className="banner" aria-label={view.label}>
      <div className="banner-head">
        <div>
          <h2 className={view.warn ? 'warn' : 'accent'}>{view.label}</h2>
          <strong>{view.title}</strong>
          <p>{view.details.filter(Boolean).join(' · ')}</p>
        </div>
        <button type="button" className="close" aria-label="Закрыть плашку" onClick={() => setBanner(null)}>
          <CrossIcon size={12} />
        </button>
      </div>
      {view.comment}
      <div className="banner-actions">{view.buttons}</div>
    </section>
  )

  function describe(b: Banner) {
    if (b.kind === 'entry') {
      const { recurringId, entry } = b
      return {
        label: 'Подход отмечен',
        title: b.title,
        details: [countText(recurringId)],
        comment: (
          <CommentField
            key={entry.id}
            owner={`entry:${entry.id}`}
            className="banner-comment"
            label="Комментарий к подходу"
            placeholder={PLACEHOLDER}
            initial={entry.comment ?? ''}
            onSave={(text) => actions.saveEntryComment(recurringId, entry.id, text)}
          />
        ),
        buttons: (
          <button type="button" className="button outline" onClick={() => void actions.deleteEntry(recurringId, entry.id)}>
            Отменить отметку
          </button>
        ),
      }
    }

    const { activity, kind } = b
    const paused = kind === 'paused'
    const segment = lastSegment(activity)
    const total = activity.recurring_id
      ? countText(activity.recurring_id)
      : `всего ${duration(totalSeconds(activity, serverNow()))}`
    return {
      warn: paused,
      label: paused ? 'На паузе' : activity.recurring_id ? 'Подход завершён' : 'Занятие завершено',
      title: activity.title,
      details: [segment && `подход ${duration(segment.seconds)}`, total],
      comment: segment && (
        <CommentField
          key={segment.id}
          owner={`segment:${segment.id}`}
          className="banner-comment"
          label="Комментарий к подходу"
          placeholder={PLACEHOLDER}
          initial={segment.comment ?? ''}
          onSave={(text) => actions.saveSegmentComment(segment.id, text)}
        />
      ),
      buttons: paused ? (
        <>
          <button type="button" className="button accent" onClick={() => void actions.start({ activity_id: activity.id })}>
            Продолжить
          </button>
          <button type="button" className="button outline" onClick={() => void actions.finish(activity.id)}>
            Завершить
          </button>
        </>
      ) : (
        <button type="button" className="button outline" onClick={() => void actions.reopenActivity(activity.id)}>
          Отменить завершение
        </button>
      ),
    }
  }
}
