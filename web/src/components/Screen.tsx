import type { ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import { isNested, useGoBack, useScrollMemory } from '../app/navigation'
import { useUi } from '../app/ui'
import { errorText } from '../api/client'
import { useHasBackButton } from '../lib/telegram'

const TABS = [
  ['/', 'Сегодня'],
  ['/backlog', 'Копилка'],
  ['/journal', 'Журнал'],
  ['/settings', 'Настройки'],
] as const

function TabBar() {
  return (
    <nav className="tabs" aria-label="Разделы">
      {TABS.map(([to, label]) => (
        <NavLink key={to} to={to} end className="tab">
          {label}
        </NavLink>
      ))}
    </nav>
  )
}

function ToastView() {
  const { toast, hideToast } = useUi()
  // Область объявлена всегда: иначе программы чтения с экрана пропускают появление текста.
  return (
    <div role="status" className="toast-region">
      {toast && (
        <div className="toast" key={toast.id}>
          <span>{toast.text}</span>
          {toast.undo ? (
            <button
              type="button"
              onClick={() => {
                hideToast()
                toast.undo?.()
              }}
            >
              Отменить
            </button>
          ) : (
            <button type="button" onClick={hideToast}>
              Закрыть
            </button>
          )}
        </div>
      )}
    </div>
  )
}

interface ScreenProps {
  title?: string
  subtitle?: string
  /** Поле названия вместо заголовка. */
  titleField?: ReactNode
  /** Кнопки справа от заголовка. */
  aside?: ReactNode
  /** Содержимое под прокруткой, например быстрый ввод. */
  dock?: ReactNode
  children: ReactNode
}

export function Screen({ title, subtitle, titleField, aside, dock, children }: ScreenProps) {
  const scroll = useScrollMemory()
  const nested = isNested(useLocation().pathname)
  const goBack = useGoBack()
  const systemBack = useHasBackButton()
  return (
    <div className="app">
      <main className="scroll" ref={scroll}>
        {nested && !systemBack && (
          <button type="button" className="back-link" onClick={goBack}>
            ‹ Назад
          </button>
        )}
        <header className="screen-head">
          <div className="screen-title">
            {titleField ?? <h1>{title}</h1>}
            {subtitle && <p>{subtitle}</p>}
          </div>
          {aside}
        </header>
        <div className="screen-body">{children}</div>
      </main>
      <div className={dock ? 'dock' : 'dock empty'}>
        <ToastView />
        {dock}
      </div>
      {!nested && <TabBar />}
    </div>
  )
}

export function Arrows({ onPrev, onNext, unit }: { onPrev: () => void; onNext: () => void; unit: 'day' | 'week' }) {
  const day = unit === 'day'
  return (
    <div className="arrows">
      <button type="button" onClick={onPrev} aria-label={day ? 'Предыдущий день' : 'Предыдущая неделя'}>
        ‹
      </button>
      <button type="button" onClick={onNext} aria-label={day ? 'Следующий день' : 'Следующая неделя'}>
        ›
      </button>
    </div>
  )
}

interface SectionProps {
  title: string
  action?: ReactNode
  hint?: ReactNode
  children: ReactNode
}

export function Section({ title, action, hint, children }: SectionProps) {
  return (
    <section className="section" aria-label={title}>
      <div className="section-head">
        <h2>{title}</h2>
        {action}
      </div>
      {children}
      {hint && <p className="hint">{hint}</p>}
    </section>
  )
}

export const Card = ({ children, className = '' }: { children: ReactNode; className?: string }) => (
  <div className={`card ${className}`}>{children}</div>
)

export const EmptyCard = ({ title, text }: { title: string; text: string }) => (
  <div className="empty-card">
    <strong>{title}</strong>
    <p>{text}</p>
  </div>
)

/** Загрузка или ошибка вместо содержимого экрана. */
export function QueryState({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  if (!error) return <div className="loading" aria-busy="true" />
  return (
    <div className="empty-card" role="alert">
      <strong>Не получилось загрузить</strong>
      <p>{errorText(error)}</p>
      <button type="button" className="text-button" onClick={onRetry}>
        Повторить
      </button>
    </div>
  )
}
