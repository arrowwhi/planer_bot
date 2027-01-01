import { useEffect, useState } from 'react'

// Часы устройства могут врать, поэтому всё «сейчас» считается от времени сервера.
let offset = 0
const listeners = new Set<() => void>()

export const serverNow = () => Date.now() + offset

export function syncServerTime(iso: string): void {
  const next = Date.parse(iso) - Date.now()
  // Расхождение меньше секунды — это задержка сети; не дёргаем из-за неё таймер.
  if (Number.isNaN(next) || Math.abs(next - offset) < 1000) return
  offset = next
  listeners.forEach((l) => l())
}

/**
 * Текущее время сервера с перерисовкой каждые `step` мс, вровень с `origin`.
 * Значение каждый раз берётся из часов, а не накапливается, поэтому не отстаёт в фоне.
 */
export function useNow(step: number, origin = 0): number {
  const [now, setNow] = useState(serverNow)
  useEffect(() => {
    let timeout: ReturnType<typeof setTimeout>
    const schedule = () => {
      clearTimeout(timeout)
      const passed = (((serverNow() - origin) % step) + step) % step
      timeout = setTimeout(tick, step - passed)
    }
    const tick = () => {
      setNow(serverNow())
      schedule()
    }
    schedule()
    listeners.add(tick)
    document.addEventListener('visibilitychange', tick)
    return () => {
      clearTimeout(timeout)
      listeners.delete(tick)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [step, origin])
  return now
}
