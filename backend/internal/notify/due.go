package notify

import (
	"fmt"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
	"github.com/arrowwhi/planer_bot/backend/internal/quick"
)

const (
	// lateWindow — сколько напоминание ещё имеет смысл после своего момента.
	lateWindow = 10 * time.Minute
	// summaryWindow — окно отправки сводки после заданного времени.
	summaryWindow = time.Hour
)

// due — напоминание, которое пора отправить, и его ключ для защиты от повторов.
type due struct {
	key      string
	reminder bot.Reminder
}

// remindDue: пора ли напомнить о начале в start за minutes минут.
func remindDue(start time.Time, minutes int, now time.Time) bool {
	at := start.Add(-time.Duration(minutes) * time.Minute)
	return !now.Before(at) && now.Before(start.Add(lateWindow))
}

// snoozeDue: пора ли повторить отложенное напоминание.
func snoozeDue(until *time.Time, now time.Time) bool {
	return until != nil && !now.Before(*until) && now.Before(until.Add(lateWindow))
}

// taskReminders — наступившие напоминания о делах. Дела передаются открытые и неудалённые.
func taskReminders(tasks []app.Task, now time.Time, loc *time.Location) []due {
	var out []due
	for _, t := range tasks {
		r := bot.Reminder{Kind: bot.KindTask, ID: t.ID, Title: t.Title, Duration: t.DurationMinutes, Tags: t.Tags}
		if t.Date != nil && t.Time != nil {
			r.Start = app.LocalTime(*t.Date, *t.Time, loc)
			if m := t.EffectiveRemindMinutes; m != nil && remindDue(r.Start, *m, now) {
				out = append(out, due{fmt.Sprintf("task:%s:%s:%s:%d", t.ID, *t.Date, *t.Time, *m), r})
			}
		}
		if snoozeDue(t.SnoozedUntil, now) {
			if t.Date != nil && t.Time != nil && *t.Date <= now.In(loc).Format(quick.DateLayout) {
				// Автоперенос мог сдвинуть дело на новый день, пока напоминание было отложено.
				// У дела с будущей датой остаётся его настоящее начало.
				r.Start = nearestStart(*t.Time, now, loc)
			}
			out = append(out, due{fmt.Sprintf("snooze:task:%s:%d", t.ID, t.SnoozedUntil.Unix()), r})
		}
	}
	return out
}

// recurringReminders — наступившие напоминания о регулярных делах за вчера, сегодня и завтра:
// напоминание о раннем деле приходит накануне, а окно позднего дела переходит через полночь.
func recurringReminders(list []app.Recurring, now time.Time, loc *time.Location) []due {
	var out []due
	today := now.In(loc).Format(quick.DateLayout)
	for _, rec := range list {
		r := bot.Reminder{Kind: bot.KindRecurring, ID: rec.ID, Title: rec.Title, Tags: rec.Tags}
		if m := rec.EffectiveRemindMinutes; m != nil && rec.Time != nil {
			for shift := -1; shift <= 1; shift++ {
				date := app.AddDays(today, shift)
				r.Start = app.LocalTime(date, *rec.Time, loc)
				if rec.OnDate(date) && remindDue(r.Start, *m, now) {
					out = append(out, due{fmt.Sprintf("rec:%s:%s:%s:%d", rec.ID, date, *rec.Time, *m), r})
				}
			}
		}
		if snoozeDue(rec.SnoozedUntil, now) {
			r.Start = time.Time{}
			if rec.Time != nil {
				r.Start = nearestStart(*rec.Time, now, loc)
			}
			out = append(out, due{fmt.Sprintf("snooze:recurring:%s:%d", rec.ID, rec.SnoozedUntil.Unix()), r})
		}
	}
	return out
}

// nearestStart — ближайшее к now наступление времени суток: отложенное напоминание
// могло перейти через полночь.
func nearestStart(hhmm string, now time.Time, loc *time.Location) time.Time {
	today := now.In(loc).Format(quick.DateLayout)
	best := app.LocalTime(today, hhmm, loc)
	for _, shift := range []int{-1, 1} {
		if t := app.LocalTime(app.AddDays(today, shift), hhmm, loc); t.Sub(now).Abs() < best.Sub(now).Abs() {
			best = t
		}
	}
	return best
}

// timerCount — сколько полных порогов длится идущий отрезок; 0 — напоминать рано.
func timerCount(started, now time.Time, hours int) int {
	if hours < 1 || now.Before(started) {
		return 0
	}
	return int(now.Sub(started) / (time.Duration(hours) * time.Hour))
}

// summaryDue: идёт ли окно отправки сводки; date — день, к которому она относится.
// Окно поздней сводки может перейти через полночь, тогда это вчерашний день.
func summaryDue(hhmm string, now time.Time, loc *time.Location) (date string, ok bool) {
	today := now.In(loc).Format(quick.DateLayout)
	for _, d := range []string{today, app.AddDays(today, -1)} {
		at := app.LocalTime(d, hhmm, loc)
		if !now.Before(at) && now.Before(at.Add(summaryWindow)) {
			return d, true
		}
	}
	return "", false
}
