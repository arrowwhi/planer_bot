import { useEffect, useLayoutEffect, useState } from 'react'

type Save = (value: string) => Promise<unknown>

/** Откладывает сохранение текста и выполняет сохранения строго по очереди. */
class Saver {
  private pending: string | null = null
  private timer: ReturnType<typeof setTimeout> | undefined
  private queue: Promise<unknown> = Promise.resolve()
  private save: Save
  private readonly delay: number

  constructor(save: Save, delay: number) {
    this.save = save
    this.delay = delay
  }

  setSave(save: Save): void {
    this.save = save
  }

  push(value: string): void {
    this.pending = value
    clearTimeout(this.timer)
    this.timer = setTimeout(() => void this.flush(), this.delay)
  }

  flush(): Promise<unknown> {
    clearTimeout(this.timer)
    if (this.pending !== null) {
      const value = this.pending
      const save = this.save
      this.pending = null
      // Ошибку показывает сама функция сохранения, очередь из-за неё не останавливается.
      this.queue = this.queue.then(() => save(value)).catch(() => undefined)
    }
    return this.queue
  }
}

const active = new Set<Saver>()

/** Дописывает все несохранённые поля: вызывается перед действиями, которые от них зависят. */
export const flushSaves = () => Promise.all([...active].map((s) => s.flush()))

/** Текстовое поле, которое сохраняется само: с задержкой, при потере фокуса и при уходе с экрана. */
export function useAutosave(initial: string, save: Save, delay = 600) {
  const [value, setValue] = useState(initial)
  const [saver] = useState(() => new Saver(save, delay))

  useLayoutEffect(() => saver.setSave(save))

  useEffect(() => {
    const flush = () => void saver.flush()
    active.add(saver)
    document.addEventListener('visibilitychange', flush)
    window.addEventListener('pagehide', flush)
    return () => {
      document.removeEventListener('visibilitychange', flush)
      window.removeEventListener('pagehide', flush)
      active.delete(saver)
      flush()
    }
  }, [saver])

  return {
    value,
    /** Меняет значение и откладывает сохранение. */
    change(next: string) {
      setValue(next)
      saver.push(next)
    },
    flush: () => saver.flush(),
  }
}
