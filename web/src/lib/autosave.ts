import { useEffect, useLayoutEffect, useState, useSyncExternalStore } from 'react'

type Save = (value: string) => Promise<unknown>

interface Options {
  /** Что именно сохраняется, например `segment:<id>`. По нему поле находит свой несохранённый текст. */
  id: string
  /** Значение с сервера. */
  initial: string
  save: Save
  /** Сохранить не вышло, а поля на экране уже нет. */
  onHiddenError: (error: unknown, willRetry: boolean) => void
  /** Повторять такую ошибку бессмысленно: сервер отказал по существу. */
  isFinal: (error: unknown) => boolean
}

type SaveOptions = Omit<Options, 'id' | 'initial'>

interface State {
  /** Ещё не записанный текст, включая тот, что сейчас отправляется. */
  unsaved: string | null
  error: unknown
}

const DELAY = 600
const IDLE: State = { unsaved: null, error: null }

/**
 * Откладывает сохранение текста и отправляет его строго по очереди.
 * Текст считается несохранённым, пока сервер не ответил успехом, поэтому сбой его не теряет.
 */
class Saver {
  private id: string
  private state = IDLE
  private options: SaveOptions | null = null
  /** Сколько полей на экране показывают этот текст. */
  private fields = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private running: Promise<boolean> | null = null
  private readonly listeners = new Set<() => void>()

  constructor(id: string) {
    this.id = id
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }
  getState = () => this.state
  isVisible = () => this.fields > 0

  configure(options: SaveOptions): void {
    this.options = options
  }

  /** Поле появилось на экране. Возвращает функцию для его ухода. */
  attach(): () => void {
    this.fields += 1
    savers.set(this.id, this)
    return () => {
      this.fields -= 1
      void this.flush()
    }
  }

  rename(id: string): void {
    if (this.id === id) return
    if (savers.get(this.id) === this) savers.delete(this.id)
    this.id = id
    savers.set(id, this)
  }

  private set(state: State): void {
    this.state = state
    this.listeners.forEach((l) => l())
  }

  push(value: string): void {
    this.set({ unsaved: value, error: this.state.error })
    clearTimeout(this.timer)
    this.timer = setTimeout(() => void this.flush(), DELAY)
  }

  /** Отправляет несохранённое. true — на сервере последний текст. */
  flush(): Promise<boolean> {
    clearTimeout(this.timer)
    if (this.running) return this.running
    if (this.state.unsaved === null) {
      this.forgetIfDone()
      return Promise.resolve(true)
    }
    this.running = this.send()
    return this.running
  }

  private async send(): Promise<boolean> {
    let saved = true
    while (saved && this.state.unsaved !== null) {
      const value = this.state.unsaved
      try {
        await this.options?.save(value)
        // Пока шёл запрос, текст могли изменить: тогда отправляем и его.
        this.set(this.state.unsaved === value ? IDLE : { unsaved: this.state.unsaved, error: null })
      } catch (error) {
        if (this.state.unsaved !== value) continue
        saved = false
        const final = this.options?.isFinal(error) ?? false
        if (!this.fields) this.options?.onHiddenError(error, !final)
        this.set(!this.fields && final ? IDLE : { unsaved: value, error })
      }
    }
    this.running = null
    this.forgetIfDone()
    return saved
  }

  private forgetIfDone(): void {
    if (!this.fields && this.state.unsaved === null && savers.get(this.id) === this) savers.delete(this.id)
  }
}

// Хранится вне компонентов: несохранённый текст переживает уход с экрана и возвращается в поле.
const savers = new Map<string, Saver>()

function saverFor(id: string): Saver {
  const existing = savers.get(id)
  if (existing) return existing
  const saver = new Saver(id)
  savers.set(id, saver)
  return saver
}

/**
 * Дописывает все несохранённые поля: вызывается перед действиями, которые от них зависят.
 * false — текст какого-то поля на экране не записан. Поля закрытых экранов отправляются повторно,
 * но действий не останавливают: иначе один сбой запер бы всё приложение.
 */
export async function flushSaves(): Promise<boolean> {
  const results = await Promise.all([...savers.values()].map(async (s) => (await s.flush()) || !s.isVisible()))
  return results.every(Boolean)
}

const flushAll = () => void flushSaves()
document.addEventListener('visibilitychange', flushAll)
window.addEventListener('pagehide', flushAll)
window.addEventListener('online', flushAll)

/**
 * Текстовое поле, которое сохраняется само: с задержкой, при потере фокуса и при уходе с экрана.
 * Новое значение с сервера подхватывает, только если пользователь не в поле и всё уже записано.
 */
export function useAutosave({ id, initial, save, onHiddenError, isFinal }: Options) {
  const [saver] = useState(() => saverFor(id))
  const { unsaved, error } = useSyncExternalStore(saver.subscribe, saver.getState)
  const [value, setValue] = useState(unsaved ?? initial)
  const [focused, setFocused] = useState(false)
  const [seen, setSeen] = useState(initial)

  if (initial !== seen) {
    setSeen(initial)
    if (!focused && unsaved === null) setValue(initial)
  }

  useLayoutEffect(() => saver.configure({ save, onHiddenError, isFinal }))

  // У нового дела id появляется после первого сохранения, а поле остаётся тем же.
  useEffect(() => saver.rename(id), [saver, id])

  useEffect(() => saver.attach(), [saver])

  return {
    value,
    /** Ошибка последнего сохранения; null, если всё записано. */
    error,
    /** Меняет значение и откладывает сохранение. */
    change(next: string) {
      setValue(next)
      saver.push(next)
    },
    flush: () => saver.flush(),
    /** Обработчики фокуса для поля ввода. */
    focus: {
      onFocus: () => setFocused(true),
      onBlur: () => {
        setFocused(false)
        void saver.flush()
      },
    },
  }
}
