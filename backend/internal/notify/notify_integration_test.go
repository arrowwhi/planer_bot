package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
	"github.com/arrowwhi/planer_bot/backend/internal/testkit"
)

var ctx = context.Background()

func setup(t *testing.T) (*app.Service, *testkit.Clock, *app.User, *testkit.Telegram, *Notifier) {
	s, clock := testkit.Service(t)
	tg := &testkit.Telegram{}
	return s, clock, testkit.User(t, s, testkit.Alice), tg, &Notifier{Service: s, Telegram: tg, PublicURL: "https://planner.example"}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestReminderIsSentOnce(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	_, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Стоматолог", Time: app.Val("15:00"), RemindMinutes: app.Val(60)})
	check(t, err)
	n.Tick(ctx)
	if len(tg.Messages) != 0 {
		t.Fatalf("рано: %+v", tg.Messages)
	}
	clock.Set(local(31, 14, 0, 30))
	n.Tick(ctx)
	clock.Add(time.Minute)
	n.Tick(ctx)
	(&Notifier{Service: s, Telegram: tg}).Tick(ctx) // «перезапуск»
	if len(tg.Messages) != 1 || tg.Messages[0].ChatID != testkit.Alice || !strings.Contains(tg.Messages[0].Text, "Через 1 час: Стоматолог") {
		t.Fatalf("%+v", tg.Messages)
	}
}

func TestErrorsAndRetries(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	_, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00")})
	check(t, err)
	clock.Set(local(31, 14, 50, 0))

	tg.Err = &telegram.APIError{Code: 502}
	n.Tick(ctx)
	tg.Err = nil
	n.Tick(ctx)
	if len(tg.Messages) != 1 {
		t.Fatalf("после 5xx нужен повтор: %d", len(tg.Messages))
	}

	_, err = s.CreateTask(ctx, u, app.TaskCreate{Title: "Банк", Time: app.Val("15:00")})
	check(t, err)
	tg.Err = errors.New("таймаут")
	n.Tick(ctx)
	tg.Err = nil
	n.Tick(ctx)
	if len(tg.Messages) != 1 {
		t.Error("после сетевого сбоя повтора быть не должно")
	}
}

func TestTimerRepeatsEveryThreshold(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	title := "Отчёт"
	_, err := s.Start(ctx, u, app.ActivityStart{Title: &title})
	check(t, err)
	for range 6*60 + 5 { // шесть часов поминутно: 13:20–19:25
		clock.Add(time.Minute)
		n.Tick(ctx)
	}
	if len(tg.Messages) != 2 || !strings.Contains(tg.Messages[0].Text, "идёт уже 3 часа") || !strings.Contains(tg.Messages[1].Text, "идёт уже 6 часов") {
		t.Errorf("%+v", tg.Messages)
	}
}

func TestSummaries(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	clock.Set(local(31, 21, 0, 0))
	n.Tick(ctx)
	if len(tg.Messages) != 0 {
		t.Fatalf("пустой день: %+v", tg.Messages)
	}
	// Пустая сводка ключ не занимает: появились данные — итог уходит.
	task, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Оплатить интернет"})
	check(t, err)
	done, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Сделано"})
	check(t, err)
	_, err = s.Start(ctx, u, app.ActivityStart{TaskID: &done.ID})
	check(t, err)
	clock.Add(25 * time.Minute)
	_, err = s.CompleteTask(ctx, u, done.ID)
	check(t, err)
	n.Tick(ctx)
	n.Tick(ctx)
	if len(tg.Messages) != 1 {
		t.Fatalf("%+v", tg.Messages)
	}
	for _, want := range []string{"Итог дня", "1 дело", "без тега — 25м", "Переезжает на завтра", "Оплатить интернет"} {
		if !strings.Contains(tg.Messages[0].Text, want) {
			t.Errorf("нет %q в %q", want, tg.Messages[0].Text)
		}
	}

	clock.Set(local(32, 9, 5, 0))
	n.Tick(ctx)
	n.Tick(ctx)
	if len(tg.Messages) != 2 {
		t.Fatalf("утро: %+v", tg.Messages)
	}
	m := tg.Messages[1]
	if !strings.Contains(m.Text, "Оплатить интернет (перенесено, 2-й день)") || strings.Contains(m.Text, "Сделано") {
		t.Errorf("%q", m.Text)
	}
	if b := m.Button(t, "Открыть планировщик"); b.WebApp == nil {
		t.Error("кнопка должна открывать WebApp")
	}
	if got, err := s.Task(ctx, u, task.ID); err != nil || got.CarriedDays != 1 {
		t.Errorf("тик должен переносить дела: %+v %v", got, err)
	}
}

func TestTickSkipsUsersOutsideAllowlist(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	_, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00")})
	check(t, err)
	delete(s.Allowed, testkit.Alice)
	clock.Set(local(31, 14, 50, 0))
	n.Tick(ctx)
	if len(tg.Messages) != 0 {
		t.Errorf("%+v", tg.Messages)
	}
}

func TestPurge(t *testing.T) {
	s, clock, u, _, n := setup(t)
	_, err := s.ClaimNotification(ctx, u, "старый")
	check(t, err)
	_, err = s.ClaimUpdate(ctx, 1)
	check(t, err)
	clock.Add(31 * 24 * time.Hour)
	_, err = s.ClaimNotification(ctx, u, "новый")
	check(t, err)
	n.Tick(ctx)
	// Старая отметка обновления удалена, поэтому тот же номер снова считается новым.
	fresh, err := s.ClaimUpdate(ctx, 1)
	check(t, err)
	if !fresh {
		t.Error("старые отметки обновлений должны удаляться")
	}
	for key, want := range map[string]bool{"старый": false, "новый": true} {
		if got, err := s.NotificationSent(ctx, u, key); err != nil || got != want {
			t.Errorf("%s: %v %v", key, got, err)
		}
	}
}

func TestPanicForOneUserDoesNotStopOthers(t *testing.T) {
	s, clock, alice, tg, n := setup(t)
	bob := testkit.User(t, s, testkit.Bob)
	for _, u := range []*app.User{alice, bob} {
		_, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00")})
		check(t, err)
	}
	// Паникует на том, кого обработают первым, кем бы он ни был.
	var first int64
	tg.OnSend = func(chatID int64) {
		if first == 0 {
			first = chatID
		}
		if chatID == first {
			panic("сбой")
		}
	}
	clock.Set(local(31, 14, 50, 0))
	n.Tick(ctx)
	if len(tg.Messages) != 1 || tg.Messages[0].ChatID == first {
		t.Errorf("второй пользователь должен получить напоминание: %+v", tg.Messages)
	}
}

func TestSnoozeSurvivesMidnight(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	task, err := s.CreateTask(ctx, u, app.TaskCreate{Title: "Таблетка", Time: app.Val("23:55"), RemindMinutes: app.Val(5)})
	check(t, err)
	clock.Set(local(31, 23, 55, 0))
	n.Tick(ctx)
	check(t, s.SnoozeTask(ctx, u, task.ID, clock.Now().Add(10*time.Minute)))
	tg.Messages = nil
	for range 12 {
		clock.Add(time.Minute)
		n.Tick(ctx)
	}
	if len(tg.Messages) != 1 || !strings.Contains(tg.Messages[0].Text, "Напоминание: Таблетка") || !strings.Contains(tg.Messages[0].Text, "31 декабря, 23:55") {
		t.Fatalf("%+v", tg.Messages)
	}
	if got, err := s.Task(ctx, u, task.ID); err != nil || *got.Date != "2027-01-01" {
		t.Errorf("дело должно перенестись: %+v %v", got, err)
	}
}

func TestTimerThresholdChange(t *testing.T) {
	s, clock, u, tg, n := setup(t)
	title := "Отчёт"
	_, err := s.Start(ctx, u, app.ActivityStart{Title: &title})
	check(t, err)
	clock.Add(3 * time.Hour)
	n.Tick(ctx)
	_, err = s.PatchSettings(ctx, u, app.SettingsPatch{TimerReminderHours: app.Val(2)})
	check(t, err)
	n.Tick(ctx)
	n.Tick(ctx)
	if len(tg.Messages) != 2 {
		t.Errorf("после смены порога нужно своё напоминание: %+v", tg.Messages)
	}
}
