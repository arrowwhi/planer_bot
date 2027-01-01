import { fromZoned } from '../lib/time'
import type { Db } from './db'

const TZ = 'Europe/Moscow'
const at = (date: string, time: string) => fromZoned(date, time, TZ)

const MON = '2026-12-28'
const TUE = '2026-12-29'
const WED = '2026-12-30'
const THU = '2026-12-31'

/** Начальные данные: те же дела и занятия, что на макете. */
export function seed(db: Db): void {
  db.settings = {
    timezone: TZ,
    default_remind_minutes: 10,
    timer_reminder_hours: 3,
    morning_summary: { enabled: true, time: '08:00' },
    evening_summary: { enabled: true, time: '21:30' },
  }

  const task = (title: string, date: string | null, tags: string[] = [], extra = {}) =>
    db.createTask({ title, date, tags, ...extra })

  const call = task('Созвон с банком', THU, [], { time: '11:00', duration_minutes: 30 })
  call.completed_at = at(THU, '11:36')
  task('Стоматолог', THU, ['здоровье'], {
    time: '15:00',
    duration_minutes: 60,
    remind_mode: 'custom',
    remind_minutes: 60,
  })
  task('Купить подарки', THU, ['дом'])
  task('Оплатить интернет', TUE, ['финансы'])
  task('Ответить Оле по договору', THU, ['работа'])

  task('Разобрать антресоль', null, ['дом'])
  task('Выбрать курс по Go', null, ['учёба'])
  task('Продлить загранпаспорт', null)
  task('Починить велосипед', null)

  const english = db.createRecurring({
    title: 'Английский',
    tags: ['учёба'],
    time: '08:00',
    note: 'Учебник English File Upper, сейчас юнит 13.\nСлова повторять в Anki перед занятием.',
  })
  db.createRecurring({ title: 'Зарядка' })
  db.createRecurring({ title: 'Витамины' })
  db.createRecurring({ title: 'Зал', weekdays: [1, 3, 5], time: '19:00' })

  const check = db.addCheck(english.id, MON, 'аудирование в дороге')
  check.created_at = at(MON, '09:10')

  const finished = (title: string, tags: string[], date: string, from: string, to: string, comment?: string) => {
    const activity = db.createActivity({
      title,
      tags,
      state: 'finished',
      finished_at: at(date, to),
      created_at: at(date, from),
      recurring_id: title === english.title ? english.id : null,
    })
    db.addSegment(activity.id, at(date, from), at(date, to), comment)
  }

  finished('Обед с командой', ['работа'], '2026-12-12', '13:00', '14:00')

  finished('Дорога', [], MON, '09:00', '09:30')
  finished('Созвон с командой', ['работа'], MON, '10:00', '11:30')
  finished('Презентация', ['работа'], MON, '12:00', '13:45')
  finished('Дорога', [], MON, '18:00', '18:25')

  const mail = db.createActivity({ title: 'Разбор почты', tags: ['работа'], created_at: at(TUE, '09:30') })
  db.addSegment(mail.id, at(TUE, '09:30'), at(TUE, '10:05'), 'дошёл до писем за ноябрь')
  finished('Презентация', ['работа'], TUE, '10:30', '12:08')
  finished('Обед', ['быт'], TUE, '13:00', '13:30')
  finished('Магазин', ['быт'], TUE, '18:30', '18:36')
  finished('Лекция по Go', ['учёба'], TUE, '20:00', '20:55')

  finished('Английский', ['учёба'], WED, '08:10', '08:40')
  finished('Код-ревью', ['работа'], WED, '10:00', '11:20')
  finished('Обед', ['быт'], WED, '13:00', '13:30')
  finished('Магазин', ['быт'], WED, '19:00', '19:05')
  finished('Английский', ['учёба'], WED, '21:00', '21:15', 'только слова')

  finished('Английский', ['учёба'], THU, '08:15', '08:40', 'прошёл юнит 12')
  const report = db.createActivity({
    title: 'Отчёт за квартал',
    tags: ['работа'],
    state: 'running',
    created_at: at(THU, '09:10'),
  })
  db.addSegment(report.id, at(THU, '09:10'), at(THU, '09:50'), 'собрал цифры')
  db.addSegment(report.id, at(THU, '10:05'), at(THU, '10:45'), 'остановился на разделе 3')
  db.addSegment(report.id, at(THU, '13:20'), null)
  finished('Дорога', [], THU, '11:00', '11:35')
  finished('Обед', ['быт'], THU, '12:20', '12:49')
}
