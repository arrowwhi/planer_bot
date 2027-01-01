package app_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/testkit"
)

var ctx = context.Background()

func ok[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func setup(t *testing.T) (*app.Service, *testkit.Clock, *app.User) {
	s, clock := testkit.Service(t)
	return s, clock, testkit.User(t, s, testkit.Alice)
}

func ptr[T any](v T) *T { return &v }

func startTitle(t *testing.T, s *app.Service, u *app.User, title string) *app.StartResult {
	t.Helper()
	return ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{Title: &title}))
}

func activity(t *testing.T, s *app.Service, u *app.User, id string) *app.Activity {
	t.Helper()
	return ok[*app.Activity](t)(s.Activity(ctx, u, id))
}

func isConflict(err error) bool {
	var c *app.ConflictError
	return errors.As(err, &c)
}

func isInvalid(err error) bool {
	var v *app.ValidationError
	return errors.As(err, &v)
}

func TestStartPausesCurrent(t *testing.T) {
	s, clock, u := setup(t)
	first := startTitle(t, s, u, "Отчёт").Activity
	clock.Add(30 * time.Minute)
	res := startTitle(t, s, u, "Обед")
	if res.Paused == nil || res.Paused.ID != first.ID || res.Paused.State != app.StatePaused || res.Paused.TotalSeconds != 1800 {
		t.Fatalf("прежнее занятие: %+v", res.Paused)
	}
	if !res.Paused.Segments[0].EndedAt.Equal(res.Activity.Segments[0].StartedAt) {
		t.Error("новый отрезок должен начаться в момент остановки прежнего")
	}
	if deref(res.Paused.PausedSince) != "2026-12-31" {
		t.Errorf("paused_since: %v", res.Paused.PausedSince)
	}

	// Повторный запуск идущего ничего не меняет.
	again := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{ActivityID: &res.Activity.ID}))
	if again.Paused != nil || again.Activity.SegmentsCount != 1 {
		t.Errorf("повторный запуск: %+v", again)
	}
	// То же название — то же занятие, регистр не важен.
	if r := startTitle(t, s, u, "ОБЕД"); r.Activity.ID != res.Activity.ID || r.Paused != nil {
		t.Error("идущее занятие с тем же названием должно вернуться как есть")
	}
	if r := startTitle(t, s, u, "отчёт"); r.Activity.ID != first.ID || r.Activity.SegmentsCount != 2 {
		t.Error("занятие на паузе с тем же названием должно продолжиться")
	}

	// На следующий день по названию создаётся новое занятие.
	clock.Add(time.Minute)
	ok[*app.Activity](t)(s.Pause(ctx, u, first.ID, app.StopInput{}))
	clock.Add(24 * time.Hour)
	if r := startTitle(t, s, u, "Отчёт"); r.Activity.ID == first.ID {
		t.Error("вчерашнее занятие не должно продолжаться по названию")
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestStartValidation(t *testing.T) {
	s, _, u := setup(t)
	bad := "не-uuid"
	title := "Дело"
	for name, in := range map[string]app.ActivityStart{
		"ничего":         {},
		"два поля":       {TaskID: &bad, Title: &title},
		"теги без title": {TaskID: &bad, Tags: []string{"дом"}},
		"пустое":         {Title: ptr(" ")},
		"тег с пробелом": {Title: &title, Tags: []string{"а б"}},
	} {
		if _, err := s.Start(ctx, u, in); !isInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, in := range map[string]app.ActivityStart{"занятие": {ActivityID: &bad}, "дело": {TaskID: &bad}, "регулярное": {RecurringID: &bad}} {
		if _, err := s.Start(ctx, u, in); !errors.Is(err, app.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConcurrentStartsLeaveOneRunning(t *testing.T) {
	s, _, u := setup(t)
	var wg sync.WaitGroup
	for _, title := range []string{"а", "б", "в", "г", "д", "е"} {
		wg.Go(func() {
			if _, err := s.Start(ctx, u, app.ActivityStart{Title: &title}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list := ok[*app.List[app.Activity]](t)(s.Activities(ctx, u, app.ActivityFilter{State: app.StateRunning}, app.Page{Limit: 50}))
	if len(list.Items) != 1 {
		t.Errorf("идёт занятий: %d", len(list.Items))
	}
}

func TestStartByTaskContinues(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Отчёт", Tags: app.Val([]string{"#Работа"})}))
	in := app.ActivityStart{TaskID: &task.ID}
	a := ok[*app.StartResult](t)(s.Start(ctx, u, in)).Activity
	if a.Title != "Отчёт" || !reflect.DeepEqual(a.Tags, []string{"работа"}) || deref(a.TaskID) != task.ID {
		t.Fatalf("%+v", a)
	}
	clock.Add(time.Hour)
	ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{Comment: app.Val("первая часть")}))
	clock.Add(48 * time.Hour)
	b := ok[*app.StartResult](t)(s.Start(ctx, u, in)).Activity
	if b.ID != a.ID || b.SegmentsCount != 2 {
		t.Fatalf("занятие по делу должно продолжиться через любые дни: %+v", b)
	}
	clock.Add(time.Hour)
	got := ok[*app.Task](t)(s.Task(ctx, u, task.ID))
	if got.TrackedSeconds != 7200 || deref(got.ActivityState) != app.StateRunning {
		t.Errorf("%+v", got)
	}
	ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	got = ok[*app.Task](t)(s.Task(ctx, u, task.ID))
	if got.Status != "open" || got.ActivityState != nil {
		t.Error("завершение занятия не закрывает дело")
	}
	if c := ok[*app.StartResult](t)(s.Start(ctx, u, in)).Activity; c.ID == a.ID {
		t.Error("после завершения нужно новое занятие")
	}
}

func TestRecurringActivityHasNoPause(t *testing.T) {
	s, clock, u := setup(t)
	r := ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("Английский"), Note: app.Val("Глава 5\nстр. 40")}))
	in := app.ActivityStart{RecurringID: &r.ID}
	a := ok[*app.StartResult](t)(s.Start(ctx, u, in)).Activity
	if deref(a.NotePreview) != "Глава 5" {
		t.Errorf("note_preview: %v", a.NotePreview)
	}
	clock.Add(25 * time.Minute)
	a = ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{Comment: app.Val("слова")}))
	if a.State != app.StateFinished || a.FinishedAt == nil {
		t.Fatalf("пауза должна завершать подход: %+v", a)
	}

	b := ok[*app.StartResult](t)(s.Start(ctx, u, in)).Activity
	clock.Add(5 * time.Minute)
	if res := startTitle(t, s, u, "Обед"); res.Paused.ID != b.ID || res.Paused.State != app.StateFinished {
		t.Errorf("автопауза должна завершать подход: %+v", res.Paused)
	}

	check := ok[*app.RecurringEntry](t)(s.AddEntry(ctx, u, r.ID, app.EntryCreate{}))
	list := ok[*app.List[app.RecurringEntry]](t)(s.Entries(ctx, u, r.ID, "", "", app.Page{Limit: 50}))
	if len(list.Items) != 3 || list.Items[0].ID != check.ID || list.Items[1].ID != b.ID || list.Items[2].ID != a.ID {
		t.Fatalf("подходы: %+v", list.Items)
	}
	e := list.Items[2]
	if e.Kind != "activity" || deref(e.ActivityID) != a.ID || e.Seconds != 1500 || deref(e.Comment) != "слова" || e.Date != "2026-12-31" {
		t.Errorf("подход-занятие: %+v", e)
	}
	if err := s.DeleteEntry(ctx, u, r.ID, a.ID); !isConflict(err) {
		t.Errorf("удаление подхода-занятия: %v", err)
	}
	if err := s.DeleteEntry(ctx, u, r.ID, check.ID); err != nil {
		t.Error(err)
	}
	if got := ok[*app.RecurringEntry](t)(s.PatchEntry(ctx, u, r.ID, a.ID, app.EntryPatch{Comment: app.Val("новые слова")})); deref(got.Comment) != "новые слова" {
		t.Errorf("%+v", got)
	}

	d := ok[*app.DayView](t)(s.Day(ctx, u, "today", ""))
	if len(d.Recurring) != 1 || d.Recurring[0].EntriesCount != 2 || d.Recurring[0].Seconds != 1800 || d.Recurring[0].Running {
		t.Errorf("день: %+v", d.Recurring)
	}
	// Возврат занятия убирает подход.
	ok[*app.Activity](t)(s.ReopenActivity(ctx, u, a.ID))
	if d := ok[*app.DayView](t)(s.Day(ctx, u, "today", "")); d.Recurring[0].EntriesCount != 1 {
		t.Errorf("после возврата подходов: %d", d.Recurring[0].EntriesCount)
	}
}

func TestEntryDateUsesUserTimezone(t *testing.T) {
	s, clock, u := setup(t)
	r := ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("Чтение")}))
	clock.Set(time.Date(2026, 12, 31, 20, 50, 0, 0, time.UTC)) // 23:50 по Москве
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{RecurringID: &r.ID})).Activity
	clock.Add(30 * time.Minute)
	ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	list := ok[*app.List[app.RecurringEntry]](t)(s.Entries(ctx, u, r.ID, "2026-12-31", "2026-12-31", app.Page{Limit: 50}))
	if len(list.Items) != 1 || list.Items[0].Date != "2026-12-31" {
		t.Errorf("подход относится ко дню первого отрезка: %+v", list.Items)
	}
	// Время делится по суткам пользователя.
	for date, want := range map[string]int{"2026-12-31": 600, "2027-01-01": 1200} {
		if d := ok[*app.DayView](t)(s.Day(ctx, u, date, "")); d.Recurring[0].Seconds != want {
			t.Errorf("%s: %d", date, d.Recurring[0].Seconds)
		}
		if j := ok[*app.JournalDay](t)(s.JournalDay(ctx, u, date, nil)); j.TotalSeconds != want || j.Activities[0].TotalSeconds != want {
			t.Errorf("журнал %s: %+v", date, j)
		}
	}
	w := ok[*app.JournalWeek](t)(s.JournalWeek(ctx, u, "2027-01-02"))
	if w.From != "2026-12-28" || w.To != "2027-01-03" || len(w.Days) != 7 || w.TotalSeconds != 1800 || w.Days[3].Seconds != 600 || w.Days[4].Seconds != 1200 {
		t.Errorf("неделя: %+v", w)
	}
}

func TestPauseFinishReopen(t *testing.T) {
	s, clock, u := setup(t)
	a := startTitle(t, s, u, "Отчёт").Activity
	started := a.Segments[0].StartedAt
	// Остановка в ту же секунду не ломается.
	if p := ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{})); p.TotalSeconds != 0 || p.State != app.StatePaused {
		t.Errorf("%+v", p)
	}
	if _, err := s.Pause(ctx, u, a.ID, app.StopInput{}); !isConflict(err) {
		t.Errorf("пауза на паузе: %v", err)
	}
	clock.Add(time.Hour)
	startTitle(t, s, u, "Отчёт")
	clock.Add(time.Hour)
	if _, err := s.Pause(ctx, u, a.ID, app.StopInput{EndedAt: app.Val(started)}); !isInvalid(err) {
		t.Errorf("конец раньше начала: %v", err)
	}
	p := ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{EndedAt: app.Val(clock.Now().Add(-30 * time.Minute)), Comment: app.Val("дошёл до п. 3")}))
	if p.TotalSeconds != 1800 || deref(p.LastComment) != "дошёл до п. 3" {
		t.Errorf("%+v", p)
	}
	if _, err := s.ReopenActivity(ctx, u, a.ID); !isConflict(err) {
		t.Errorf("reopen незавершённого: %v", err)
	}
	f := ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{Comment: app.Val("всё")}))
	if f.State != app.StateFinished || deref(f.LastComment) != "всё" || f.FinishedAt == nil {
		t.Errorf("%+v", f)
	}
	if _, err := s.Start(ctx, u, app.ActivityStart{ActivityID: &a.ID}); !isConflict(err) {
		t.Errorf("запуск завершённого: %v", err)
	}
	r := ok[*app.Activity](t)(s.ReopenActivity(ctx, u, a.ID))
	if r.State != app.StatePaused || r.FinishedAt != nil {
		t.Errorf("%+v", r)
	}
	// Конец из будущего приравнивается к текущему моменту.
	startTitle(t, s, u, "Отчёт")
	clock.Add(time.Minute)
	f = ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{EndedAt: app.Val(clock.Now().Add(time.Hour))}))
	if !f.Last().EndedAt.Equal(clock.Now()) {
		t.Errorf("конец: %v", f.Last().EndedAt)
	}
}

func TestCompleteTaskFinishesActivities(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Отчёт", Date: app.Null[string]()}))
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID})).Activity
	clock.Add(time.Minute)
	done := ok[*app.Task](t)(s.CompleteTask(ctx, u, task.ID))
	if done.Status != "done" || done.Date != nil || done.CompletedAt == nil || done.TrackedSeconds != 60 || done.ActivityState != nil {
		t.Errorf("%+v", done)
	}
	if got := activity(t, s, u, a.ID); got.State != app.StateFinished || got.Segments[0].EndedAt == nil {
		t.Errorf("%+v", got)
	}
	clock.Add(time.Minute)
	if again := ok[*app.Task](t)(s.CompleteTask(ctx, u, task.ID)); !again.CompletedAt.Equal(*done.CompletedAt) {
		t.Error("повторное выполнение не должно ничего менять")
	}
	if re := ok[*app.Task](t)(s.ReopenTask(ctx, u, task.ID)); re.Status != "open" || re.CompletedAt != nil {
		t.Errorf("%+v", re)
	}

	b := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID})).Activity
	ok[*app.Activity](t)(s.Finish(ctx, u, b.ID, app.StopInput{CompleteTask: true}))
	if got := ok[*app.Task](t)(s.Task(ctx, u, task.ID)); got.Status != "done" {
		t.Error("complete_task должен закрыть дело")
	}
}

func TestDeletedTaskKeepsActivities(t *testing.T) {
	s, _, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Отчёт"}))
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID})).Activity
	for range 2 {
		if err := s.DeleteTask(ctx, u, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Task(ctx, u, task.ID); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("удалённое дело: %v", err)
	}
	if got := activity(t, s, u, a.ID); got.TaskID != nil {
		t.Error("task_id удалённого дела должен быть null")
	}
	ok[*app.Task](t)(s.RestoreTask(ctx, u, task.ID))
	if got := activity(t, s, u, a.ID); deref(got.TaskID) != task.ID {
		t.Error("restore должен вернуть связь")
	}
}

func TestCarryOver(t *testing.T) {
	s, clock, u := setup(t)
	open := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Тянется"}))
	done := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Сделано"}))
	ok[*app.Task](t)(s.CompleteTask(ctx, u, done.ID))
	future := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Потом", Date: app.Val("2027-02-01")}))

	// 00:30 2 января по Москве — по UTC ещё 1 января.
	clock.Set(time.Date(2027, 1, 1, 21, 30, 0, 0, time.UTC))
	if err := s.CarryOver(ctx, u); err != nil {
		t.Fatal(err)
	}
	got := ok[*app.Task](t)(s.Task(ctx, u, open.ID))
	if deref(got.Date) != "2027-01-02" || deref(got.OriginDate) != "2026-12-31" || got.CarriedDays != 2 {
		t.Errorf("%+v", got)
	}
	if d := ok[*app.Task](t)(s.Task(ctx, u, done.ID)); deref(d.Date) != "2026-12-31" {
		t.Error("выполненное дело остаётся в своём дне")
	}
	if f := ok[*app.Task](t)(s.Task(ctx, u, future.ID)); deref(f.Date) != "2027-02-01" {
		t.Error("будущее дело не переносится")
	}

	got = ok[*app.Task](t)(s.PatchTask(ctx, u, open.ID, app.TaskPatch{Date: app.Val("2027-01-05"), Time: app.Val("10:00")}))
	if got.CarriedDays != 0 || deref(got.OriginDate) != "2027-01-05" {
		t.Errorf("ручная смена даты сбрасывает перенос: %+v", got)
	}
	got = ok[*app.Task](t)(s.PatchTask(ctx, u, open.ID, app.TaskPatch{Date: app.Null[string]()}))
	if got.Date != nil || got.OriginDate != nil || got.Time != nil || got.CarriedDays != 0 {
		t.Errorf("копилка: %+v", got)
	}
}

func TestTaskRules(t *testing.T) {
	s, _, u := setup(t)
	for name, in := range map[string]app.TaskCreate{
		"пустое название":      {Title: "  "},
		"время без даты":       {Title: "а", Date: app.Null[string](), Time: app.Val("10:00")},
		"неверная дата":        {Title: "а", Date: app.Val("2027-02-30")},
		"неверное время":       {Title: "а", Time: app.Val("24:00")},
		"длительность":         {Title: "а", DurationMinutes: app.Val(0)},
		"custom без минут":     {Title: "а", RemindMode: app.Val("custom")},
		"минуты не из набора":  {Title: "а", RemindMinutes: app.Val(7)},
		"тег с пробелом":       {Title: "а", Tags: app.Val([]string{"а б"})},
		"неизвестный remind":   {Title: "а", RemindMode: app.Val("often")},
		"null вместо тегов":    {Title: "а", Tags: app.Null[[]string]()},
		"название 201 символ":  {Title: string(make([]rune, 201))},
		"null вместо режима":   {Title: "а", RemindMode: app.Null[string]()},
		"год 0000":             {Title: "а", Date: app.Val("0000-01-01")},
		"год 9999":             {Title: "а", Date: app.Val("9999-12-31")},
		"отрицательные минуты": {Title: "а", DurationMinutes: app.Val(-5)},
	} {
		if _, err := s.CreateTask(ctx, u, in); !isInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}

	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00"), RemindMinutes: app.Val(60)}))
	if task.RemindMode != "custom" || *task.EffectiveRemindMinutes != 60 {
		t.Errorf("%+v", task)
	}
	task = ok[*app.Task](t)(s.PatchTask(ctx, u, task.ID, app.TaskPatch{RemindMode: app.Val("default")}))
	if task.RemindMinutes != nil || *task.EffectiveRemindMinutes != 10 {
		t.Errorf("%+v", task)
	}
	if _, err := s.PatchTask(ctx, u, task.ID, app.TaskPatch{Date: app.Null[string](), Time: app.Val("10:00")}); !isInvalid(err) {
		t.Errorf("date:null и time вместе: %v", err)
	}
	task = ok[*app.Task](t)(s.PatchTask(ctx, u, task.ID, app.TaskPatch{Time: app.Null[string]()}))
	if task.Time != nil || task.EffectiveRemindMinutes != nil {
		t.Errorf("%+v", task)
	}
	if _, err := s.Tasks(ctx, u, app.TaskFilter{Date: "2026-12-31", Backlog: true}, app.Page{Limit: 1}); !isInvalid(err) {
		t.Errorf("date и backlog: %v", err)
	}
}

func TestTaskOrderAndPages(t *testing.T) {
	s, _, u := setup(t)
	for _, in := range []app.TaskCreate{{Title: "1"}, {Title: "2", Time: app.Val("15:00")}, {Title: "3"}, {Title: "4", Time: app.Val("09:00")}} {
		ok[*app.Task](t)(s.CreateTask(ctx, u, in))
	}
	collect := func(f app.TaskFilter) string {
		out, p := "", app.Page{Limit: 3}
		for {
			l := ok[*app.List[app.Task]](t)(s.Tasks(ctx, u, f, p))
			for _, x := range l.Items {
				out += x.Title
			}
			if l.NextCursor == nil {
				return out
			}
			next, err := app.ParsePage("3", *l.NextCursor)
			if err != nil {
				t.Fatal(err)
			}
			p = next
		}
	}
	if got := collect(app.TaskFilter{Date: "2026-12-31"}); got != "4213" {
		t.Errorf("день: %s", got)
	}
	if got := collect(app.TaskFilter{}); got != "4321" {
		t.Errorf("все: %s", got)
	}
}

// segmentsFixture: «Отчёт» 08:00–10:00 UTC закрыт, «Обед» идёт с 10:00 UTC; сейчас 12:00 UTC.
func segmentsFixture(t *testing.T) (s *app.Service, u *app.User, report, lunch *app.Activity) {
	s, clock, u := setup(t)
	clock.Set(utc(8, 0))
	report = startTitle(t, s, u, "Отчёт").Activity
	clock.Set(utc(10, 0))
	lunch = startTitle(t, s, u, "Обед").Activity
	clock.Set(utc(12, 0))
	return s, u, activity(t, s, u, report.ID), activity(t, s, u, lunch.ID)
}

func utc(h, m int) time.Time { return time.Date(2026, 12, 31, h, m, 0, 0, time.UTC) }

func span(h1, m1, h2, m2 int) app.SegmentCreate {
	return app.SegmentCreate{StartedAt: app.Val(utc(h1, m1)), EndedAt: app.Val(utc(h2, m2))}
}

func TestSegmentOverlapReject(t *testing.T) {
	s, u, report, lunch := segmentsFixture(t)
	_, err := s.AddSegment(ctx, u, report.ID, span(9, 0, 11, 0), false)
	var o *app.OverlapError
	if !errors.As(err, &o) || len(o.Conflicts) != 2 {
		t.Fatalf("%v", err)
	}
	if o.Conflicts[0].ActivityTitle != "Отчёт" || o.Conflicts[1].Segment.EndedAt != nil || o.Conflicts[1].Segment.Seconds != 7200 {
		t.Errorf("%+v", o.Conflicts)
	}
	// Стык границ — не пересечение.
	if _, err := s.AddSegment(ctx, u, lunch.ID, span(7, 0, 8, 0), false); err != nil {
		t.Errorf("стык: %v", err)
	}
	for name, in := range map[string]app.SegmentCreate{
		"конец раньше начала": span(7, 0, 6, 0),
		"пустой":              span(7, 0, 7, 0),
		"в будущем":           span(11, 0, 13, 0),
		"нет конца":           {StartedAt: app.Val(utc(5, 0))},
		"год 0000":            {StartedAt: app.Val(time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)), EndedAt: app.Val(utc(7, 0))},
	} {
		if _, err := s.AddSegment(ctx, u, report.ID, in, true); !isInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Один комментарий пересечения не проверяет.
	ch := ok[*app.SegmentChange](t)(s.PatchSegment(ctx, u, lunch.Segments[0].ID, app.SegmentPatch{Comment: app.Val("суп")}, false))
	if deref(ch.Activity.LastComment) != "суп" || ch.Activity.State != app.StateRunning {
		t.Errorf("%+v", ch.Activity)
	}
	ch = ok[*app.SegmentChange](t)(s.PatchSegment(ctx, u, lunch.Segments[0].ID, app.SegmentPatch{Comment: app.Null[string]()}, false))
	if ch.Activity.LastComment != nil {
		t.Error("null должен очищать комментарий")
	}
}

func TestSegmentTrimBothSides(t *testing.T) {
	s, u, report, lunch := segmentsFixture(t)
	other := startTitle(t, s, u, "Почта").Activity // останавливает обед в 12:00
	ch := ok[*app.SegmentChange](t)(s.AddSegment(ctx, u, other.ID, span(9, 0, 11, 0), true))
	if len(ch.Trimmed) != 2 || !ch.Trimmed[0].Segment.EndedAt.Equal(utc(9, 0)) || !ch.Trimmed[1].Segment.StartedAt.Equal(utc(11, 0)) {
		t.Fatalf("%+v", ch.Trimmed)
	}
	if got := activity(t, s, u, report.ID).TotalSeconds; got != 3600 {
		t.Errorf("отчёт: %d", got)
	}
	if got := activity(t, s, u, lunch.ID).TotalSeconds; got != 3600 {
		t.Errorf("обед: %d", got)
	}
	// Накрытый целиком отрезок удаляется.
	ch = ok[*app.SegmentChange](t)(s.AddSegment(ctx, u, other.ID, span(7, 0, 9, 0), true))
	g := ch.Trimmed[0].Segment
	if len(ch.Trimmed) != 1 || !g.EndedAt.Equal(g.StartedAt) || g.Seconds != 0 {
		t.Errorf("%+v", ch.Trimmed)
	}
	if got := activity(t, s, u, report.ID); got.SegmentsCount != 0 {
		t.Errorf("%+v", got)
	}
}

func TestSegmentTrimSplits(t *testing.T) {
	s, u, report, lunch := segmentsFixture(t)
	ch := ok[*app.SegmentChange](t)(s.AddSegment(ctx, u, lunch.ID, span(8, 30, 9, 0), true))
	if len(ch.Trimmed) != 2 || ch.Trimmed[0].Segment.Seconds != 1800 || ch.Trimmed[1].Segment.Seconds != 3600 {
		t.Fatalf("%+v", ch.Trimmed)
	}
	if got := activity(t, s, u, report.ID); got.SegmentsCount != 2 || got.TotalSeconds != 5400 {
		t.Errorf("%+v", got)
	}
	// Идущий отрезок тоже делится, вторая часть продолжает идти.
	ch = ok[*app.SegmentChange](t)(s.AddSegment(ctx, u, report.ID, span(10, 30, 11, 0), true))
	if len(ch.Trimmed) != 2 || ch.Trimmed[1].Segment.EndedAt != nil || !ch.Trimmed[1].Segment.StartedAt.Equal(utc(11, 0)) {
		t.Fatalf("%+v", ch.Trimmed)
	}
	got := activity(t, s, u, lunch.ID)
	if got.State != app.StateRunning || got.Last().EndedAt != nil || got.TotalSeconds != 1800+1800+3600 {
		t.Errorf("%+v", got)
	}
}

func TestPatchRunningSegment(t *testing.T) {
	s, u, report, lunch := segmentsFixture(t)
	id := lunch.Segments[0].ID
	if err := s.DeleteSegment(ctx, u, id); !isConflict(err) {
		t.Errorf("удаление идущего: %v", err)
	}
	// Начало раньше задевает прежнее занятие.
	in := app.SegmentPatch{StartedAt: app.Val(utc(9, 30))}
	var o *app.OverlapError
	if _, err := s.PatchSegment(ctx, u, id, in, false); !errors.As(err, &o) {
		t.Errorf("%v", err)
	}
	ok[*app.SegmentChange](t)(s.PatchSegment(ctx, u, id, in, true))
	if got := activity(t, s, u, report.ID).TotalSeconds; got != 5400 {
		t.Errorf("отчёт: %d", got)
	}
	ch := ok[*app.SegmentChange](t)(s.PatchSegment(ctx, u, id, app.SegmentPatch{EndedAt: app.Val(utc(11, 0))}, false))
	if ch.Activity.State != app.StatePaused || ch.Activity.TotalSeconds != 5400 {
		t.Errorf("конец должен остановить таймер: %+v", ch.Activity)
	}
	if err := s.DeleteSegment(ctx, u, id); err != nil {
		t.Fatal(err)
	}
	if got := activity(t, s, u, lunch.ID); got.SegmentsCount != 0 || got.State != app.StatePaused || got.PausedSince != nil {
		t.Errorf("%+v", got)
	}
}

func TestUsersAreIsolated(t *testing.T) {
	s, _, alice := setup(t)
	bob := testkit.User(t, s, testkit.Bob)
	task := ok[*app.Task](t)(s.CreateTask(ctx, alice, app.TaskCreate{Title: "Секрет", Tags: app.Val([]string{"личное"})}))
	rec := ok[*app.Recurring](t)(s.CreateRecurring(ctx, alice, app.RecurringPatch{Title: app.Val("Секрет")}))
	entry := ok[*app.RecurringEntry](t)(s.AddEntry(ctx, alice, rec.ID, app.EntryCreate{}))
	act := ok[*app.StartResult](t)(s.Start(ctx, alice, app.ActivityStart{TaskID: &task.ID})).Activity

	second := func(_ any, err error) error { return err }
	for name, err := range map[string]error{
		"Task":           second(s.Task(ctx, bob, task.ID)),
		"PatchTask":      second(s.PatchTask(ctx, bob, task.ID, app.TaskPatch{})),
		"DeleteTask":     s.DeleteTask(ctx, bob, task.ID),
		"RestoreTask":    second(s.RestoreTask(ctx, bob, task.ID)),
		"CompleteTask":   second(s.CompleteTask(ctx, bob, task.ID)),
		"ReopenTask":     second(s.ReopenTask(ctx, bob, task.ID)),
		"SnoozeTask":     s.SnoozeTask(ctx, bob, task.ID, utc(20, 0)),
		"Recurring":      second(s.Recurring(ctx, bob, rec.ID)),
		"PatchRecurring": second(s.PatchRecurring(ctx, bob, rec.ID, app.RecurringPatch{})),
		"DeleteRec":      s.DeleteRecurring(ctx, bob, rec.ID),
		"Entries":        second(s.Entries(ctx, bob, rec.ID, "", "", app.Page{Limit: 1})),
		"AddEntry":       second(s.AddEntry(ctx, bob, rec.ID, app.EntryCreate{})),
		"PatchEntry":     second(s.PatchEntry(ctx, bob, rec.ID, entry.ID, app.EntryPatch{Comment: app.Val("x")})),
		"DeleteEntry":    s.DeleteEntry(ctx, bob, rec.ID, entry.ID),
		"Activity":       second(s.Activity(ctx, bob, act.ID)),
		"PatchActivity":  second(s.PatchActivity(ctx, bob, act.ID, app.ActivityPatch{Title: app.Val("x")})),
		"Pause":          second(s.Pause(ctx, bob, act.ID, app.StopInput{})),
		"Finish":         second(s.Finish(ctx, bob, act.ID, app.StopInput{})),
		"DeleteActivity": s.DeleteActivity(ctx, bob, act.ID),
		"AddSegment":     second(s.AddSegment(ctx, bob, act.ID, span(1, 0, 2, 0), true)),
		"PatchSegment":   second(s.PatchSegment(ctx, bob, act.Segments[0].ID, app.SegmentPatch{Comment: app.Val("x")}, true)),
		"DeleteSegment":  s.DeleteSegment(ctx, bob, act.Segments[0].ID),
		"Start activity": second(s.Start(ctx, bob, app.ActivityStart{ActivityID: &act.ID})),
		"Start task":     second(s.Start(ctx, bob, app.ActivityStart{TaskID: &task.ID})),
		"Start rec":      second(s.Start(ctx, bob, app.ActivityStart{RecurringID: &rec.ID})),
	} {
		if !errors.Is(err, app.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Отрезки другого пользователя не мешают и не видны.
	startTitle(t, s, bob, "Своё")
	if got := activity(t, s, alice, act.ID); got.State != app.StateRunning {
		t.Error("запуск у одного не должен останавливать другого")
	}
	if tags := ok[[]app.TagStat](t)(s.Tags(ctx, bob, "")); len(tags) != 0 {
		t.Errorf("%+v", tags)
	}
	if j := ok[*app.JournalDay](t)(s.JournalDay(ctx, bob, "2026-12-31", nil)); len(j.Activities) != 1 {
		t.Errorf("%+v", j)
	}
}

func TestSuggest(t *testing.T) {
	s, clock, u := setup(t)
	for range 2 { // одно название — один вариант
		a := startTitle(t, s, u, "Обед 100%").Activity
		clock.Add(30 * time.Minute)
		ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	}
	a := startTitle(t, s, u, "обед 100%").Activity
	clock.Add(60 * time.Minute)
	ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Заказать ОБЕД"}))
	busy := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Отчёт"}))
	ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Сервиз", Date: app.Null[string]()}))
	ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("Зарядка")}))
	ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("Не сегодня"), Weekdays: app.Val([]int{1})}))
	w := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &busy.ID})).Activity
	clock.Add(time.Minute)
	ok[*app.Activity](t)(s.Pause(ctx, u, w.ID, app.StopInput{}))

	all := ok[*app.Suggestions](t)(s.Suggest(ctx, u, ""))
	if len(all.Paused) != 1 || len(all.Today) != 2 || len(all.Backlog) != 1 || len(all.History) != 0 {
		t.Fatalf("%+v", all)
	}
	found := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "обеД"))
	if len(found.Paused) != 0 || len(found.Today) != 1 || len(found.History) != 1 {
		t.Fatalf("%+v", found)
	}
	h := found.History[0]
	if h.ID != nil || *h.TypicalSeconds != 2400 || deref(h.LastUsed) != "2026-12-31" {
		t.Errorf("%+v", h)
	}
	if r := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "0%")); len(r.History) != 1 {
		t.Error("процент ищется буквально")
	}
	if r := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "о_ед")); len(r.History) != 0 {
		t.Error("подчёркивание — не шаблон")
	}
}

func TestSettings(t *testing.T) {
	s, _, u := setup(t)
	want := app.Settings{
		Timezone: "Europe/Moscow", DefaultRemindMinutes: ptr(10), TimerReminderHours: ptr(3),
		MorningSummary: app.SummarySetting{Enabled: true, Time: "09:00"}, EveningSummary: app.SummarySetting{Enabled: true, Time: "21:00"},
	}
	if !reflect.DeepEqual(u.Settings, want) {
		t.Errorf("умолчания: %+v", u.Settings)
	}
	for _, tz := range []string{"", "Local", "Mars/Base", "../etc"} {
		if _, err := s.PatchSettings(ctx, u, app.SettingsPatch{Timezone: app.Val(tz)}); !isInvalid(err) {
			t.Errorf("зона %q: %v", tz, err)
		}
	}
	got := ok[*app.User](t)(s.PatchSettings(ctx, u, app.SettingsPatch{Timezone: app.Val("Asia/Tokyo"), TimerReminderHours: app.Null[int]()}))
	if got.Settings.Timezone != "Asia/Tokyo" || got.Settings.TimerReminderHours != nil || *got.Settings.DefaultRemindMinutes != 10 {
		t.Errorf("%+v", got.Settings)
	}
	if d := got.DateOf(time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)); d != "2027-01-01" {
		t.Errorf("дата в новом поясе: %s", d)
	}
}
