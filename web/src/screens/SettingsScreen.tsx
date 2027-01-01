import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import { Link } from 'react-router-dom'
import { api, unwrap } from '../api/client'
import { meQuery, recurringListQuery } from '../api/queries'
import type { RemindMinutes, SettingsPatch } from '../api/types'
import { useActions } from '../app/actions'
import { useSession } from '../app/session'
import { Card, QueryState, Screen, Section } from '../components/Screen'
import { FieldRow, Picker, SelectOverlay } from '../components/fields'
import { Chevron } from '../components/icons'
import { Row } from '../components/rows'
import { serverNow } from '../lib/clock'
import { minutesLabel, weekdaysLabel, zoneLabel } from '../lib/format'
import { offsetMinutes } from '../lib/time'

// 0 в списках значит «нет»: у <select> нет значения null.
const REMIND: readonly (readonly [RemindMinutes | 0, string])[] = [
  [0, 'нет'],
  ...([5, 10, 30, 60, 120, 180] as const).map((m) => [m, `за ${minutesLabel(m)}`] as const),
]
const TIMER: readonly (readonly [number, string])[] = [
  [0, 'выключено'],
  ...Array.from({ length: 12 }, (_, i) => [i + 1, `через ${i + 1} ч`] as const),
]

function zoneOptions(current: string): [string, string][] {
  const now = serverNow()
  return [...new Set([current, ...Intl.supportedValuesOf('timeZone')])]
    .map((tz) => ({ tz, label: zoneLabel(tz, now), offset: offsetMinutes(now, tz) }))
    .sort((a, b) => a.offset - b.offset || a.label.localeCompare(b.label, 'ru'))
    .map(({ tz, label }) => [tz, label])
}

export function SettingsScreen() {
  const { settings } = useSession()
  const client = useQueryClient()
  const actions = useActions()
  const recurring = useQuery(recurringListQuery)
  const zones = useMemo(() => zoneOptions(settings.timezone), [settings.timezone])

  const patch = (body: SettingsPatch) =>
    actions.run(async () => {
      client.setQueryData(meQuery.queryKey, await unwrap(api.PATCH('/me/settings', { body })))
    })

  const remind = settings.default_remind_minutes ?? 0
  const timerHours = settings.timer_reminder_hours ?? 0
  const labelOf = <T,>(options: readonly (readonly [T, string])[], value: T) =>
    options.find(([v]) => v === value)?.[1]

  return (
    <Screen title="Настройки">
      <Section title="Время">
        <Card>
          <FieldRow title="Часовой пояс" value={labelOf(zones, settings.timezone)}>
            <SelectOverlay
              label="Часовой пояс"
              value={settings.timezone}
              options={zones}
              onChange={(timezone) => void patch({ timezone })}
            />
          </FieldRow>
        </Card>
      </Section>

      <Section title="Напоминания в Telegram" hint="Напоминания приходят сообщениями от бота, а не внутри приложения">
        <Card>
          <FieldRow
            title="Напоминать о делах"
            note="по умолчанию; можно «нет» и своё в каждом деле"
            value={labelOf(REMIND, remind)}
          >
            <SelectOverlay
              label="Напоминать о делах"
              value={remind}
              options={REMIND}
              onChange={(m) => void patch({ default_remind_minutes: m || null })}
            />
          </FieldRow>
          <FieldRow
            title="Забытый таймер"
            note="если занятие идёт без паузы; можно выключить"
            value={labelOf(TIMER, timerHours)}
          >
            <SelectOverlay
              label="Забытый таймер"
              value={timerHours}
              options={TIMER}
              onChange={(h) => void patch({ timer_reminder_hours: h || null })}
            />
          </FieldRow>
        </Card>
      </Section>

      <Section title="Сводки в Telegram">
        <Card>
          {(
            [
              ['morning_summary', 'Утренняя сводка', 'не приходит, если день пустой'],
              ['evening_summary', 'Вечерний итог', undefined],
            ] as const
          ).map(([key, title, note]) => {
            const { enabled, time } = settings[key]
            return (
              <div key={key} className="field-row">
                <div className="row-main">
                  <div className="row-title">{title}</div>
                  {note && <div className="row-note">{note}</div>}
                </div>
                <span className="field-value time-value">
                  {time}
                  <Picker
                    type="time"
                    label={`${title}: время`}
                    value={time}
                    onCommit={(next) => patch({ [key]: { enabled, time: next } })}
                  />
                </span>
                <button
                  type="button"
                  role="switch"
                  className="switch"
                  aria-checked={enabled}
                  aria-label={title}
                  onClick={() => void patch({ [key]: { enabled: !enabled, time } })}
                >
                  <span />
                </button>
              </div>
            )
          })}
        </Card>
      </Section>

      <Section
        title="Регулярные дела"
        action={
          <Link to="/recurring/new" className="section-action">
            + Добавить
          </Link>
        }
      >
        {!recurring.data ? (
          <QueryState error={recurring.error} onRetry={() => void recurring.refetch()} />
        ) : (
          recurring.data.length > 0 && (
            <Card className="indented">
              {recurring.data.map((r) => (
                <Row
                  key={r.id}
                  title={r.title}
                  to={`/recurring/${r.id}`}
                  note={
                    <div className="row-note">{[weekdaysLabel(r.weekdays), r.time].filter(Boolean).join(' · ')}</div>
                  }
                  after={<Chevron />}
                />
              ))}
            </Card>
          )
        )}
      </Section>

      <Section title="API">
        <Card className="indented">
          <Row title="Токены" note={<div className="row-note">выдача и отзыв командой /tokens в чате бота</div>} />
        </Card>
      </Section>
    </Screen>
  )
}
