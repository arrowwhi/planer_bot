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
  isRefusal: (error: unknown) => boolean
  /** Запрос что-то создаёт, и его повтор мог бы создать второе: после сбоя повторяет только сам пользователь. */
  isCreating?: () => boolean
}

type SaveOptions = Omit<Options, 'id' | 'initial'>

interface State {
  /** Ещё не записанный текст, включая тот, что сейчас отправляется. */
  unsaved: string | null
  error: unknown
  /**
   * Почему текст не отправляется сам: `refused` — сервер отказал, ждём правки текста;
   * `manual` — ждём кнопки под полем.
   */
  stopped: 'refused' | 'manual' | null
}

const DELAY = 600
const IDLE: State = { unsaved: null, error: null, stopped: null }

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
  private running: Promise<void> | null = null
  private readonly listeners = new Set<() => void>()

  constructor(id: string) {
    this.id = id
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }
  getState = () => this.state
  /** Действие не должно идти дальше: текст на экране ещё не записан, но запишется при повторе. */
  isBlocking = () => this.fields > 0 && this.state.unsaved !== null && !this.state.stopped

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
    const { error, stopped } = this.state
    this.set({ unsaved: value, error, stopped: stopped === 'manual' ? stopped : null })
    clearTimeout(this.timer)
    this.timer = setTimeout(() => void this.flush(), DELAY)
  }

  /** Отправляет несохранённое. `byUser` — повтор кнопкой, он снимает остановку. */
  flush(byUser = false): Promise<void> {
    clearTimeout(this.timer)
    if (this.running) return this.running
    if (this.state.stopped && !byUser) {
      // Причину пользователь видел под полем; после ухода с экрана такой текст отправлять некому.
      if (!this.fields) this.set(IDLE)
    } else if (this.state.unsaved !== null) {
      this.running = this.send()
      return this.running
    }
    this.forgetIfDone()
    return Promise.resolve()
  }

  private async send(): Promise<void> {
    let failed = false
    while (!failed && this.state.unsaved !== null) {
      const value = this.state.unsaved
      try {
        await this.options?.save(value)
        // Пока шёл запрос, текст могли изменить: тогда отправляем и его.
        this.set(this.state.unsaved === value ? IDLE : { ...IDLE, unsaved: this.state.unsaved })
      } catch (error) {
        const refused = this.options?.isRefusal(error)
        const stopped = refused ? 'refused' : this.options?.isCreating?.() ? 'manual' : null
        if (this.state.unsaved !== value && stopped !== 'manual') continue
        failed = true
        if (!this.fields) this.options?.onHiddenError(error, !stopped)
        this.set(!this.fields && stopped ? IDLE : { unsaved: this.state.unsaved, error, stopped })
      }
    }
    this.running = null
    this.forgetIfDone()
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
 * false — текст поля на экране не записан из-за временного сбоя. Отказ сервера и поля закрытых экранов
 * действий не останавливают: иначе одно поле заперло бы всё приложение.
 */
export async function flushSaves(): Promise<boolean> {
  const all = [...savers.values()]
  await Promise.all(all.map((s) => s.flush()))
  return !all.some((s) => s.isBlocking())
}

const flushAll = () => void flushSaves()
document.addEventListener('visibilitychange', flushAll)
window.addEventListener('pagehide', flushAll)
window.addEventListener('online', flushAll)

/**
 * Текстовое поле, которое сохраняется само: с задержкой, при потере фокуса и при уходе с экрана.
 * Новое значение с сервера подхватывает, только если пользователь не в поле и всё уже записано.
 */
export function useAutosave({ id, initial, save, onHiddenError, isRefusal, isCreating }: Options) {
  const [saver] = useState(() => saverFor(id))
  const { unsaved, error } = useSyncExternalStore(saver.subscribe, saver.getState)
  const [value, setValue] = useState(unsaved ?? initial)
  const [focused, setFocused] = useState(false)
  const [seen, setSeen] = useState(initial)

  if (initial !== seen) {
    setSeen(initial)
    if (!focused && unsaved === null) setValue(initial)
  }

  useLayoutEffect(() => saver.configure({ save, onHiddenError, isRefusal, isCreating }))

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
    retry: () => saver.flush(true),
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
