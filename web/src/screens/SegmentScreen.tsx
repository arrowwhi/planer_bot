import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useParams } from 'react-router-dom'
import { api, unwrap } from '../api/client'
import { activityQuery } from '../api/queries'
import type { Activity, Segment, SegmentPatch } from '../api/types'
import { useActions } from '../app/actions'
import { useGoBack } from '../app/navigation'
import { useSession } from '../app/session'
import { useUi } from '../app/ui'
import { useOverlapGuard } from '../components/OverlapDialog'
import { Card, EmptyCard, QueryState, Screen, Section } from '../components/Screen'
import { Chip, CommentField, DeleteBlock, FieldRow, Picker, PickerChip } from '../components/fields'
import { serverNow, useNow } from '../lib/clock'
import { duration, moment } from '../lib/format'
import { fromLocalInput, toLocalInput } from '../lib/time'

const MINUTE = 60_000
const EARLIER = [
  [15, '15 мин назад'],
  [30, '30 мин'],
  [60, '1 ч'],
] as const

export function SegmentScreen() {
  const { activityId = '', segmentId = '' } = useParams()
  const query = useQuery(activityQuery(activityId))
  const segment = query.data?.segments.find((s) => s.id === segmentId)
  if (query.data && segment) return <SegmentForm activity={query.data} segment={segment} />
  return (
    <Screen title="Отрезок">
      {query.data ? (
        <EmptyCard title="Отрезка больше нет" text="Возможно, его удалили или укоротили" />
      ) : (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      )}
    </Screen>
  )
}

function SegmentForm({ activity, segment }: { activity: Activity; segment: Segment }) {
  const { tz, today } = useSession()
  const { showToast } = useUi()
  const client = useQueryClient()
  const actions = useActions()
  const goBack = useGoBack()
  const { attempt, dialog } = useOverlapGuard()
  const now = useNow(MINUTE)
  const start = Date.parse(segment.started_at)
  const end = segment.ended_at ? Date.parse(segment.ended_at) : null
  const running = end === null

  const patch = (body: SegmentPatch) =>
    attempt(
      {
        start: body.started_at ? Date.parse(body.started_at) : start,
        end: body.ended_at ? Date.parse(body.ended_at) : end,
      },
      async (on_overlap) => {
        const params = { path: { id: segment.id }, query: { on_overlap } }
        actions.applyChange(await unwrap(api.PATCH('/segments/{id}', { params, body })))
      },
    )
  const setStart = (value: string) => patch({ started_at: new Date(fromLocalInput(value, tz)).toISOString() })
  const setEnd = (value: string) => patch({ ended_at: new Date(fromLocalInput(value, tz)).toISOString() })
  const endPicker = {
    type: 'datetime-local',
    value: toLocalInput(end ?? now, tz),
    max: toLocalInput(now, tz),
    onCommit: setEnd,
  } as const

  const remove = async () => {
    let deleted = segment
    // Ручки восстановления отрезка нет: отмена создаёт такой же заново.
    const restore = () =>
      actions.run(() =>
        unwrap(
          api.POST('/activities/{id}/segments', {
            params: { path: { id: activity.id } },
            body: { started_at: deleted.started_at, ended_at: deleted.ended_at!, comment: deleted.comment },
          }),
        ),
      )
    const done = await actions.run(async () => {
      // К этому моменту поля дописаны, и в кэше лежит отрезок с последним комментарием.
      const fresh = client.getQueryData(activityQuery(activity.id).queryKey)
      deleted = fresh?.segments.find((s) => s.id === segment.id) ?? segment
      await actions.deleteSegment(activity.id, segment.id)
      goBack()
    })
    if (done) showToast('Отрезок удалён', () => void restore())
  }

  return (
    <Screen title="Отрезок" subtitle={`${activity.title} · ${running ? 'идёт сейчас' : duration(segment.seconds)}`}>
      <Section title="Время">
        <Card>
          <FieldRow title="Начало" value={moment(start, tz, today)}>
            <Picker
              type="datetime-local"
              label="Начало"
              value={toLocalInput(start, tz)}
              max={toLocalInput(now, tz)}
              onCommit={setStart}
            />
          </FieldRow>
          <FieldRow
            title="Конец"
            note={running ? 'таймер ещё идёт' : undefined}
            value={running ? 'сейчас' : moment(end, tz, today)}
          >
            <Picker {...endPicker} label="Конец" />
          </FieldRow>
        </Card>
      </Section>
      {running && (
        <Section
          title="Закончил раньше"
          hint="Ставит конец отрезка и останавливает таймер. То же доступно из сообщения бота о забытом таймере"
        >
          <div className="chips">
            {EARLIER.map(([minutes, text]) => (
              <Chip
                key={minutes}
                disabled={now - minutes * MINUTE <= start}
                onClick={() => void patch({ ended_at: new Date(serverNow() - minutes * MINUTE).toISOString() })}
              >
                {text}
              </Chip>
            ))}
            <PickerChip {...endPicker} text="Время…" label="Время окончания" />
          </div>
        </Section>
      )}
      <p className="warn-card">
        Если новое время пересекается с другим занятием, приложение покажет, какой отрезок будет укорочен, и спросит
        подтверждение
      </p>
      <Section title="Комментарий">
        <CommentField
          key={segment.id}
          owner={`segment:${segment.id}`}
          initial={segment.comment ?? ''}
          placeholder="Комментарий к подходу"
          onSave={(text) => actions.saveSegmentComment(segment.id, text)}
        />
      </Section>
      <DeleteBlock
        text="Удалить отрезок"
        disabled={running}
        hint={
          running
            ? 'Правки сохраняются сами. Идущий отрезок удалить нельзя: сначала останови таймер'
            : 'Правки сохраняются сами. Удаление можно отменить'
        }
        onDelete={() => void remove()}
      />
      {dialog}
    </Screen>
  )
}
