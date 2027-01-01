import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { ApiError, api, unwrap } from '../api/client'
import type { ParseResult, QuickInputBody } from '../api/types'
import { useSession } from '../app/session'
import { useUi } from '../app/ui'
import { serverNow } from '../lib/clock'
import { addMinutes, timeIn } from '../lib/time'

const PARSE_DELAY = 300

interface Parsed {
  text: string
  result: ParseResult
}

/** Дописывает слово в конец строки с одним пробелом перед ним; после «;» всегда пробел. */
export function appendToken(text: string, token: string): string {
  if (token === ';') return `${text.trimEnd()}; `
  return text && !/\s$/.test(text) ? `${text} ${token}` : text + token
}

const asParseResult = (error: unknown): ParseResult | null =>
  error instanceof ApiError && error.status === 422 && typeof error.body === 'object' && error.body && 'ok' in error.body
    ? (error.body as ParseResult)
    : null

export function QuickInput({ context }: { context: QuickInputBody['context'] }) {
  const { tz } = useSession()
  const { showError } = useUi()
  const client = useQueryClient()
  const [text, setText] = useState('')
  const [focused, setFocused] = useState(false)
  const [parsed, setParsed] = useState<Parsed | null>(null)
  const [sending, setSending] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const query = text.trim()

  useEffect(() => {
    if (!query) return
    let stale = false
    const t = setTimeout(async () => {
      try {
        const result = await unwrap(api.POST('/tasks/parse', { body: { text: query, context } }))
        if (!stale) setParsed({ text: query, result })
      } catch {
        // Разбор — лишь подсказка: без связи ошибку покажет само сохранение.
      }
    }, PARSE_DELAY)
    return () => {
      stale = true
      clearTimeout(t)
    }
  }, [query, context])

  // Пока новый текст разбирается, показываем прежний разбор, чтобы карточка не мигала.
  const shown = query ? parsed?.result : undefined

  const submit = async () => {
    if (!query || sending) return
    if (parsed?.text === query && !parsed.result.ok) return
    setSending(true)
    try {
      await unwrap(api.POST('/tasks/quick', { body: { text: query, context } }))
      setText('')
      setParsed(null)
      void client.invalidateQueries()
    } catch (error) {
      const result = asParseResult(error)
      if (result) setParsed({ text: query, result })
      else showError(error)
    } finally {
      setSending(false)
    }
  }

  const nextHour = `${addMinutes(timeIn(serverNow(), tz), 60).slice(0, 2)}:00`

  return (
    <form
      className="quick"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      {shown && (
        <div className={shown.ok ? 'parse' : 'parse error'} role="status" aria-label="Разбор строки">
          {shown.ok ? (
            <>
              <strong>{shown.title}</strong>
              <p>{shown.summary}</p>
            </>
          ) : (
            <>
              <strong>{shown.error?.message}</strong>
              <p>Примеры: завтра 15:00 · пт · 12.01 18:30 1ч · потом. Дело не сохранено</p>
            </>
          )}
        </div>
      )}
      {(focused || text) && (
        <div className="quick-tokens">
          {[';', 'сегодня', 'завтра', 'потом', nextHour].map((token) => (
            <button
              key={token}
              type="button"
              // Не даём полю потерять фокус, иначе закроется клавиатура.
              onPointerDown={(e) => e.preventDefault()}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                setText(appendToken(text, token))
                input.current?.focus()
              }}
            >
              {token}
            </button>
          ))}
        </div>
      )}
      <input
        ref={input}
        className="input"
        aria-label="Новое дело"
        placeholder={context === 'backlog' ? 'Название; теги' : 'Название; завтра 15:00 1ч; теги'}
        enterKeyHint="done"
        autoComplete="off"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
      />
    </form>
  )
}
