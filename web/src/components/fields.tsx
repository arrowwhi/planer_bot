import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { errorText, isRefusal } from '../api/client'
import { tagsQuery } from '../api/queries'
import type { RemindMinutes, TaskPatch } from '../api/types'
import { useSession } from '../app/session'
import { useUi } from '../app/ui'
import { useAutosave } from '../lib/autosave'
import { minutesLabel, parseTags } from '../lib/format'
import { Chevron, CrossIcon } from './icons'
import { Section } from './Screen'

const COMMIT_DELAY = 500

// На iOS колесо выбора меняет значение на ходу, но поле теряет фокус при закрытии.
// На остальных системах фокус может остаться в поле, поэтому там сохраняем после паузы.
const commitsOnBlur = () =>
  /iP(hone|ad|od)/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)

interface PickerProps {
  type: 'date' | 'time' | 'datetime-local'
  label: string
  value: string
  max?: string
  onCommit: (value: string) => unknown
}

/** Прозрачное нативное поле поверх родителя: родитель показывает значение, поле открывает выбор. */
export function Picker({ type, label, value, max, onCommit }: PickerProps) {
  const [draft, setDraft] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  // Значение, которое уже отправляется: пауза и потеря фокуса не должны отправить его дважды.
  const sending = useRef<string | null>(null)
  useEffect(() => () => clearTimeout(timer.current), [])

  const commit = async (next: string | null) => {
    clearTimeout(timer.current)
    if (next !== null && next === sending.current) return
    if (next && next !== value) {
      sending.current = next
      await onCommit(next)
      sending.current = null
    }
    setDraft(null)
  }

  return (
    <input
      type={type}
      className="picker"
      aria-label={label}
      value={draft ?? value}
      max={max}
      onClick={(e) => {
        try {
          e.currentTarget.showPicker()
        } catch {
          // Браузер без showPicker откроет выбор сам.
        }
      }}
      onChange={(e) => {
        const next = e.target.value
        setDraft(next)
        clearTimeout(timer.current)
        if (!commitsOnBlur()) timer.current = setTimeout(() => void commit(next), COMMIT_DELAY)
      }}
      onBlur={() => void commit(draft)}
    />
  )
}

interface SelectProps<T extends string | number> {
  label: string
  value: T
  options: readonly (readonly [T, string])[]
  onChange: (value: T) => void
}

/** Прозрачный нативный список поверх родителя. */
export function SelectOverlay<T extends string | number>({ label, value, options, onChange }: SelectProps<T>) {
  return (
    <select
      className="picker"
      aria-label={label}
      value={value}
      onChange={(e) => {
        const chosen = options.find(([v]) => String(v) === e.target.value)
        if (chosen) onChange(chosen[0])
      }}
    >
      {options.map(([v, text]) => (
        <option key={v} value={v}>
          {text}
        </option>
      ))}
    </select>
  )
}

interface FieldRowProps {
  title: string
  note?: string
  value?: string
  /** Убрать значение; вместо шеврона показывается крестик. */
  onClear?: () => void
  clearLabel?: string
  /** Значение задать нельзя; причина — в `note`. */
  disabled?: boolean
  children?: ReactNode
}

/** Строка формы: слева подпись, справа значение. Поле выбора передаётся в children. */
export function FieldRow({ title, note, value, onClear, clearLabel, disabled, children }: FieldRowProps) {
  return (
    <div className="field-row" {...(disabled && { role: 'group', 'aria-label': title, 'aria-disabled': true })}>
      <div className="row-main">
        <div className="row-title">{title}</div>
        {note && <div className="row-note">{note}</div>}
      </div>
      <span className="field-value">{value}</span>
      {!onClear && !disabled && <Chevron />}
      {children}
      {onClear && (
        <button type="button" className="clear" aria-label={clearLabel} onClick={onClear}>
          <CrossIcon />
        </button>
      )}
    </div>
  )
}

interface ChipProps {
  children: ReactNode
  active?: boolean
  disabled?: boolean
  onClick?: () => void
}

export const Chip = ({ children, active = false, disabled, onClick }: ChipProps) => (
  <button type="button" className={active ? 'chip active' : 'chip'} disabled={disabled} onClick={onClick}>
    {children}
  </button>
)

/** Чип, под которым лежит нативное поле. */
export const PickerChip = ({ text, active = false, ...picker }: PickerProps & { text: string; active?: boolean }) => (
  <span className={active ? 'chip active' : 'chip'}>
    {text}
    <Picker {...picker} />
  </span>
)

const REMIND_OPTIONS: readonly (RemindMinutes | null)[] = [null, 5, 10, 30, 60, 120, 180]

interface RemindProps {
  time: string | null
  effective: number | null | undefined
  hint: string
  /** Почему напоминание недоступно. */
  disabledHint?: string
  onChange: (patch: Pick<TaskPatch, 'remind_mode' | 'remind_minutes'>) => void
}

export function RemindSection({
  time,
  effective,
  hint,
  disabledHint = 'Напоминать не от чего: задай время, и варианты станут доступны',
  onChange,
}: RemindProps) {
  const { settings } = useSession()
  const disabled = !time
  const choose = (minutes: RemindMinutes | null) => {
    if (minutes === settings.default_remind_minutes) onChange({ remind_mode: 'default' })
    else if (minutes === null) onChange({ remind_mode: 'off' })
    else onChange({ remind_mode: 'custom', remind_minutes: minutes })
  }
  return (
    <Section
      title="Напомнить заранее"
      hint={
        disabled ? (
          <span className="warn">{disabledHint}</span>
        ) : (
          hint
        )
      }
    >
      <div className="remind" role="group" aria-label="Напомнить заранее" aria-disabled={disabled}>
        {REMIND_OPTIONS.map((minutes) => (
          <button
            key={minutes ?? 'off'}
            type="button"
            disabled={disabled}
            aria-disabled={disabled}
            aria-pressed={!disabled && (effective ?? null) === minutes}
            onClick={() => choose(minutes)}
          >
            {minutes === null ? 'нет' : minutesLabel(minutes)}
          </button>
        ))}
      </div>
    </Section>
  )
}

/** Автосохранение поля: пока оно на экране, сбой виден под ним, после ухода — в тосте. */
function useSavedField(
  id: string,
  initial: string,
  save: (text: string) => Promise<unknown>,
  isCreating?: () => boolean,
) {
  const { showToast } = useUi()
  return useAutosave({
    id,
    initial,
    save,
    isRefusal,
    isCreating,
    onHiddenError: (error, willRetry) =>
      showToast(
        willRetry
          ? 'Текст ещё не сохранён. Он вернётся в поле и отправится при следующем действии'
          : `${isCreating?.() ? 'Регулярное дело не создано' : 'Текст не сохранён'}. ${errorText(error)}`,
      ),
  })
}

interface SaveErrorProps {
  field: ReturnType<typeof useSavedField>
  text?: string
  retryText?: string
}

function SaveError({ field, text = 'Не сохранено', retryText = 'Сохранить' }: SaveErrorProps) {
  if (!field.error) return null
  return (
    <p className="save-error" role="alert">
      {text}. {errorText(field.error)}
      {!isRefusal(field.error) && (
        <button type="button" onClick={() => void field.retry()}>
          {retryText}
        </button>
      )}
    </p>
  )
}

const TAG_SUGGESTIONS = 6

interface TagsSectionProps {
  /** Чьи это теги, например `task:<id>`. */
  owner: string
  tags: string[]
  onSave: (tags: string[]) => Promise<unknown>
}

/** Теги через пробел; сохраняются сами. */
export function TagsSection({ owner, tags, onSave }: TagsSectionProps) {
  const known = useQuery(tagsQuery).data ?? []
  const field = useSavedField(`${owner}:tags`, tags.join(' '), (text) => onSave(parseTags(text)))
  const current = parseTags(field.value)
  const toggle = (tag: string) => {
    field.change((current.includes(tag) ? current.filter((t) => t !== tag) : [...current, tag]).join(' '))
    void field.flush()
  }
  return (
    <Section title="Теги">
      <input
        className="input"
        aria-label="Теги"
        placeholder="Через пробел, без #"
        autoCapitalize="none"
        value={field.value}
        onChange={(e) => field.change(e.target.value)}
        {...field.focus}
      />
      <SaveError field={field} />
      {known.length > 0 && (
        <div className="known-tags">
          <span>Уже есть:</span>
          {known.slice(0, TAG_SUGGESTIONS).map(({ name }) => (
            <button
              key={name}
              type="button"
              className="tag"
              aria-pressed={current.includes(name)}
              onClick={() => toggle(name)}
            >
              #{name}
            </button>
          ))}
        </div>
      )}
    </Section>
  )
}

interface TitleFieldProps {
  /** Чьё это название, например `task:<id>`. */
  owner: string
  initial: string
  autoFocus?: boolean
  /** Для нового дела: создано ли оно. До этого сбой не повторяется сам, чтобы не создать два. */
  isCreated?: () => boolean
  onSave: (title: string) => Promise<unknown>
}

/** Название, которое правится прямо в поле. Пустое не сохраняется. */
export function TitleField({ owner, initial, autoFocus, isCreated, onSave }: TitleFieldProps) {
  const save = async (text: string) => {
    const title = text.trim()
    if (title) await onSave(title)
  }
  const field = useSavedField(`${owner}:title`, initial, save, isCreated && (() => !isCreated()))
  return (
    <>
      <input
        className="input"
        aria-label="Название"
        placeholder="Название"
        maxLength={200}
        autoFocus={autoFocus}
        enterKeyHint="done"
        value={field.value}
        onChange={(e) => field.change(e.target.value)}
        {...field.focus}
        onKeyDown={(e) => {
          if (e.key === 'Enter') e.currentTarget.blur()
        }}
      />
      <SaveError field={field} {...(isCreated && { text: 'Дело не создано', retryText: 'Создать ещё раз' })} />
    </>
  )
}

interface CommentFieldProps {
  /** Что комментируем, например `segment:<id>`. */
  owner: string
  initial: string
  placeholder: string
  onSave: (text: string) => Promise<unknown>
  className?: string
  rows?: number
  label?: string
}

export function CommentField({
  owner,
  initial,
  placeholder,
  onSave,
  className = '',
  rows = 1,
  label = 'Комментарий',
}: CommentFieldProps) {
  const field = useSavedField(`${owner}:text`, initial, onSave)
  return (
    <>
      <textarea
        className={`input ${className}`}
        aria-label={label}
        placeholder={placeholder}
        rows={rows}
        value={field.value}
        onChange={(e) => field.change(e.target.value)}
        {...field.focus}
      />
      <SaveError field={field} />
    </>
  )
}

export function DeleteBlock({ text, hint, disabled, onDelete }: { text: string; hint: string; disabled?: boolean; onDelete: () => void }) {
  return (
    <div className="delete-block">
      <button type="button" className="button plain-warn" disabled={disabled} onClick={onDelete}>
        {text}
      </button>
      <p className="hint">{hint}</p>
    </div>
  )
}
