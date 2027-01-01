import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, unwrap } from '../api/client'
import { entriesQuery, recurringQuery } from '../api/queries'
import type { Recurring, RecurringEntry } from '../api/types'
import { useActions } from '../app/actions'
import { useGoBack } from '../app/navigation'
import { useSession } from '../app/session'
import { Card, QueryState, Screen, Section } from '../components/Screen'
import { CommentField, DeleteBlock, FieldRow, Picker, RemindSection, TagsSection, TitleField } from '../components/fields'
import { WEEKDAYS_SHORT, dayMonth, duration, relativeDay, weekdayShort } from '../lib/format'
import { timeIn } from '../lib/time'

let drafts = 0
const nextDraft = () => (drafts += 1)

/** Один экран и для нового дела: после создания меняется только адрес, поле не теряет фокус. */
export function RecurringScreen() {
  const { id = 'new' } = useParams()
  const isNew = id === 'new'
  const query = useQuery({ ...recurringQuery(id), enabled: !isNew })
  const recurring = isNew ? undefined : query.data
  const client = useQueryClient()
  const navigate = useNavigate()
  const actions = useActions()
  // У каждого открытия «+ Добавить» свой черновик: название с прошлого раза не подставляется.
  const [draft] = useState(nextDraft)
  const savedId = useRef(isNew ? null : id)
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const saveTitle = (title: string) => {
    if (savedId.current) return actions.saveRecurring(savedId.current, { title })
    return actions.save(async () => {
      const created = await unwrap(api.POST('/recurring', { body: { title, remind_mode: 'default' } }))
      savedId.current = created.id
      client.setQueryData(recurringQuery(created.id).queryKey, created)
      if (mounted.current) navigate(`/recurring/${created.id}`, { replace: true })
    })
  }

  if (!isNew && !recurring) {
    return (
      <Screen title="Регулярное дело">
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      </Screen>
    )
  }
  return (
    <Screen
      titleField={
        <TitleField
          owner={isNew ? `recurring:new-${draft}` : `recurring:${id}`}
          initial={recurring?.title ?? ''}
          autoFocus={isNew}
          isCreated={isNew ? () => savedId.current !== null : undefined}
          onSave={saveTitle}
        />
      }
      subtitle={`регулярное дело · ${isNew ? 'введи название, остальное появится' : 'название правится в поле'}`}
    >
      {recurring && <RecurringForm recurring={recurring} />}
    </Screen>
  )
}

function RecurringForm({ recurring }: { recurring: Recurring }) {
  const actions = useActions()
  const goBack = useGoBack()
  const { id, weekdays, time } = recurring
  const patch = (body: Parameters<typeof actions.patchRecurring>[1]) => actions.patchRecurring(id, body)
  const toggleDay = (day: number) =>
    void patch({ weekdays: weekdays.includes(day) ? weekdays.filter((d) => d !== day) : [...weekdays, day].sort() })

  return (
    <>
      <Section
        title="Дни недели"
        hint={weekdays.length ? 'Дело показывается только в выбранные дни' : 'Ничего не выбрано — дело показывается каждый день'}
      >
        <div className="weekdays" role="group" aria-label="Дни недели">
          {WEEKDAYS_SHORT.map((name, i) => (
            <button key={name} type="button" aria-pressed={weekdays.includes(i + 1)} onClick={() => toggleDay(i + 1)}>
              {name}
            </button>
          ))}
        </div>
      </Section>
      <Section title="Время">
        <Card>
          <FieldRow
            title="Время начала"
            note="необязательно, нужно для напоминания"
            value={time ?? 'задать'}
            clearLabel="Убрать время"
            onClear={time ? () => void patch({ time: null }) : undefined}
          >
            <Picker type="time" label="Время начала" value={time ?? ''} onCommit={(next) => patch({ time: next })} />
          </FieldRow>
        </Card>
      </Section>
      <RemindSection
        time={time}
        effective={recurring.effective_remind_minutes}
        hint="Придёт сообщением в Telegram. Действует на все дни этого дела"
        onChange={(body) => void patch(body)}
      />
      <TagsSection owner={`recurring:${id}`} tags={recurring.tags} onSave={(tags) => actions.saveRecurring(id, { tags })} />
      <Section title="Заметка" hint="Первая строка заметки видна в плашке «Сейчас», пока идёт занятие">
        <CommentField
          owner={`recurring:${id}`}
          className="note-field"
          label="Заметка"
          placeholder="Что взять, на чём остановился"
          initial={recurring.note}
          onSave={(note) => actions.saveRecurring(id, { note })}
        />
      </Section>
      <Entries recurringId={id} />
      <DeleteBlock
        text="Удалить регулярное дело"
        hint="Изменения сохраняются сами. Удаление можно отменить"
        onDelete={() => void actions.deleteRecurring(id).then((done) => done && goBack())}
      />
    </>
  )
}

function Entries({ recurringId }: { recurringId: string }) {
  const query = useInfiniteQuery(entriesQuery(recurringId))
  const entries = query.data?.pages.flatMap((p) => p.items)
  if (!entries) {
    return (
      <Section title="Подходы">
        <QueryState error={query.error} onRetry={() => void query.refetch()} />
      </Section>
    )
  }
  if (!entries.length) return null
  return (
    <Section title="Подходы">
      <Card>
        {entries.map((e) => (
          <EntryRow key={e.id} entry={e} />
        ))}
      </Card>
      {query.hasNextPage && (
        <button type="button" className="text-button" onClick={() => void query.fetchNextPage()}>
          Показать ещё
        </button>
      )}
    </Section>
  )
}

function EntryRow({ entry }: { entry: RecurringEntry }) {
  const { tz, today } = useSession()
  const { date, started_at, kind, seconds, comment } = entry
  const day = relativeDay(date, today) ?? `${weekdayShort(date)}, ${dayMonth(date)}`
  return (
    <div className="entry">
      <div className="entry-head">
        <b>{started_at ? `${day}, ${timeIn(Date.parse(started_at), tz)}` : day}</b>
        <span>{kind === 'check' ? 'галочкой' : duration(seconds)}</span>
      </div>
      {comment && <p>«{comment}»</p>}
    </div>
  )
}
