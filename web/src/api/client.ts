import createClient from 'openapi-fetch'
import { getInitData } from '../lib/telegram'
import type { paths } from './schema'
import type { ErrorBody, SegmentConflict } from './types'

function authInitData(): string {
  const real = getInitData()
  if (real) return real
  if (import.meta.env.MODE === 'mock') return 'mock'
  return import.meta.env.DEV ? (import.meta.env.VITE_DEV_INIT_DATA ?? '') : ''
}

export const api = createClient<paths>({
  baseUrl: `${location.origin}/api/v1`,
  // fetch берётся в момент вызова, чтобы его могли подменить моки.
  // keepalive даёт автосохранению дойти до сервера, даже если приложение закрывают.
  fetch: (request) => globalThis.fetch(request, request.method === 'PATCH' ? { keepalive: true } : undefined),
})

api.use({
  onRequest({ request }) {
    const initData = authInitData()
    if (initData) request.headers.set('Authorization', `tma ${initData}`)
    return request
  },
})

export class ApiError extends Error {
  readonly status: number
  readonly body: unknown

  constructor(status: number, body: unknown) {
    super(readMessage(body) ?? `Ошибка сервера (${status})`)
    this.name = 'ApiError'
    this.status = status
    this.body = body
  }

  /** Отрезки из ответа 409 о пересечении; null, если ответ не об этом. */
  get conflicts(): SegmentConflict[] | null {
    if (this.status !== 409 || typeof this.body !== 'object' || this.body === null) return null
    const { conflicts } = this.body as { conflicts?: SegmentConflict[] }
    return Array.isArray(conflicts) ? conflicts : null
  }
}

function readMessage(body: unknown): string | undefined {
  if (typeof body !== 'object' || body === null) return undefined
  return (body as { error?: Partial<ErrorBody> | null }).error?.message
}

/** Возвращает тело успешного ответа, иначе бросает ApiError. */
export async function unwrap<T>(
  promise: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<T> {
  const { data, error, response } = await promise
  if (!response.ok) throw new ApiError(response.status, error)
  return data as T
}

/** Сервер отказал по существу: повтор того же запроса ничего не изменит. */
export const isRefusal = (error: unknown) => error instanceof ApiError && [400, 404, 409, 422].includes(error.status)

export const isNotFound = (error: unknown) => error instanceof ApiError && error.status === 404

export function errorText(error: unknown): string {
  if (error instanceof ApiError) return error.message
  return 'Нет связи с сервером. Попробуй ещё раз'
}
