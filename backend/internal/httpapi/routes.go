package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
)

type route struct {
	method, path string
	h            handler
}

// routes — все ручки контракта, кроме healthz. Тест сверяет список с docs/openapi.yaml.
func (s *server) routes() []route {
	return []route{
		{"GET", "/me", s.getMe},
		{"PATCH", "/me/settings", s.patchSettings},
		{"GET", "/days/{date}", s.getDay},

		{"GET", "/tasks", s.listTasks},
		{"POST", "/tasks", s.createTask},
		{"POST", "/tasks/parse", s.parseTask},
		{"POST", "/tasks/quick", s.quickTask},
		{"GET", "/tasks/{id}", byID(s.svc.Task)},
		{"PATCH", "/tasks/{id}", patchByID(s.svc.PatchTask)},
		{"DELETE", "/tasks/{id}", deleteByID(s.svc.DeleteTask)},
		{"POST", "/tasks/{id}/restore", byID(s.svc.RestoreTask)},
		{"POST", "/tasks/{id}/complete", byID(s.svc.CompleteTask)},
		{"POST", "/tasks/{id}/reopen", byID(s.svc.ReopenTask)},

		{"GET", "/recurring", s.listRecurring},
		{"POST", "/recurring", s.createRecurring},
		{"GET", "/recurring/{id}", byID(s.svc.Recurring)},
		{"PATCH", "/recurring/{id}", patchByID(s.svc.PatchRecurring)},
		{"DELETE", "/recurring/{id}", deleteByID(s.svc.DeleteRecurring)},
		{"POST", "/recurring/{id}/restore", byID(s.svc.RestoreRecurring)},
		{"GET", "/recurring/{id}/entries", s.listEntries},
		{"POST", "/recurring/{id}/entries", s.addEntry},
		{"PATCH", "/recurring/{id}/entries/{entryId}", s.patchEntry},
		{"DELETE", "/recurring/{id}/entries/{entryId}", s.deleteEntry},

		{"GET", "/activities", s.listActivities},
		{"GET", "/activities/current", s.currentActivity},
		{"GET", "/activities/suggest", s.suggest},
		{"POST", "/activities/start", s.startActivity},
		{"GET", "/activities/{id}", byID(s.svc.Activity)},
		{"PATCH", "/activities/{id}", patchByID(s.svc.PatchActivity)},
		{"DELETE", "/activities/{id}", deleteByID(s.svc.DeleteActivity)},
		{"POST", "/activities/{id}/pause", s.pauseActivity},
		{"POST", "/activities/{id}/finish", s.finishActivity},
		{"POST", "/activities/{id}/reopen", byID(s.svc.ReopenActivity)},
		{"POST", "/activities/{id}/segments", s.addSegment},
		{"PATCH", "/segments/{id}", s.patchSegment},
		{"DELETE", "/segments/{id}", deleteByID(s.svc.DeleteSegment)},

		{"GET", "/journal/day", s.journalDay},
		{"GET", "/journal/week", s.journalWeek},
		{"GET", "/tags", s.listTags},
	}
}

func result[T any](v T, err error) (*response, error) {
	if err != nil {
		return nil, err
	}
	return ok(v), nil
}

func resultCreated[T any](v T, err error) (*response, error) {
	if err != nil {
		return nil, err
	}
	return created(v), nil
}

func resultItems[T any](items []T, err error) (*response, error) {
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []T{}
	}
	return ok(map[string]any{"items": items}), nil
}

func query(r *http.Request, name string) string { return r.URL.Query().Get(name) }

func queryBool(r *http.Request, name string) (bool, error) {
	v := query(r, name)
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, badParam(name, "Допустимые значения: true, false")
	}
	return b, nil
}

func badParam(name, msg string) error {
	return &app.ValidationError{Message: msg, Fields: map[string]string{name: msg}}
}

func page(r *http.Request) (app.Page, error) {
	return app.ParsePage(query(r, "limit"), query(r, "cursor"))
}

func (s *server) getMe(_ *http.Request, u *app.User) (*response, error) { return ok(u), nil }

func (s *server) patchSettings(r *http.Request, u *app.User) (*response, error) {
	var in app.SettingsPatch
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return result(s.svc.PatchSettings(r.Context(), u, in))
}

func (s *server) getDay(r *http.Request, u *app.User) (*response, error) {
	return result(s.svc.Day(r.Context(), u, r.PathValue("date"), query(r, "tag")))
}

func (s *server) listTasks(r *http.Request, u *app.User) (*response, error) {
	p, err := page(r)
	if err != nil {
		return nil, err
	}
	backlog, err := queryBool(r, "backlog")
	if err != nil {
		return nil, err
	}
	f := app.TaskFilter{Date: query(r, "date"), Backlog: backlog, Status: query(r, "status"), Tag: query(r, "tag")}
	return result(s.svc.Tasks(r.Context(), u, f, p))
}

func (s *server) createTask(r *http.Request, u *app.User) (*response, error) {
	var in app.TaskCreate
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return resultCreated(s.svc.CreateTask(r.Context(), u, in))
}

type quickInput struct {
	Text    *string `json:"text"`
	Context string  `json:"context"`
}

func readQuick(r *http.Request) (text string, backlog bool, err error) {
	var in quickInput
	if err := readJSON(r, &in, false); err != nil {
		return "", false, err
	}
	if in.Text == nil {
		return "", false, badParam("text", "Обязательное поле")
	}
	switch in.Context {
	case "", "today", "backlog":
		return *in.Text, in.Context == "backlog", nil
	}
	return "", false, badParam("context", "Допустимые значения: today, backlog")
}

func (s *server) parseTask(r *http.Request, u *app.User) (*response, error) {
	text, backlog, err := readQuick(r)
	if err != nil {
		return nil, err
	}
	return ok(s.svc.ParseQuick(u, text, backlog)), nil
}

func (s *server) quickTask(r *http.Request, u *app.User) (*response, error) {
	text, backlog, err := readQuick(r)
	if err != nil {
		return nil, err
	}
	t, parsed, err := s.svc.QuickTask(r.Context(), u, text, backlog)
	if err != nil {
		return nil, err
	}
	if !parsed.OK {
		return &response{http.StatusUnprocessableEntity, parsed}, nil
	}
	return created(t), nil
}

func (s *server) listRecurring(r *http.Request, u *app.User) (*response, error) {
	archived, err := queryBool(r, "include_archived")
	if err != nil {
		return nil, err
	}
	return resultItems(s.svc.RecurringList(r.Context(), u, archived))
}

func (s *server) createRecurring(r *http.Request, u *app.User) (*response, error) {
	var in app.RecurringPatch
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return resultCreated(s.svc.CreateRecurring(r.Context(), u, in))
}

func (s *server) listEntries(r *http.Request, u *app.User) (*response, error) {
	p, err := page(r)
	if err != nil {
		return nil, err
	}
	return result(s.svc.Entries(r.Context(), u, r.PathValue("id"), query(r, "from"), query(r, "to"), p))
}

func (s *server) addEntry(r *http.Request, u *app.User) (*response, error) {
	var in app.EntryCreate
	if err := readJSON(r, &in, true); err != nil {
		return nil, err
	}
	return resultCreated(s.svc.AddEntry(r.Context(), u, r.PathValue("id"), in))
}

func (s *server) patchEntry(r *http.Request, u *app.User) (*response, error) {
	var in app.EntryPatch
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return result(s.svc.PatchEntry(r.Context(), u, r.PathValue("id"), r.PathValue("entryId"), in))
}

func (s *server) deleteEntry(r *http.Request, u *app.User) (*response, error) {
	return noContent, s.svc.DeleteEntry(r.Context(), u, r.PathValue("id"), r.PathValue("entryId"))
}

func (s *server) listActivities(r *http.Request, u *app.User) (*response, error) {
	p, err := page(r)
	if err != nil {
		return nil, err
	}
	f := app.ActivityFilter{State: query(r, "state"), From: query(r, "from"), To: query(r, "to"), Tag: query(r, "tag")}
	return result(s.svc.Activities(r.Context(), u, f, p))
}

func (s *server) currentActivity(r *http.Request, u *app.User) (*response, error) {
	a, err := s.svc.Current(r.Context(), u)
	return result(map[string]any{"activity": a}, err)
}

func (s *server) suggest(r *http.Request, u *app.User) (*response, error) {
	return result(s.svc.Suggest(r.Context(), u, query(r, "q")))
}

func (s *server) startActivity(r *http.Request, u *app.User) (*response, error) {
	var in app.ActivityStart
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return result(s.svc.Start(r.Context(), u, in))
}

func (s *server) pauseActivity(r *http.Request, u *app.User) (*response, error) {
	var in app.StopInput
	if err := readJSON(r, &in, true); err != nil {
		return nil, err
	}
	return result(s.svc.Pause(r.Context(), u, r.PathValue("id"), in))
}

func (s *server) finishActivity(r *http.Request, u *app.User) (*response, error) {
	var in app.StopInput
	if err := readJSON(r, &in, true); err != nil {
		return nil, err
	}
	return result(s.svc.Finish(r.Context(), u, r.PathValue("id"), in))
}

func onOverlap(r *http.Request) (trim bool, err error) {
	switch query(r, "on_overlap") {
	case "", "reject":
		return false, nil
	case "trim":
		return true, nil
	}
	return false, badParam("on_overlap", "Допустимые значения: reject, trim")
}

func (s *server) addSegment(r *http.Request, u *app.User) (*response, error) {
	trim, err := onOverlap(r)
	if err != nil {
		return nil, err
	}
	var in app.SegmentCreate
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return resultCreated(s.svc.AddSegment(r.Context(), u, r.PathValue("id"), in, trim))
}

func (s *server) patchSegment(r *http.Request, u *app.User) (*response, error) {
	trim, err := onOverlap(r)
	if err != nil {
		return nil, err
	}
	var in app.SegmentPatch
	if err := readJSON(r, &in, false); err != nil {
		return nil, err
	}
	return result(s.svc.PatchSegment(r.Context(), u, r.PathValue("id"), in, trim))
}

func (s *server) journalDay(r *http.Request, u *app.User) (*response, error) {
	var tag *string
	if r.URL.Query().Has("tag") {
		v := query(r, "tag")
		tag = &v
	}
	return result(s.svc.JournalDay(r.Context(), u, query(r, "date"), tag))
}

func (s *server) journalWeek(r *http.Request, u *app.User) (*response, error) {
	return result(s.svc.JournalWeek(r.Context(), u, query(r, "date")))
}

func (s *server) listTags(r *http.Request, u *app.User) (*response, error) {
	return resultItems(s.svc.Tags(r.Context(), u, query(r, "q")))
}

// byID — ручка без тела, которой нужен только идентификатор из пути.
func byID[T any](f func(context.Context, *app.User, string) (*T, error)) handler {
	return func(r *http.Request, u *app.User) (*response, error) {
		return result(f(r.Context(), u, r.PathValue("id")))
	}
}

// patchByID — ручка PATCH с телом типа P.
func patchByID[P, T any](f func(context.Context, *app.User, string, P) (*T, error)) handler {
	return func(r *http.Request, u *app.User) (*response, error) {
		var in P
		if err := readJSON(r, &in, false); err != nil {
			return nil, err
		}
		return result(f(r.Context(), u, r.PathValue("id"), in))
	}
}

func deleteByID(f func(context.Context, *app.User, string) error) handler {
	return func(r *http.Request, u *app.User) (*response, error) {
		return noContent, f(r.Context(), u, r.PathValue("id"))
	}
}
