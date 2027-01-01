import { setupServer } from 'msw/node'
import { handlers } from '../mocks/handlers'

export const server = setupServer(...handlers)

export interface SentRequest {
  method: string
  path: string
  query: string
}

/** Запросы, ушедшие на сервер за текущий тест. */
export const sent: SentRequest[] = []

export const sentTo = (method: string, path: string | RegExp) =>
  sent.filter((r) => r.method === method && (typeof path === 'string' ? r.path === path : path.test(r.path)))

server.events.on('request:start', ({ request }) => {
  const url = new URL(request.url)
  sent.push({ method: request.method, path: url.pathname.replace('/api/v1', ''), query: url.search })
})
