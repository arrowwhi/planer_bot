package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
)

var msk = mustZone("Europe/Moscow")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func local(d, h, m, s int) time.Time { return time.Date(2026, 12, d, h, m, s, 0, msk) }

func ptr[T any](v T) *T { return &v }

func TestTaskReminderWindow(t *testing.T) {
	task := app.Task{ID: "t", Title: "Врач", Date: ptr("2026-12-31"), Time: ptr("15:00"), EffectiveRemindMinutes: ptr(60)}
	cases := []struct {
		now  time.Time
		want int
	}{
		{local(31, 13, 59, 59), 0},
		{local(31, 14, 0, 0), 1},
		{local(31, 14, 40, 0), 1}, // сервис стоял — напомним с опозданием
		{local(31, 15, 9, 59), 1},
		{local(31, 15, 10, 0), 0},
	}
	for _, c := range cases {
		got := taskReminders([]app.Task{task}, c.now, msk)
		if len(got) != c.want {
			t.Errorf("%s: %d напоминаний", c.now, len(got))
		}
	}
	got := taskReminders([]app.Task{task}, local(31, 14, 0, 0), msk)
	if got[0].key != "task:t:2026-12-31:15:00:60" {
		t.Errorf("ключ %s", got[0].key)
	}

	task.EffectiveRemindMinutes = nil
	if got := taskReminders([]app.Task{task}, local(31, 14, 30, 0), msk); len(got) != 0 {
		t.Error("без напоминания ничего не отправляем")
	}
}

func TestReminderUsesUserTimezone(t *testing.T) {
	task := app.Task{ID: "t", Date: ptr("2026-12-31"), Time: ptr("15:00"), EffectiveRemindMinutes: ptr(10)}
	now := local(31, 14, 50, 0)
	if len(taskReminders([]app.Task{task}, now, msk)) != 1 {
		t.Error("в Москве пора")
	}
	if len(taskReminders([]app.Task{task}, now, mustZone("Asia/Tokyo"))) != 0 {
		t.Error("в Токио давно прошло")
	}
}

func TestReminderAcrossMidnight(t *testing.T) {
	task := app.Task{ID: "t", Date: ptr("2027-01-01"), Time: ptr("00:05"), EffectiveRemindMinutes: ptr(30)}
	if len(taskReminders([]app.Task{task}, local(31, 23, 35, 0), msk)) != 1 {
		t.Error("о деле в 00:05 напоминаем накануне")
	}
	// 31 декабря 2026 — четверг.
	early := app.Recurring{ID: "r", Time: ptr("00:05"), Weekdays: []int{5}, EffectiveRemindMinutes: ptr(30)}
	got := recurringReminders([]app.Recurring{early}, local(31, 23, 35, 0), msk)
	if len(got) != 1 || got[0].key != "rec:r:2027-01-01:00:05:30" {
		t.Errorf("%+v", got)
	}
	late := app.Recurring{ID: "r", Time: ptr("23:55"), Weekdays: []int{4}, EffectiveRemindMinutes: ptr(5)}
	got = recurringReminders([]app.Recurring{late}, local(32, 0, 3, 0), msk)
	if len(got) != 1 || got[0].key != "rec:r:2026-12-31:23:55:5" {
		t.Errorf("%+v", got)
	}
	late.Weekdays = []int{5}
	if got := recurringReminders([]app.Recurring{late}, local(32, 0, 3, 0), msk); len(got) != 0 {
		t.Errorf("вчера дело не было запланировано: %+v", got)
	}
}

func TestSnooze(t *testing.T) {
	until := local(31, 15, 0, 0)
	task := app.Task{ID: "t", Date: ptr("2026-12-31"), Time: ptr("13:00"), EffectiveRemindMinutes: ptr(10), SnoozedUntil: &until}
	for now, want := range map[time.Time]int{local(31, 14, 59, 59): 0, until: 1, local(31, 15, 9, 0): 1, local(31, 15, 10, 0): 0} {
		if got := taskReminders([]app.Task{task}, now, msk); len(got) != want {
			t.Errorf("%s: %+v", now, got)
		}
	}
	next := local(32, 0, 5, 0)
	rec := app.Recurring{ID: "r", Time: ptr("23:55"), SnoozedUntil: &next}
	got := recurringReminders([]app.Recurring{rec}, next, msk)
	if len(got) != 1 || !got[0].reminder.Start.Equal(local(31, 23, 55, 0)) {
		t.Errorf("отложенное через полночь относится ко вчерашнему началу: %+v", got)
	}
}

func TestTimerCount(t *testing.T) {
	start := local(31, 13, 20, 0)
	for after, want := range map[time.Duration]int{
		0: 0, 3*time.Hour - time.Second: 0, 3 * time.Hour: 1, 5 * time.Hour: 1, 6 * time.Hour: 2, 10 * time.Hour: 3, -time.Hour: 0,
	} {
		if got := timerCount(start, start.Add(after), 3); got != want {
			t.Errorf("%s: %d, ждали %d", after, got, want)
		}
	}
}

func TestFinishOptions(t *testing.T) {
	cases := []struct {
		start, now time.Time
		loc        *time.Location
		want       []string
	}{
		{local(31, 13, 20, 0), local(31, 16, 20, 0), msk, []string{"15:00", "16:00"}},
		{local(31, 15, 30, 0), local(31, 16, 40, 0), msk, []string{"16:00"}},
		{local(31, 16, 10, 0), local(31, 16, 50, 0), msk, nil},
		{local(31, 15, 0, 0), local(31, 16, 30, 0), msk, []string{"16:00"}},
		{local(31, 13, 0, 0), local(31, 16, 0, 0), msk, []string{"14:00", "15:00"}},
		{local(31, 22, 0, 0), local(32, 0, 30, 0), msk, []string{"23:00", "00:00"}},
		// Зона со сдвигом на полчаса: 16:20 по Москве — 18:50 в Калькутте.
		{local(31, 13, 20, 0), local(31, 16, 20, 0), mustZone("Asia/Kolkata"), []string{"17:00", "18:00"}},
	}
	for _, c := range cases {
		var got []string
		for _, x := range bot.FinishOptions(c.start, c.now, c.loc) {
			got = append(got, x.In(c.loc).Format("15:04"))
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, ждали %v", c.now, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, ждали %v", c.now, got, c.want)
			}
		}
	}
}

func TestSummaryWindow(t *testing.T) {
	cases := []struct {
		hhmm string
		now  time.Time
		date string
	}{
		{"09:00", local(31, 8, 59, 59), ""},
		{"09:00", local(31, 9, 0, 0), "2026-12-31"},
		{"09:00", local(31, 9, 59, 59), "2026-12-31"},
		{"09:00", local(31, 10, 0, 0), ""},
		{"23:30", local(32, 0, 10, 0), "2026-12-31"}, // окно перешло через полночь
		{"23:30", local(32, 0, 30, 0), ""},
	}
	for _, c := range cases {
		date, ok := summaryDue(c.hhmm, c.now, msk)
		if date != c.date || ok != (c.date != "") {
			t.Errorf("%s в %s: %q %v", c.hhmm, c.now, date, ok)
		}
	}
}

func TestReminderTexts(t *testing.T) {
	now := local(31, 14, 0, 20) // тик чуть позже расчётного момента
	r := bot.Reminder{Kind: bot.KindTask, ID: "t", Title: "Стоматолог", Start: local(31, 15, 0, 0), Duration: ptr(60), Tags: []string{"здоровье"}}
	text, _ := bot.ReminderMessage(r, now, msk)
	if want := "<b>Через 1 час: Стоматолог</b>\nсегодня, 15:00–16:00 · #здоровье"; text != want {
		t.Errorf("%q", text)
	}
	a := &app.Activity{ID: "a", Title: "Отчёт <за> квартал"}
	text, kb := bot.TimerMessage(a, local(31, 13, 20, 0), local(31, 16, 20, 5), msk, "https://planner.example")
	if want := "<b>«Отчёт &lt;за&gt; квартал» идёт уже 3 часа</b>\nНачато в 13:20. Всё ещё занимаешься?"; text != want {
		t.Errorf("%q", text)
	}
	if len(kb) != 3 || len(kb[1]) != 2 || kb[1][0].Text != "Закончил в 15:00" || kb[2][0].WebApp.URL != "https://planner.example/?activity=a" {
		t.Errorf("%+v", kb)
	}
}

func TestTickSurvivesPanic(t *testing.T) {
	// Сервис без базы паникует на первом же запросе.
	n := &Notifier{Service: app.New(nil, nil)}
	n.Tick(context.Background())
}

func TestSnoozedFutureTaskKeepsItsDate(t *testing.T) {
	until := local(31, 14, 0, 0)
	for date, want := range map[string]string{
		"2027-01-07": "чт 7 января, 15:00",
		"2026-12-31": "сегодня, 15:00",
	} {
		task := app.Task{ID: "t", Title: "Врач", Date: &date, Time: ptr("15:00"), SnoozedUntil: &until}
		got := taskReminders([]app.Task{task}, until, msk)
		if len(got) != 1 {
			t.Fatalf("%s: %+v", date, got)
		}
		if text, _ := bot.ReminderMessage(got[0].reminder, until, msk); !strings.Contains(text, want) {
			t.Errorf("%s: нет %q в %q", date, want, text)
		}
	}
}
