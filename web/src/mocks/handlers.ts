import { HttpResponse, http } from 'msw'
import type { paths } from '../api/schema'
import { MockError, db } from './db'
import { parseQuick } from './parser'

// Типы путей, тел и ответов берутся из контракта: расхождение с ним ловит tsc.
type Method = 'get' | 'post' | 'patch' | 'delete'
type Operation<P extends keyof paths, M extends Method> = NonNullable<paths[P][M]>
type Responses<O> = O extends { responses: infer R } ? R : never
type Json<T> = T extends { content: { 'application/json': infer B } } ? B : undefined
type RequestBody<O> = O extends { requestBody?: infer B } ? Json<NonNullable<B>> : never

interface Context<O> {
  id: string
  params: Record<string, string>
  query: URLSearchParams
  body: RequestBody<O>
  reply<S extends keyof Responses<O> & number>(status: S, body: Json<Responses<O>[S]>): Response
}

function on<M extends Method, P extends keyof paths>(
  method: M,
  path: P,
  handle: (ctx: Context<Operation<P, M>>) => Response,
) {
  const url = `*/api/v1${path.replace(/\{(\w+)\}/g, ':$1')}`
  return http[method](url, async ({ request, params }) => {
    const text = await request.text()
    const reply = (status: number, body: unknown) =>
      body === undefined ? new HttpResponse(null, { status }) : HttpResponse.json(body as object, { status })
    try {
      return handle({
        id: String(params.id),
        params: params as Record<string, string>,
        query: new URL(request.url).searchParams,
        body: (text ? JSON.parse(text) : {}) as RequestBody<Operation<P, M>>,
        reply,
      })
    } catch (e) {
      if (e instanceof MockError) return reply(e.status, e.body)
      throw e
    }
  })
}

const user = () => ({
  id: '00000000-0000-4000-9000-000000000001',
  telegram_id: 1,
  first_name: 'Тест',
  username: null,
  settings: db.settings,
})

const optional = (query: URLSearchParams, name: string) => query.get(name) ?? undefined
const trims = (query: URLSearchParams) => query.get('on_overlap') === 'trim'

/** Постраничная выдача: курсор — номер первой записи. */
function page<T>(items: T[], query: URLSearchParams) {
  const from = Number(query.get('cursor') ?? 0)
  const to = from + Number(query.get('limit') ?? 50)
  return { items: items.slice(from, to), next_cursor: to < items.length ? String(to) : null }
}

export const handlers = [
  on('get', '/healthz', ({ reply }) => reply(200, { status: 'ok' })),
  on('get', '/me', ({ reply }) => reply(200, user())),
  on('patch', '/me/settings', ({ body, reply }) => {
    db.settings = { ...db.settings, ...body }
    return reply(200, user())
  }),

  on('get', '/days/{date}', ({ params, query, reply }) =>
    reply(200, db.day(params.date === 'today' ? db.today() : params.date!, optional(query, 'tag'))),
  ),

  on('get', '/tasks', ({ query, reply }) =>
    reply(
      200,
      page(
        db.listTasks({
          date: optional(query, 'date'),
          backlog: query.get('backlog') === 'true',
          status: optional(query, 'status'),
          tag: optional(query, 'tag'),
        }),
        query,
      ),
    ),
  ),
  on('post', '/tasks', ({ body, reply }) =>
    reply(201, db.taskView(db.createTask({ ...body, date: body.date === undefined ? db.today() : body.date }))),
  ),
  on('post', '/tasks/parse', ({ body, reply }) => reply(200, parseQuick(body.text, db.today(), body.context))),
  on('post', '/tasks/quick', ({ body, reply }) => {
    const parsed = parseQuick(body.text, db.today(), body.context)
    if (!parsed.ok) return reply(422, parsed)
    const { title = '', date = null, time, duration_minutes, tags } = parsed
    return reply(201, db.taskView(db.createTask({ title, date, time, duration_minutes, tags })))
  }),
  on('get', '/tasks/{id}', ({ id, reply }) => reply(200, db.taskView(db.liveTask(id)))),
  on('patch', '/tasks/{id}', ({ id, body, reply }) => reply(200, db.taskView(db.patchTask(id, body)))),
  on('delete', '/tasks/{id}', ({ id, reply }) => {
    db.liveTask(id).deleted = true
    return reply(204, undefined)
  }),
  on('post', '/tasks/{id}/restore', ({ id, reply }) => {
    const row = db.task(id)
    row.deleted = false
    return reply(200, db.taskView(row))
  }),
  on('post', '/tasks/{id}/complete', ({ id, reply }) => reply(200, db.taskView(db.completeTask(id)))),
  on('post', '/tasks/{id}/reopen', ({ id, reply }) => {
    const row = db.liveTask(id)
    row.completed_at = null
    return reply(200, db.taskView(row))
  }),

  on('get', '/recurring', ({ query, reply }) =>
    reply(200, {
      items: db.recurring
        .filter((r) => r.deleted_at === null || query.get('include_archived') === 'true')
        .map((r) => db.recurringView(r)),
    }),
  ),
  on('post', '/recurring', ({ body, reply }) => reply(201, db.recurringView(db.createRecurring(body)))),
  on('get', '/recurring/{id}', ({ id, reply }) => reply(200, db.recurringView(db.recurringRow(id)))),
  on('patch', '/recurring/{id}', ({ id, body, reply }) => reply(200, db.recurringView(db.patchRecurring(id, body)))),
  on('delete', '/recurring/{id}', ({ id, reply }) => {
    db.recurringRow(id).deleted_at = db.now()
    return reply(204, undefined)
  }),
  on('post', '/recurring/{id}/restore', ({ id, reply }) => {
    const row = db.recurringRow(id, true)
    row.deleted_at = null
    return reply(200, db.recurringView(row))
  }),
  on('get', '/recurring/{id}/entries', ({ id, query, reply }) => {
    const from = query.get('from') ?? ''
    const to = query.get('to') ?? '9999'
    return reply(200, page(db.entries(id).filter((e) => e.date >= from && e.date <= to), query))
  }),
  on('post', '/recurring/{id}/entries', ({ id, body, reply }) =>
    reply(201, db.checkView(db.addCheck(id, body?.date, body?.comment))),
  ),
  on('patch', '/recurring/{id}/entries/{entryId}', ({ params, body, reply }) => {
    const row = db.check(params.entryId!)
    row.comment = body.comment
    return reply(200, db.checkView(row))
  }),
  on('delete', '/recurring/{id}/entries/{entryId}', ({ params, reply }) => {
    const row = db.check(params.entryId!)
    db.checks = db.checks.filter((c) => c !== row)
    return reply(204, undefined)
  }),

  on('get', '/activities', ({ query, reply }) => {
    const from = query.get('from') ?? ''
    const to = query.get('to') ?? '9999'
    const [state, tag] = [query.get('state'), query.get('tag')]
    const items = db.activities
      .map((a) => db.activityView(a))
      .filter((a) => (!state || a.state === state) && (!tag || a.tags.includes(tag)))
      .filter((a) =>
        a.segments.some((s) => {
          const date = db.dateOf(Date.parse(s.started_at))
          return date >= from && date <= to
        }),
      )
      .sort((a, b) => b.segments.at(-1)!.started_at.localeCompare(a.segments.at(-1)!.started_at))
    return reply(200, page(items, query))
  }),
  on('get', '/activities/current', ({ reply }) => {
    const row = db.current()
    return reply(200, { activity: row ? db.activityView(row) : null })
  }),
  on('get', '/activities/suggest', ({ query, reply }) => reply(200, db.suggest(optional(query, 'q')))),
  on('post', '/activities/start', ({ body, reply }) => {
    const { activity, paused } = db.start(body)
    return reply(200, { activity: db.activityView(activity), paused: paused && db.activityView(paused) })
  }),
  on('get', '/activities/{id}', ({ id, reply }) => reply(200, db.activityView(db.activity(id)))),
  on('patch', '/activities/{id}', ({ id, body, reply }) => {
    const row = db.activity(id)
    Object.assign(row, body)
    return reply(200, db.activityView(row))
  }),
  on('delete', '/activities/{id}', ({ id, reply }) => {
    db.deleteActivity(id)
    return reply(204, undefined)
  }),
  on('post', '/activities/{id}/pause', ({ id, body, reply }) => reply(200, db.activityView(db.pause(id, body)))),
  on('post', '/activities/{id}/finish', ({ id, body, reply }) => {
    const row = db.activity(id)
    db.stop(row, 'finished', body)
    if (body?.complete_task && row.task_id) db.completeTask(row.task_id)
    return reply(200, db.activityView(row))
  }),
  on('post', '/activities/{id}/reopen', ({ id, reply }) => reply(200, db.activityView(db.reopenActivity(id)))),
  on('post', '/activities/{id}/segments', ({ id, body, query, reply }) => {
    const trimmed = db.insertSegment(id, body, trims(query))
    return reply(201, { activity: db.activityView(db.activity(id)), trimmed })
  }),
  on('patch', '/segments/{id}', ({ id, body, query, reply }) => {
    const { activity, trimmed } = db.patchSegment(id, body, trims(query))
    return reply(200, { activity: db.activityView(activity), trimmed })
  }),
  on('delete', '/segments/{id}', ({ id, reply }) => {
    db.deleteSegment(id)
    return reply(204, undefined)
  }),

  on('get', '/journal/day', ({ query, reply }) =>
    reply(200, db.journalDay(query.get('date')!, optional(query, 'tag'))),
  ),
  on('get', '/journal/week', ({ query, reply }) => reply(200, db.journalWeek(query.get('date')!))),
  on('get', '/tags', ({ query, reply }) => reply(200, { items: db.tags(optional(query, 'q')) })),
]
