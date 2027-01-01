package app_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
)

// hook выполняет run один раз сразу после запроса занятий: так воспроизводится
// удаление между чтением занятий и чтением их отрезков.
type hook struct {
	run   func()
	armed bool
}

type hookKey struct{}

func (h *hook) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, hookKey{}, strings.Contains(d.SQL, "FROM activities a"))
}

func (h *hook) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if hit, _ := ctx.Value(hookKey{}).(bool); hit && h.armed {
		h.armed = false
		h.run()
	}
}

func TestJournalReadsConsistentSnapshot(t *testing.T) {
	reads := map[string]func(s *app.Service, u *app.User) (seconds int, err error){
		"журнал": func(s *app.Service, u *app.User) (int, error) {
			j, err := s.JournalDay(ctx, u, "2026-12-31", nil)
			if err != nil {
				return 0, err
			}
			return j.TotalSeconds, nil
		},
		"неделя": func(s *app.Service, u *app.User) (int, error) {
			w, err := s.JournalWeek(ctx, u, "2026-12-31")
			if err != nil {
				return 0, err
			}
			return w.TotalSeconds, nil
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			s, clock, u := setup(t)
			a := startTitle(t, s, u, "Отчёт").Activity
			clock.Add(time.Hour)
			ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{}))

			h := &hook{armed: true, run: func() {
				if err := s.DeleteSegment(ctx, u, a.Segments[0].ID); err != nil {
					t.Error(err)
				}
			}}
			cfg := s.DB.Config()
			cfg.ConnConfig.Tracer = h
			db := ok[*pgxpool.Pool](t)(pgxpool.NewWithConfig(ctx, cfg))
			defer db.Close()
			traced := app.New(db, s.Allowed)
			traced.Clock = clock.Now

			if sec := ok[int](t)(read(traced, u)); sec != 3600 {
				t.Errorf("занятие прочитано без отрезков: %d с", sec)
			}
			if h.armed {
				t.Error("удаление между запросами не сработало")
			}
			if sec := ok[int](t)(read(traced, u)); sec != 0 {
				t.Errorf("после удаления: %d с", sec)
			}
		})
	}
}

func TestActivityWithoutSegmentsInReports(t *testing.T) {
	s, _, u := setup(t)
	a := startTitle(t, s, u, "Отчёт").Activity
	ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{}))
	if err := s.DeleteSegment(ctx, u, a.Segments[0].ID); err != nil {
		t.Fatal(err)
	}
	if j := ok[*app.JournalDay](t)(s.JournalDay(ctx, u, "2026-12-31", nil)); len(j.Activities) != 0 {
		t.Errorf("%+v", j)
	}
	if r := ok[*app.EveningReport](t)(s.Evening(ctx, u, "2026-12-31")); r.Total != 0 || len(r.Paused) != 1 {
		t.Errorf("%+v", r)
	}
}

func TestHistoryIncludesLinkedActivities(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Созвон", Tags: app.Val([]string{"старый"})}))
	ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID}))
	clock.Add(10 * time.Minute)
	ok[*app.Task](t)(s.CompleteTask(ctx, u, task.ID))
	h := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "созвон")).History
	if len(h) != 1 || h[0].Title != "Созвон" || h[0].Kind != "history" || *h[0].TypicalSeconds != 600 {
		t.Fatalf("%+v", h)
	}

	clock.Add(24 * time.Hour)
	rec := ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("СОЗВОН"), Tags: app.Val([]string{"новый"})}))
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{RecurringID: &rec.ID})).Activity
	clock.Add(20 * time.Minute)
	ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	h = ok[*app.Suggestions](t)(s.Suggest(ctx, u, "созвон")).History
	if len(h) != 1 || h[0].Title != "СОЗВОН" || !reflect.DeepEqual(h[0].Tags, []string{"новый"}) ||
		deref(h[0].LastUsed) != "2027-01-01" || *h[0].TypicalSeconds != 900 {
		t.Errorf("%+v", h)
	}
}

func TestStartAndEntryClearSnooze(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00")}))
	rec := ok[*app.Recurring](t)(s.CreateRecurring(ctx, u, app.RecurringPatch{Title: app.Val("Зарядка")}))
	until := clock.Now().Add(time.Hour)
	snoozed := func() (bool, bool) {
		return ok[*app.Task](t)(s.Task(ctx, u, task.ID)).SnoozedUntil != nil,
			ok[*app.Recurring](t)(s.Recurring(ctx, u, rec.ID)).SnoozedUntil != nil
	}
	snooze := func() {
		if err := s.SnoozeTask(ctx, u, task.ID, until); err != nil {
			t.Fatal(err)
		}
		if err := s.SnoozeRecurring(ctx, u, rec.ID, until); err != nil {
			t.Fatal(err)
		}
	}

	snooze()
	ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID}))
	if byTask, byRec := snoozed(); byTask || !byRec {
		t.Errorf("старт дела снимает только его напоминание: %v %v", byTask, byRec)
	}
	ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{RecurringID: &rec.ID}))
	if _, byRec := snoozed(); byRec {
		t.Error("старт подхода должен снять напоминание")
	}
	snooze()
	ok[*app.RecurringEntry](t)(s.AddEntry(ctx, u, rec.ID, app.EntryCreate{}))
	if byTask, byRec := snoozed(); !byTask || byRec {
		t.Errorf("галочка снимает только своё напоминание: %v %v", byTask, byRec)
	}
	ok[*app.Task](t)(s.PatchTask(ctx, u, task.ID, app.TaskPatch{Time: app.Val("16:00")}))
	if byTask, _ := snoozed(); byTask {
		t.Error("смена времени должна снять напоминание")
	}
}

func TestCompleteDoneTaskFinishesActivities(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Отчёт"}))
	done := ok[*app.Task](t)(s.CompleteTask(ctx, u, task.ID))
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID})).Activity
	clock.Add(time.Minute)
	again := ok[*app.Task](t)(s.CompleteTask(ctx, u, task.ID))
	if !again.CompletedAt.Equal(*done.CompletedAt) || again.ActivityState != nil {
		t.Errorf("%+v", again)
	}
	if got := activity(t, s, u, a.ID); got.State != app.StateFinished || got.TotalSeconds != 60 {
		t.Errorf("%+v", got)
	}
}

func TestBacklogSuggestionsSkipStartedTasks(t *testing.T) {
	s, clock, u := setup(t)
	task := ok[*app.Task](t)(s.CreateTask(ctx, u, app.TaskCreate{Title: "Сервиз", Date: app.Null[string]()}))
	a := ok[*app.StartResult](t)(s.Start(ctx, u, app.ActivityStart{TaskID: &task.ID})).Activity
	if got := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "")); len(got.Backlog) != 0 {
		t.Errorf("дело идёт: %+v", got.Backlog)
	}
	clock.Add(time.Minute)
	ok[*app.Activity](t)(s.Pause(ctx, u, a.ID, app.StopInput{}))
	if got := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "")); len(got.Backlog) != 0 || len(got.Paused) != 1 {
		t.Errorf("дело на паузе должно быть только среди занятий: %+v", got)
	}
}

func TestHistoryIsLimited(t *testing.T) {
	s, clock, u := setup(t)
	for i := range 52 {
		a := startTitle(t, s, u, fmt.Sprintf("Встреча %02d", i)).Activity
		clock.Add(time.Minute)
		ok[*app.Activity](t)(s.Finish(ctx, u, a.ID, app.StopInput{}))
	}
	h := ok[*app.Suggestions](t)(s.Suggest(ctx, u, "встреча")).History
	if len(h) != 50 || h[0].Title != "Встреча 51" || h[49].Title != "Встреча 02" {
		t.Errorf("вариантов %d, нужны 50 недавних", len(h))
	}
}
