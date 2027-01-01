import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { serverNow, syncServerTime, useNow } from './clock'

const SERVER = Date.parse('2026-12-31T11:00:00Z')

describe('часы сервера', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    // Часы устройства спешат на два часа.
    vi.setSystemTime(SERVER + 2 * 3600_000)
    syncServerTime(new Date(SERVER).toISOString())
  })

  it('исправляют ошибку часов устройства', () => {
    expect(serverNow()).toBe(SERVER)
  })

  it('не дёргаются из-за задержки сети меньше секунды', () => {
    syncServerTime(new Date(SERVER - 400).toISOString())
    expect(serverNow()).toBe(SERVER)
  })

  it('тикают вровень с началом отсчёта', () => {
    const { result } = renderHook(() => useNow(1000, SERVER - 300))
    act(() => vi.advanceTimersByTime(700))
    expect(result.current).toBe(SERVER + 700)
  })

  it('после сна приложения показывают настоящее время, а не число тиков', () => {
    const { result } = renderHook(() => useNow(1000))
    // Таймеры стояли полчаса, часы шли.
    vi.setSystemTime(Date.now() + 1800_000)
    act(() => void document.dispatchEvent(new Event('visibilitychange')))
    expect(result.current).toBe(SERVER + 1800_000)
  })
})
