import { Link } from 'react-router-dom'
import type { Activity } from '../api/types'
import { useActions } from '../app/actions'
import { useNow } from '../lib/clock'
import { duration, hashTags, sessions, timer } from '../lib/format'

const startOf = (activity: Activity) =>
  Date.parse(activity.segments.find((s) => s.ended_at === null)?.started_at ?? activity.created_at)

/** Секунды всех отрезков; идущий считается до `now`. */
export const totalSeconds = (activity: Activity, now: number) =>
  activity.segments.reduce(
    (total, s) => total + (s.ended_at === null ? Math.max(0, Math.floor((now - Date.parse(s.started_at)) / 1000)) : s.seconds),
    0,
  )

/** Плашка «Сейчас» с таймером идущего отрезка. */
export function NowCard({ activity }: { activity: Activity }) {
  const actions = useActions()
  const startedAt = startOf(activity)
  const now = useNow(1000, startedAt)
  const count = activity.segments_count ?? activity.segments.length
  const details = [
    hashTags(activity.tags),
    count > 1 && `всего ${duration(totalSeconds(activity, now))} за ${sessions(count)}`,
    activity.recurring_id && activity.note_preview,
  ].filter(Boolean)

  return (
    <section className="now" aria-label="Сейчас">
      <div className="now-head">
        <h2>Сейчас</h2>
        <strong>{activity.title}</strong>
        {details.length > 0 && <p>{details.join(' · ')}</p>}
      </div>
      <div className="now-timer" role="timer" aria-label="Время подхода">
        {timer(now - startedAt)}
      </div>
      <div className="now-actions">
        {activity.recurring_id ? (
          <button type="button" className="now-primary" onClick={() => void actions.finish(activity.id)}>
            Завершить подход
          </button>
        ) : (
          <>
            <button type="button" className="now-primary" onClick={() => void actions.pause(activity.id)}>
              Пауза
            </button>
            <button type="button" className="now-secondary" onClick={() => void actions.finish(activity.id)}>
              Завершить
            </button>
          </>
        )}
      </div>
      <Link to="/start" className="now-other">
        Начать другое занятие
      </Link>
    </section>
  )
}
