package bot

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/quick"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

// Префиксы callback_data: «префикс:uuid», у завершения задним числом ещё «:unix».
const (
	cbTaskStart   = "ts"
	cbTaskDone    = "td"
	cbTaskSnooze1 = "t1" // на 10 минут
	cbTaskSnooze6 = "t6" // на 1 час
	cbTaskUndo    = "tx"
	cbRecStart    = "rs"
	cbRecDone     = "rd"
	cbRecSnooze1  = "r1"
	cbRecSnooze6  = "r6"
	cbKeepGoing   = "ac"
	cbPause       = "ap"
	cbFinish      = "af"
	cbFinishAt    = "ae"
	cbTokenNew    = "kn"
	cbTokenRevoke = "kr"
)

// Esc экранирует пользовательский текст для HTML и обрезает слишком длинный:
// сообщение Telegram ограничено 4096 символами.
func Esc(s string, limit int) string { return html.EscapeString(cut(s, limit)) }

func cut(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit-1]) + "…"
	}
	return s
}

// Plural выбирает форму слова: 1 час, 2 часа, 5 часов.
func Plural(n int, one, few, many string) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return few
	}
	return many
}

// Minutes — «10 мин», «1 час», «1 час 30 мин».
func Minutes(n int) string {
	h, m := n/60, n%60
	var parts []string
	if h > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", h, Plural(h, "час", "часа", "часов")))
	}
	if m > 0 || h == 0 {
		parts = append(parts, fmt.Sprintf("%d мин", m))
	}
	return strings.Join(parts, " ")
}

// Spent — затраченное время: «2ч 05м», «35м».
func Spent(seconds int) string {
	m := seconds / 60
	if m < 60 {
		return fmt.Sprintf("%dм", m)
	}
	return fmt.Sprintf("%dч %02dм", m/60, m%60)
}

// clock — «13:20» для сегодняшнего момента, иначе «пт 1 января, 13:20».
func clock(t, now time.Time, loc *time.Location) string {
	t, now = t.In(loc), now.In(loc)
	hhmm := t.Format("15:04")
	if t.Format(quick.DateLayout) == now.Format(quick.DateLayout) {
		return hhmm
	}
	return quick.DateLabel(t.Format(quick.DateLayout), now) + ", " + hhmm
}

// webAppButton открывает WebApp. Telegram принимает только адреса HTTPS,
// поэтому без внешнего адреса кнопки нет.
func webAppButton(publicURL, text, query string) []telegram.Button {
	if !strings.HasPrefix(publicURL, "https://") {
		return nil
	}
	return []telegram.Button{{Text: text, WebApp: &telegram.WebApp{URL: publicURL + "/" + query}}}
}

func keyboard(rows ...[]telegram.Button) telegram.Keyboard {
	var kb telegram.Keyboard
	for _, r := range rows {
		if len(r) > 0 {
			kb = append(kb, r)
		}
	}
	return kb
}

func btn(text, prefix, id string) telegram.Button {
	return telegram.Button{Text: text, Data: prefix + ":" + id}
}

// OpenPlanner — единственная кнопка «Открыть планировщик».
func OpenPlanner(publicURL string) telegram.Keyboard {
	return keyboard(webAppButton(publicURL, "Открыть планировщик", ""))
}

// ReminderKind — о чём напоминание.
type ReminderKind string

// Виды напоминаний.
const (
	KindTask      ReminderKind = "task"
	KindRecurring ReminderKind = "recurring"
)

// Reminder — данные напоминания о деле или регулярном деле.
type Reminder struct {
	Kind     ReminderKind
	ID       string
	Title    string
	Start    time.Time // нулевое, если время у дела уже убрали
	Duration *int
	Tags     []string
}

// ReminderMessage — «Через 1 час: Стоматолог» с кнопками.
func ReminderMessage(r Reminder, now time.Time, loc *time.Location) (string, telegram.Keyboard) {
	head := "Напоминание"
	var details []string
	if !r.Start.IsZero() {
		left := int((r.Start.Sub(now) + time.Minute - 1) / time.Minute)
		if left > 0 {
			head = "Через " + Minutes(left)
		} else if now.Sub(r.Start) < time.Minute {
			head = "Сейчас"
		}
		start := r.Start.In(loc)
		day := start.Format(quick.DateLayout)
		label := quick.DateLabel(day, now.In(loc))
		switch today := now.In(loc).Format(quick.DateLayout); day {
		case today:
			label = "сегодня"
		case app.AddDays(today, 1):
			label = "завтра"
		}
		details = append(details, label+", "+quick.TimeRange(start.Format("15:04"), r.Duration))
	}
	if len(r.Tags) > 0 {
		details = append(details, "#"+strings.Join(r.Tags, " #"))
	}
	text := "<b>" + head + ": " + Esc(r.Title, 200) + "</b>"
	if len(details) > 0 {
		text += "\n" + Esc(strings.Join(details, " · "), 1000)
	}
	start, done, snooze1, snooze6 := cbTaskStart, cbTaskDone, cbTaskSnooze1, cbTaskSnooze6
	if r.Kind == KindRecurring {
		start, done, snooze1, snooze6 = cbRecStart, cbRecDone, cbRecSnooze1, cbRecSnooze6
	}
	return text, keyboard(
		[]telegram.Button{btn("Начать", start, r.ID), btn("Готово", done, r.ID)},
		[]telegram.Button{btn("Отложить на 10 мин", snooze1, r.ID), btn("Отложить на 1 ч", snooze6, r.ID)},
	)
}

// FinishOptions — варианты «Закончил в ЧЧ:00»: до двух последних целых часов
// до текущего момента, которые позже начала отрезка; по возрастанию.
func FinishOptions(start, now time.Time, loc *time.Location) []time.Time {
	local := now.In(loc)
	h := local.Add(-time.Duration(local.Minute())*time.Minute - time.Duration(local.Second())*time.Second - time.Duration(local.Nanosecond()))
	if !h.Before(now) {
		h = h.Add(-time.Hour)
	}
	var out []time.Time
	for range 2 {
		if h.After(start) {
			out = append([]time.Time{h}, out...)
		}
		h = h.Add(-time.Hour)
	}
	return out
}

// TimerMessage — напоминание о забытом таймере.
func TimerMessage(a *app.Activity, started, now time.Time, loc *time.Location, publicURL string) (string, telegram.Keyboard) {
	hours := int(now.Sub(started) / time.Hour)
	text := fmt.Sprintf("<b>«%s» идёт уже %d %s</b>\nНачато в %s. Всё ещё занимаешься?",
		Esc(a.Title, 200), hours, Plural(hours, "час", "часа", "часов"), clock(started, now, loc))
	var finish []telegram.Button
	for _, t := range FinishOptions(started, now, loc) {
		finish = append(finish, telegram.Button{
			Text: "Закончил в " + t.In(loc).Format("15:04"),
			Data: fmt.Sprintf("%s:%s:%d", cbFinishAt, a.ID, t.Unix()),
		})
	}
	return text, keyboard(
		[]telegram.Button{btn("Да, продолжаю", cbKeepGoing, a.ID), btn("Пауза сейчас", cbPause, a.ID)},
		finish,
		webAppButton(publicURL, "Указать другое время", "?activity="+a.ID),
	)
}

// sectionLimit и itemLimit держат сводки в пределах одного сообщения.
const (
	sectionLimit = 10
	itemLimit    = 60
)

func section(title string, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	more := ""
	if n := len(lines) - sectionLimit; n > 0 {
		lines = lines[:sectionLimit]
		more = fmt.Sprintf("\n…и ещё %d", n)
	}
	return "\n\n<b>" + title + "</b>\n• " + strings.Join(lines, "\n• ") + more
}

func pausedLines(list []app.Activity) []string {
	var out []string
	for _, a := range list {
		out = append(out, Esc(a.Title, itemLimit)+" — "+Spent(a.TotalSeconds))
	}
	return out
}

func taskLine(t app.Task) string {
	line := Esc(t.Title, itemLimit)
	if t.Time != nil {
		line = quick.TimeRange(*t.Time, t.DurationMinutes) + " " + line
	}
	if t.CarriedDays > 0 {
		line += fmt.Sprintf(" (перенесено, %d-й день)", t.CarriedDays+1)
	}
	return line
}

func openTasks(list []app.Task) []string {
	var out []string
	for _, t := range list {
		if t.Status == "open" {
			out = append(out, taskLine(t))
		}
	}
	return out
}

// MorningMessage — утренняя сводка; пустая строка — отправлять нечего.
func MorningMessage(d *app.DayView, now time.Time, loc *time.Location) string {
	var recs []string
	for _, r := range d.Recurring {
		line := Esc(r.Recurring.Title, itemLimit)
		if r.Recurring.Time != nil {
			line = *r.Recurring.Time + " " + line
		}
		recs = append(recs, line)
	}
	body := section("На паузе", pausedLines(d.Paused)) +
		section("По времени", openTasks(d.Timed)) +
		section("На сегодня", openTasks(d.Tasks)) +
		section("Регулярные", recs)
	if body == "" {
		return ""
	}
	return "<b>Доброе утро: " + quick.DateLabel(d.Date, now.In(loc)) + "</b>" + body
}

// EveningMessage — вечерний итог; пустая строка — отправлять нечего.
func EveningMessage(r *app.EveningReport, date string, now time.Time, loc *time.Location) string {
	var done, tags []string
	if r.Done > 0 {
		done = append(done, fmt.Sprintf("%d %s", r.Done, Plural(r.Done, "дело", "дела", "дел")))
	}
	if r.Entries > 0 {
		done = append(done, fmt.Sprintf("%d %s", r.Entries, Plural(r.Entries, "подход", "подхода", "подходов")))
	}
	for _, t := range r.ByTag {
		name := "без тега"
		if t.Tag != nil {
			name = "#" + Esc(*t.Tag, itemLimit)
		}
		tags = append(tags, name+" — "+Spent(t.Seconds))
	}
	body := section("Сделано", done) +
		section("Время: "+Spent(r.Total), tags) +
		section("Переезжает на завтра", openTasks(r.Moving)) +
		section("На паузе", pausedLines(r.Paused))
	if body == "" {
		return ""
	}
	return "<b>Итог дня: " + quick.DateLabel(date, now.In(loc)) + "</b>" + body
}
