import { useCallback, useEffect, useLayoutEffect, useRef } from 'react'
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { showBackButton, useHasBackButton } from '../lib/telegram'

export const isNested = (path: string) => /^\/(start|segment|recurring|task)(\/|$)/.test(path)

/** Назад по истории, а если приложение открыли сразу на вложенном экране — на «Сегодня». */
export function useGoBack(): () => void {
  const navigate = useNavigate()
  return useCallback(() => {
    const index = (window.history.state as { idx?: number } | null)?.idx ?? 0
    if (index > 0) navigate(-1)
    else navigate('/', { replace: true })
  }, [navigate])
}

/** Системная кнопка «Назад» Telegram на вложенных экранах. */
export function useTelegramBack(): void {
  const nested = isNested(useLocation().pathname)
  const goBack = useGoBack()
  const available = useHasBackButton()
  useEffect(() => (nested && available ? showBackButton(goBack) : undefined), [nested, available, goBack])
}

/** Меняет параметры адреса без новой записи в истории. undefined убирает параметр. */
export function useParamsState() {
  const [params, setParams] = useSearchParams()
  const update = useCallback(
    (changes: Record<string, string | undefined>) =>
      setParams(
        (previous) => {
          const next = new URLSearchParams(previous)
          for (const [key, value] of Object.entries(changes)) {
            if (value === undefined) next.delete(key)
            else next.set(key, value)
          }
          return next
        },
        { replace: true },
      ),
    [setParams],
  )
  return [params, update] as const
}

const scrollPositions = new Map<string, number>()

/** Возвращает прокрутку на место при переходе «Назад». */
export function useScrollMemory() {
  const ref = useRef<HTMLElement>(null)
  const { key } = useLocation()
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const saved = scrollPositions.get(key)
    if (saved !== undefined) el.scrollTop = saved
    const remember = () => scrollPositions.set(key, el.scrollTop)
    el.addEventListener('scroll', remember, { passive: true })
    return () => el.removeEventListener('scroll', remember)
  }, [key])
  return ref
}
