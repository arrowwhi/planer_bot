import { useQuery } from '@tanstack/react-query'
import { backlogQuery } from '../api/queries'
import type { Task } from '../api/types'
import { useActions } from '../app/actions'
import { useParamsState } from '../app/navigation'
import { useSession } from '../app/session'
import { QuickInput } from '../components/QuickInput'
import { Card, EmptyCard, QueryState, Screen } from '../components/Screen'
import { Chip, PickerChip } from '../components/fields'
import { CheckButton, FilterBar, Row, RunButton, Tags } from '../components/rows'
import { dayMonth, relativeDay } from '../lib/format'
import { addDays } from '../lib/time'

export function BacklogScreen() {
  const [params, update] = useParamsState()
  const tag = params.get('tag') || undefined
  const query = useQuery(backlogQuery(tag))
  const tasks = query.data
  const setTag = (next: string | undefined) => update({ tag: next })

  return (
    <Screen title="Копилка" subtitle="дела без даты" dock={<QuickInput context="backlog" />}>
      {tag && <FilterBar tag={tag} text="нажми на тег в любой строке" onClear={() => setTag(undefined)} />}
      {!tasks ? (
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      ) : tasks.length ? (
        <Card>
          {tasks.map((t) => (
            <BacklogRow key={t.id} task={t} onTag={setTag} />
          ))}
        </Card>
      ) : tag ? (
        <EmptyCard title="Ничего не нашлось" text="В копилке нет дел с этим тегом" />
      ) : (
        <EmptyCard
          title="В копилке пусто"
          text="Сюда попадают дела без даты. Здесь строка ввода сразу кладёт дело в копилку, слово «потом» не нужно"
        />
      )}
    </Screen>
  )
}

function BacklogRow({ task, onTag }: { task: Task; onTag: (tag: string) => void }) {
  const actions = useActions()
  const { today, current } = useSession()
  const running = current?.task_id === task.id ? current : null
  const move = (date: string) =>
    actions.moveTask(task, date, `Перенесено на ${relativeDay(date, today) ?? dayMonth(date)}`)
  return (
    <Row
      title={task.title}
      to={`/task/${task.id}`}
      before={
        running ? (
          <RunButton title={task.title} mode="pause" onClick={() => void actions.pause(running.id)} />
        ) : (
          <RunButton title={task.title} onClick={() => void actions.start({ task_id: task.id })} />
        )
      }
      after={<CheckButton label={`Выполнено: ${task.title}`} onClick={() => void actions.completeTask(task)} />}
    >
      <Tags tags={task.tags} onTag={onTag} />
      <div className="chips in-row">
        <Chip onClick={() => void move(today)}>Сегодня</Chip>
        <Chip onClick={() => void move(addDays(today, 1))}>Завтра</Chip>
        <PickerChip text="Дата…" type="date" label={`Дата: ${task.title}`} value="" onCommit={move} />
      </div>
    </Row>
  )
}
