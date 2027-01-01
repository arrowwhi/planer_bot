import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router-dom'
import { taskQuery } from '../api/queries'
import type { Task } from '../api/types'
import { useActions } from '../app/actions'
import { useGoBack } from '../app/navigation'
import { useSession } from '../app/session'
import { Card, QueryState, Screen, Section } from '../components/Screen'
import {
  Chip,
  DeleteBlock,
  FieldRow,
  Picker,
  PickerChip,
  RemindSection,
  SelectOverlay,
  TagsSection,
  TitleField,
} from '../components/fields'
import { dayValue, minutesLabel } from '../lib/format'
import { addDays } from '../lib/time'

const DURATIONS = [15, 30, 45, 60, 90, 120, 180]
const NO_DATE = 'сначала назначь день'

export function TaskScreen() {
  const { id = '' } = useParams()
  const query = useQuery(taskQuery(id))
  if (query.data) return <TaskForm key={id} task={query.data} />
  return (
    <Screen title="Дело">
      <QueryState error={query.error} onRetry={() => void query.refetch()} />
    </Screen>
  )
}

function TaskForm({ task }: { task: Task }) {
  const { today } = useSession()
  const actions = useActions()
  const goBack = useGoBack()
  const { id, date, time, duration_minutes: minutes } = task
  const tomorrow = addDays(today, 1)
  const patch = (body: Parameters<typeof actions.patchTask>[1]) => actions.patchTask(id, body)
  const setDate = (next: string) => patch({ date: next })

  const durations = [...new Set(minutes ? [...DURATIONS, minutes] : DURATIONS)].sort((a, b) => a - b)
  // Пустое значение есть только пока длительность не выбрана.
  const durationOptions = [
    ...(minutes ? [] : [[0, 'не задана'] as const]),
    ...durations.map((m) => [m, minutesLabel(m)] as const),
  ]

  return (
    <Screen
      titleField={<TitleField owner={`task:${id}`} initial={task.title} onSave={(title) => actions.saveTask(id, { title })} />}
      subtitle={date ? 'дело на день · название правится в поле' : 'дело без даты · название правится в поле'}
    >
      <Section title="Когда">
        <Card>
          <FieldRow title="День" value={date ? dayValue(date, today) : 'без даты'}>
            <Picker type="date" label="День" value={date ?? ''} onCommit={setDate} />
          </FieldRow>
          {!date && (
            <>
              <FieldRow title="Время" note={NO_DATE} value="нет" disabled />
              <FieldRow title="Длительность" note={NO_DATE} value="нет" disabled />
            </>
          )}
          {date && (
            <FieldRow
              title="Время"
              note={time ? 'крестик убирает время — дело станет на весь день' : 'не задано — дело на весь день'}
              value={time ?? 'задать'}
              clearLabel="Убрать время"
              onClear={time ? () => void patch({ time: null }) : undefined}
            >
              <Picker type="time" label="Время" value={time ?? ''} onCommit={(next) => patch({ time: next })} />
            </FieldRow>
          )}
          {date && time && (
            <FieldRow
              title="Длительность"
              value={minutes ? minutesLabel(minutes) : 'задать'}
              clearLabel="Убрать длительность"
              onClear={minutes ? () => void patch({ duration_minutes: null }) : undefined}
            >
              <SelectOverlay
                label="Длительность"
                value={minutes ?? 0}
                options={durationOptions}
                onChange={(m) => void patch({ duration_minutes: m || null })}
              />
            </FieldRow>
          )}
        </Card>
        <div className="chips">
          <Chip active={date === today} onClick={() => void setDate(today)}>
            Сегодня
          </Chip>
          <Chip active={date === tomorrow} onClick={() => void setDate(tomorrow)}>
            Завтра
          </Chip>
          <PickerChip
            text="Дата…"
            active={!!date && date !== today && date !== tomorrow}
            type="date"
            label="Другая дата"
            value={date ?? ''}
            onCommit={setDate}
          />
          <Chip
            active={!date}
            onClick={() => {
              if (date) void actions.moveTask(task, null, 'Перенесено в копилку')
            }}
          >
            В копилку
          </Chip>
        </div>
      </Section>
      <RemindSection
        time={time}
        effective={task.effective_remind_minutes}
        disabledHint={date ? undefined : 'Напоминать не от чего: сначала назначь день и время'}
        hint="Придёт сообщением в Telegram. Только для этого дела, по умолчанию — из настроек"
        onChange={(body) => void patch(body)}
      />
      <TagsSection owner={`task:${id}`} tags={task.tags} onSave={(tags) => actions.saveTask(id, { tags })} />
      <DeleteBlock
        text="Удалить дело"
        hint="Изменения сохраняются сами. Удаление можно отменить"
        onDelete={() => void actions.deleteTask(id).then((done) => done && goBack())}
      />
    </Screen>
  )
}
