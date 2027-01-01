import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { tagName } from '../lib/format'
import { CheckIcon, CrossIcon, PauseIcon, PlayIcon, StopIcon } from './icons'

interface RunButtonProps {
  title: string
  mode?: 'play' | 'pause' | 'stop'
  onClick: () => void
}

const RUN_LABEL = { play: 'Начать', pause: 'Поставить на паузу', stop: 'Завершить подход' }
const RUN_ICON = { play: PlayIcon, pause: PauseIcon, stop: StopIcon }

export function RunButton({ title, mode = 'play', onClick }: RunButtonProps) {
  const Icon = RUN_ICON[mode]
  return (
    <button type="button" className="run" aria-label={`${RUN_LABEL[mode]}: ${title}`} onClick={onClick}>
      <span className="run-dot">
        <Icon />
      </span>
    </button>
  )
}

interface CheckButtonProps {
  label: string
  checked?: boolean
  onClick: () => void
}

export function CheckButton({ label, checked = false, onClick }: CheckButtonProps) {
  return (
    <button type="button" className="check" aria-label={label} aria-pressed={checked} onClick={onClick}>
      <span className="check-dot">{checked && <CheckIcon />}</span>
    </button>
  )
}

export function Tags({ tags, onTag }: { tags: string[]; onTag?: (tag: string) => void }) {
  if (!tags.length) return null
  return (
    <div className="tags">
      {tags.map((tag) =>
        onTag ? (
          <button key={tag} type="button" className="tag" aria-label={`Показать только #${tag}`} onClick={() => onTag(tag)}>
            #{tag}
          </button>
        ) : (
          <span key={tag} className="tag">
            #{tag}
          </span>
        ),
      )}
    </div>
  )
}

interface RowProps {
  before?: ReactNode
  after?: ReactNode
  /** Строка над названием, например время. */
  overline?: ReactNode
  title: string
  muted?: boolean
  note?: ReactNode
  /** Переход или действие по нажатию на строку. */
  to?: string
  onClick?: () => void
  children?: ReactNode
}

/** Строка списка. Нажатие в любое место, кроме кнопок и тегов, открывает `to`. */
export function Row({ before, after, overline, title, muted, note, to, onClick, children }: RowProps) {
  return (
    <div className="row">
      {before}
      <div className="row-main">
        {overline && <div className="row-over">{overline}</div>}
        <div className={muted ? 'row-title muted' : 'row-title'}>
          {to ? (
            <Link to={to} className="row-open">
              {title}
            </Link>
          ) : onClick ? (
            <button type="button" className="row-open" onClick={onClick}>
              {title}
            </button>
          ) : (
            title
          )}
        </div>
        {note}
        {children}
      </div>
      {after}
    </div>
  )
}

interface FilterProps {
  tag: string
  text?: string
  onClear: () => void
}

export function FilterBar({ tag, text, onClear }: FilterProps) {
  return (
    <div className="filter">
      <button type="button" className="filter-chip" aria-label={`Убрать фильтр ${tagName(tag)}`} onClick={onClear}>
        {tagName(tag)}
        <CrossIcon />
      </button>
      {text && <p>{text}</p>}
    </div>
  )
}
