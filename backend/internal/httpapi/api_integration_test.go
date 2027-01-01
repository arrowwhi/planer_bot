package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
	"github.com/arrowwhi/planer_bot/backend/internal/httpapi"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
	"github.com/arrowwhi/planer_bot/backend/internal/testkit"
)

type client struct {
	t       *testing.T
	do      func(auth, method, path, body string) *httptest.ResponseRecorder
	auth    string
	s       *app.Service
	clock   *testkit.Clock
	updates *[]*telegram.Update
}

func initData(id int64, at time.Time) string {
	return "tma " + telegram.SignInitData(url.Values{
		"auth_date": {strconv.FormatInt(at.Unix(), 10)},
		"user":      {fmt.Sprintf(`{"id":%d,"first_name":"Тест"}`, id)},
	}, testkit.BotToken)
}

func setup(t *testing.T) *client {
	s, clock := testkit.Service(t)
	c := &client{t: t, s: s, clock: clock, auth: initData(testkit.Alice, clock.Now()), updates: &[]*telegram.Update{}}
	h := httpapi.New(httpapi.Options{Service: s, BotToken: testkit.BotToken, WebhookSecret: "hook-secret",
		OnUpdate: func(_ context.Context, u *telegram.Update) { *c.updates = append(*c.updates, u) }})
	c.do = func(auth, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	return c
}

type obj = map[string]any

// call выполняет запрос к API, проверяет код и возвращает тело.
func (c *client) call(status int, method, path, body string) obj {
	c.t.Helper()
	w := c.do(c.auth, method, "/api/v1"+path, body)
	if w.Code != status {
		c.t.Fatalf("%s %s: код %d вместо %d: %s", method, path, w.Code, status, w.Body)
	}
	if status == 204 {
		if w.Body.Len() != 0 {
			c.t.Errorf("%s %s: тело при 204", method, path)
		}
		return nil
	}
	var out obj
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		c.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
	}
	if status >= 400 && out["ok"] == nil {
		e, _ := out["error"].(obj)
		if e["code"] == "" || e["message"] == "" {
			c.t.Errorf("%s %s: ошибка не по схеме: %s", method, path, w.Body)
		}
	}
	return out
}

// get достаёт вложенное значение: get(o, "activity", "segments", 0, "id").
func get(o any, keys ...any) any {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			m, _ := o.(obj)
			o = m[k]
		case int:
			l, _ := o.([]any)
			if k >= len(l) {
				return nil
			}
			o = l[k]
		}
	}
	return o
}

func (c *client) want(o any, want any, keys ...any) {
	c.t.Helper()
	if got := get(o, keys...); fmt.Sprint(got) != fmt.Sprint(want) {
		c.t.Errorf("%v: %v вместо %v", keys, got, want)
	}
}

func length(o any, keys ...any) int {
	l, _ := get(o, keys...).([]any)
	return len(l)
}

func TestAuth(t *testing.T) {
	c := setup(t)
	now := c.clock.Now()
	for name, tc := range map[string]struct {
		auth   string
		status int
	}{
		"нет заголовка":       {"", 401},
		"неизвестная схема":   {"Basic abc", 401},
		"неверная подпись":    {"tma user=1&hash=00", 401},
		"устаревшие":          {initData(testkit.Alice, now.Add(-25*time.Hour)), 401},
		"неизвестный токен":   {"Bearer plr_x", 401},
		"не в белом списке":   {initData(testkit.Stranger, now), 403},
		"пользователь WebApp": {c.auth, 200},
	} {
		if w := c.do(tc.auth, "GET", "/api/v1/me", ""); w.Code != tc.status {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	var users int
	if err := c.s.DB.QueryRow(context.Background(), `SELECT count(*) FROM users`).Scan(&users); err != nil || users != 1 {
		t.Errorf("пользователей %d %v", users, err)
	}

	u := testkit.User(t, c.s, testkit.Alice)
	token, err := c.s.CreateToken(context.Background(), u, "скрипт")
	if err != nil {
		t.Fatal(err)
	}
	if w := c.do("Bearer "+token, "GET", "/api/v1/me", ""); w.Code != 200 || !strings.Contains(w.Body.String(), u.ID) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	list, err := c.s.Tokens(context.Background(), u)
	if err != nil || len(list) != 1 || list[0].LastUsedAt == nil {
		t.Fatalf("%+v %v", list, err)
	}
	delete(c.s.Allowed, testkit.Alice)
	if w := c.do("Bearer "+token, "GET", "/api/v1/me", ""); w.Code != 403 {
		t.Errorf("владелец вне списка: %d", w.Code)
	}
	c.s.Allowed[testkit.Alice] = true
	if err := c.s.RevokeToken(context.Background(), u, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if w := c.do("Bearer "+token, "GET", "/api/v1/me", ""); w.Code != 401 {
		t.Errorf("отозванный токен: %d", w.Code)
	}
}

func TestSettingsAPI(t *testing.T) {
	c := setup(t)
	me := c.call(200, "GET", "/me", "")
	c.want(me, "Europe/Moscow", "settings", "timezone")
	c.want(me, "1001", "telegram_id")
	got := c.call(200, "PATCH", "/me/settings", `{"default_remind_minutes":null,"morning_summary":{"enabled":false,"time":"08:30"}}`)
	c.want(got, nil, "settings", "default_remind_minutes")
	c.want(got, "08:30", "settings", "morning_summary", "time")
	c.want(got, 3, "settings", "timer_reminder_hours")
	bad := c.call(422, "PATCH", "/me/settings", `{"timezone":"Марс","default_remind_minutes":7,"timer_reminder_hours":13,"evening_summary":{"enabled":true,"time":"25:00"}}`)
	c.want(bad, "validation", "error", "code")
	if f, _ := get(bad, "error", "fields").(obj); len(f) != 4 {
		t.Errorf("%v", bad)
	}
	bad = c.call(422, "PATCH", "/me/settings", `{"timer_reminder_hours":"три"}`)
	c.want(bad, "Неверный тип или формат", "error", "fields", "timer_reminder_hours")
}

func TestTasksAPI(t *testing.T) {
	c := setup(t)
	task := c.call(201, "POST", "/tasks", `{"title":" Врач ","time":"15:00","duration_minutes":60,"tags":["#Здоровье","здоровье"],"remind_mode":"custom","remind_minutes":60}`)
	id := task["id"].(string)
	c.want(task, "Врач", "title")
	c.want(task, "2026-12-31", "date")
	c.want(task, "[здоровье]", "tags")
	c.want(task, "2026-12-31T10:20:00Z", "created_at")
	c.want(task, 60, "effective_remind_minutes")

	back := c.call(201, "POST", "/tasks", `{"title":"Когда-нибудь","date":null}`)
	c.want(back, nil, "date")
	for _, body := range []string{``, `[]`, `{`, `{}`, `{"title":5}`, `{"title":"а","date":"завтра"}`, `{"title":"а\u0000б"}`} {
		c.want(c.call(422, "POST", "/tasks", body), "validation", "error", "code")
	}

	if n := length(c.call(200, "GET", "/tasks?backlog=true", ""), "items"); n != 1 {
		t.Errorf("копилка: %d", n)
	}
	if n := length(c.call(200, "GET", "/tasks?date=2026-12-31&tag=здоровье&status=open", ""), "items"); n != 1 {
		t.Errorf("день: %d", n)
	}
	page := c.call(200, "GET", "/tasks?limit=1", "")
	c.want(page, "Когда-нибудь", "items", 0, "title")
	page = c.call(200, "GET", "/tasks?limit=1&cursor="+page["next_cursor"].(string), "")
	c.want(page, "Врач", "items", 0, "title")
	c.want(page, nil, "next_cursor")
	for _, q := range []string{"date=2026-12-31&backlog=true", "status=x", "limit=0", "limit=201", "cursor=x", "date=x", "backlog=x"} {
		c.call(422, "GET", "/tasks?"+q, "")
	}

	c.want(c.call(200, "PATCH", "/tasks/"+id, `{"date":null}`), nil, "time")
	c.call(422, "PATCH", "/tasks/"+id, `{"date":null,"time":"10:00"}`)
	c.want(c.call(200, "POST", "/tasks/"+id+"/complete", ""), "done", "status")
	c.want(c.call(200, "POST", "/tasks/"+id+"/reopen", ""), "open", "status")
	c.call(204, "DELETE", "/tasks/"+id, "")
	c.call(204, "DELETE", "/tasks/"+id, "")
	c.want(c.call(404, "GET", "/tasks/"+id, ""), "not_found", "error", "code")
	c.call(200, "POST", "/tasks/"+id+"/restore", "")
	c.call(200, "POST", "/tasks/"+id+"/restore", "")
	c.call(200, "GET", "/tasks/"+id, "")

	for _, bad := range []string{"не-uuid", "00000000-0000-0000-0000-000000000000"} {
		bad = url.PathEscape(bad)
		c.call(404, "GET", "/tasks/"+bad, "")
		c.call(404, "PATCH", "/tasks/"+bad, `{}`)
		c.call(404, "DELETE", "/tasks/"+bad, "")
	}
	c.auth = initData(testkit.Bob, c.clock.Now())
	c.call(404, "GET", "/tasks/"+id, "")
}

func TestQuickAPI(t *testing.T) {
	c := setup(t)
	r := c.call(200, "POST", "/tasks/parse", `{"text":"Созвон с Олей; завтра 15:00 1ч; работа"}`)
	c.want(r, true, "ok")
	c.want(r, "завтра, пт 1 января · 15:00–16:00 · #работа", "summary")
	r = c.call(200, "POST", "/tasks/parse", `{"text":"Созвон; завтра в три"}`)
	c.want(r, false, "ok")
	c.want(r, "bad_date", "error", "code")
	r = c.call(422, "POST", "/tasks/quick", `{"text":"Созвон; завтра в три"}`)
	c.want(r, false, "ok")
	c.want(r, "завтра в три", "error", "fragment")
	r = c.call(422, "POST", "/tasks/quick", `{"text":"`+strings.Repeat("я", 201)+`"}`)
	c.want(r, false, "ok")
	c.call(422, "POST", "/tasks/quick", `{"text":"а","context":"x"}`)
	c.call(422, "POST", "/tasks/quick", `{}`)
	if n := length(c.call(200, "GET", "/tasks", ""), "items"); n != 0 {
		t.Fatalf("при ошибке ничего не сохраняется, дел %d", n)
	}
	c.want(c.call(201, "POST", "/tasks/quick", `{"text":"Сервиз; дом","context":"backlog"}`), nil, "date")
	c.want(c.call(201, "POST", "/tasks/quick", `{"text":"Созвон; завтра 15:00 1ч; работа"}`), 60, "duration_minutes")
}

func TestRecurringAPI(t *testing.T) {
	c := setup(t)
	r := c.call(201, "POST", "/recurring", `{"title":"Английский","weekdays":[4,1,4],"time":"19:00","tags":["учёба"],"note":"Глава 5"}`)
	p := "/recurring/" + r["id"].(string)
	c.want(r, "[1 4]", "weekdays")
	c.want(r, 10, "effective_remind_minutes")
	c.call(422, "POST", "/recurring", `{"title":"а","weekdays":[8]}`)
	c.call(422, "POST", "/recurring", `{"weekdays":[1]}`)
	c.want(c.call(200, "PATCH", p, `{"time":null,"note":""}`), nil, "effective_remind_minutes")

	e1 := c.call(201, "POST", p+"/entries", "")
	c.want(e1, "2026-12-31", "date")
	c.want(e1, "check", "kind")
	c.call(201, "POST", p+"/entries", `{"date":"2026-12-30","comment":"слова"}`)
	c.call(422, "POST", p+"/entries", `{"date":"вчера"}`)
	list := c.call(200, "GET", p+"/entries?limit=1", "")
	c.want(list, e1["id"], "items", 0, "id")
	if list["next_cursor"] == nil {
		t.Error("нужна следующая страница")
	}
	c.want(c.call(200, "GET", p+"/entries?to=2026-12-30", ""), "слова", "items", 0, "comment")
	ep := p + "/entries/" + e1["id"].(string)
	c.want(c.call(200, "PATCH", ep, `{"comment":"новый"}`), "новый", "comment")
	c.call(422, "PATCH", ep, `{}`)
	c.call(204, "DELETE", ep, "")
	c.call(404, "DELETE", ep, "")
	c.call(404, "DELETE", p+"/entries/x", "")

	c.call(204, "DELETE", p, "")
	c.call(204, "DELETE", p, "")
	if c.call(200, "GET", p, "")["deleted_at"] == nil {
		t.Error("удалённое регулярное дело отдаётся с deleted_at")
	}
	if length(c.call(200, "GET", "/recurring", ""), "items") != 0 || length(c.call(200, "GET", "/recurring?include_archived=true", ""), "items") != 1 {
		t.Error("include_archived")
	}
	c.want(c.call(200, "POST", p+"/restore", ""), nil, "deleted_at")
}

func TestActivitiesAPI(t *testing.T) {
	c := setup(t)
	c.want(c.call(200, "GET", "/activities/current", ""), nil, "activity")
	if o := c.call(200, "GET", "/activities/current", ""); len(o) != 1 {
		t.Errorf("поле activity обязательно: %v", o)
	}
	res := c.call(200, "POST", "/activities/start", `{"title":"Отчёт","tags":["работа"]}`)
	c.want(res, nil, "paused")
	id := get(res, "activity", "id").(string)
	seg := get(res, "activity", "segments", 0, "id").(string)
	c.call(422, "POST", "/activities/start", `{}`)
	c.call(422, "POST", "/activities/start", `{"title":"а","task_id":"x"}`)
	c.call(404, "POST", "/activities/start", `{"task_id":"x"}`)

	c.clock.Add(time.Hour)
	c.want(c.call(200, "GET", "/activities/current", ""), 3600, "activity", "total_seconds")
	c.want(c.call(409, "DELETE", "/segments/"+seg, ""), "conflict", "error", "code")
	a := c.call(200, "POST", "/activities/"+id+"/pause", `{"comment":"п. 3","ended_at":"2026-12-31T14:10:00+03:00"}`)
	c.want(a, "paused", "state")
	c.want(a, 3000, "total_seconds")
	c.want(a, "п. 3", "last_comment")
	c.call(409, "POST", "/activities/"+id+"/pause", "")
	c.call(422, "POST", "/activities/"+id+"/finish", `{"ended_at":"вчера"}`)
	c.want(c.call(200, "POST", "/activities/"+id+"/finish", ""), "finished", "state")
	c.want(c.call(200, "POST", "/activities/"+id+"/finish", ""), "finished", "state")
	c.call(409, "POST", "/activities/start", `{"activity_id":"`+id+`"}`)
	c.want(c.call(200, "POST", "/activities/"+id+"/reopen", ""), "paused", "state")
	c.call(409, "POST", "/activities/"+id+"/reopen", "")
	c.want(c.call(200, "PATCH", "/activities/"+id, `{"title":"Отчёт 2","tags":[]}`), "Отчёт 2", "title")

	lunch := c.call(200, "POST", "/activities/start", `{"title":"Обед"}`)
	lid := get(lunch, "activity", "id").(string)
	body := `{"started_at":"2026-12-31T10:00:00Z","ended_at":"2026-12-31T10:30:00Z","comment":"суп"}`
	o := c.call(409, "POST", "/activities/"+lid+"/segments", body)
	c.want(o, "segment_overlap", "error", "code")
	c.want(o, "Отчёт 2", "conflicts", 0, "activity_title")
	c.want(o, seg, "conflicts", 0, "segment", "id")
	c.call(422, "POST", "/activities/"+lid+"/segments?on_overlap=x", body)
	o = c.call(201, "POST", "/activities/"+lid+"/segments?on_overlap=trim", body)
	c.want(o, "2026-12-31T10:30:00Z", "trimmed", 0, "segment", "started_at")
	c.want(o, 2, "activity", "segments_count")
	o = c.call(200, "PATCH", "/segments/"+seg, `{"comment":null}`)
	c.want(o, nil, "activity", "last_comment")
	c.want(o, "[]", "trimmed")
	c.call(204, "DELETE", "/segments/"+seg, "")

	if n := length(c.call(200, "GET", "/activities?state=running&from=2026-12-31&to=2026-12-31", ""), "items"); n != 1 {
		t.Errorf("идущих %d", n)
	}
	if n := length(c.call(200, "GET", "/activities?from=2027-01-01", ""), "items"); n != 0 {
		t.Errorf("завтрашних %d", n)
	}
	c.call(422, "GET", "/activities?state=x", "")
	c.call(422, "GET", "/activities?from=x", "")
	c.call(204, "DELETE", "/activities/"+lid, "")
	c.call(404, "GET", "/activities/"+lid, "")
}

func TestDayJournalTagsSuggestAPI(t *testing.T) {
	c := setup(t)
	c.call(201, "POST", "/tasks/quick", `{"text":"Стоматолог; 15:00 1ч; здоровье"}`)
	c.call(201, "POST", "/tasks/quick", `{"text":"Созвон; 11:00; работа"}`)
	plain := c.call(201, "POST", "/tasks/quick", `{"text":"Письмо; работа"}`)
	c.call(201, "POST", "/recurring", `{"title":"Зарядка"}`)
	c.call(201, "POST", "/recurring", `{"title":"По понедельникам","weekdays":[1]}`)
	c.call(200, "POST", "/activities/start", `{"title":"Обед"}`)
	c.clock.Add(10 * time.Minute)
	c.call(200, "POST", "/activities/start", `{"task_id":"`+plain["id"].(string)+`"}`)
	c.clock.Add(20 * time.Minute)

	d := c.call(200, "GET", "/days/today", "")
	c.want(d, "2026-12-31", "date")
	c.want(d, true, "is_today")
	c.want(d, "Письмо", "current", "title")
	c.want(d, "Обед", "paused", 0, "title")
	c.want(d, "Созвон", "timed", 0, "title")
	c.want(d, "Стоматолог", "timed", 1, "title")
	c.want(d, "running", "tasks", 0, "activity_state")
	c.want(d, "Зарядка", "recurring", 0, "recurring", "title")
	c.want(d, 5, "counts", "total")
	f := c.call(200, "GET", "/days/2026-12-31?tag=работа", "")
	c.want(f, 5, "counts", "total")
	c.want(f, 2, "counts", "shown")
	c.want(f, "[]", "paused")
	c.want(f, "Письмо", "current", "title")
	next := c.call(200, "GET", "/days/2027-01-01", "")
	c.want(next, nil, "current")
	c.want(next, "[]", "paused")
	c.want(next, false, "is_today")
	c.call(422, "GET", "/days/вчера", "")

	j := c.call(200, "GET", "/journal/day?date=2026-12-31", "")
	c.want(j, 1800, "total_seconds")
	c.want(j, "работа", "by_tag", 0, "tag")
	c.want(j, nil, "by_tag", 1, "tag")
	c.want(j, 600, "by_tag", 1, "seconds")
	j = c.call(200, "GET", "/journal/day?date=2026-12-31&tag=", "")
	c.want(j, 600, "total_seconds")
	if length(j, "activities") != 1 || length(j, "by_tag") != 2 {
		t.Errorf("%v", j)
	}
	c.call(422, "GET", "/journal/day", "")
	w := c.call(200, "GET", "/journal/week?date=2026-12-31", "")
	c.want(w, "2026-12-28", "from")
	c.want(w, 1800, "days", 3, "seconds")
	c.call(422, "GET", "/journal/week", "")

	tags := c.call(200, "GET", "/tags", "")
	c.want(tags, "работа", "items", 0, "name")
	c.want(tags, 3, "items", 0, "count")
	if length(c.call(200, "GET", "/tags?q=здо", ""), "items") != 1 || length(c.call(200, "GET", "/tags?q=%25", ""), "items") != 0 {
		t.Error("поиск тегов по началу имени")
	}

	s := c.call(200, "GET", "/activities/suggest", "")
	c.want(s, "Обед", "paused", 0, "title")
	if length(s, "today") != 3 { // два дела без занятия и зарядка
		t.Errorf("%v", s["today"])
	}
	s = c.call(200, "GET", "/activities/suggest?q=СТОМ", "")
	c.want(s, "Стоматолог", "today", 0, "title")
	c.want(s, "[]", "history")
}

func TestRequestCarriesTasksOver(t *testing.T) {
	c := setup(t)
	task := c.call(201, "POST", "/tasks", `{"title":"Тянется"}`)
	c.clock.Add(48 * time.Hour)
	c.auth = initData(testkit.Alice, c.clock.Now())
	d := c.call(200, "GET", "/days/today", "")
	c.want(d, task["id"], "tasks", 0, "id")
	c.want(d, 2, "tasks", 0, "carried_days")
	if length(c.call(200, "GET", "/days/2026-12-31", ""), "tasks") != 0 {
		t.Error("в прошлом дне перенесённого дела нет")
	}
}

func TestWebhook(t *testing.T) {
	c := setup(t)
	if w := c.do("", "POST", "/telegram/webhook/wrong", `{"update_id":1}`); w.Code != 404 || len(*c.updates) != 0 {
		t.Errorf("%d", w.Code)
	}
	if w := c.do("", "POST", "/telegram/webhook/hook-secret", `{"update_id":1}`); w.Code != 200 || len(*c.updates) != 1 {
		t.Errorf("%d", w.Code)
	}
	if w := c.do("", "POST", "/telegram/webhook/hook-secret", `мусор`); w.Code != 200 {
		t.Errorf("повторять неразборчивое обновление незачем: %d", w.Code)
	}
}

// TestDataErrorsAre422 проверяет, что негодные значения не доходят до базы ошибкой 500.
func TestDataErrorsAre422(t *testing.T) {
	c := setup(t)
	id := c.call(201, "POST", "/tasks", `{"title":"Дело"}`)["id"].(string)
	rec := c.call(201, "POST", "/recurring", `{"title":"Зарядка"}`)["id"].(string)
	act := get(c.call(200, "POST", "/activities/start", `{"title":"Обед"}`), "activity", "id").(string)
	for _, date := range []string{"0000-01-01", "1969-12-31", "9999-12-31"} {
		c.call(422, "POST", "/tasks", `{"title":"а","date":"`+date+`"}`)
		c.call(422, "PATCH", "/tasks/"+id, `{"date":"`+date+`"}`)
		c.call(422, "POST", "/recurring/"+rec+"/entries", `{"date":"`+date+`"}`)
		for _, path := range []string{
			"/tasks?date=", "/days/", "/journal/day?date=", "/journal/week?date=",
			"/recurring/" + rec + "/entries?from=", "/recurring/" + rec + "/entries?to=", "/activities?from=", "/activities?to=",
		} {
			c.call(422, "GET", path+date, "")
		}
	}
	c.call(200, "GET", "/journal/week?date=9998-12-31", "")
	c.call(422, "POST", "/activities/"+act+"/segments", `{"started_at":"0000-01-01T00:00:00+03:00","ended_at":"2026-12-31T09:00:00Z"}`)
	c.call(422, "GET", "/tags?q=%00", "")
	c.call(200, "GET", "/tasks?tag=%FF", "")
	c.call(422, "GET", "/tasks?cursor=99999999999999999999", "")
	c.call(200, "GET", "/tasks?cursor=9223372036854775807", "")
	c.call(422, "POST", "/tasks", `{"title":"а","duration_minutes":99999999999999999999}`)
	c.call(201, "POST", "/tasks", `{"title":"а","duration_minutes":9223372036854775807}`)
	c.call(422, "POST", "/recurring", `{"title":"а","weekdays":[9223372036854775807]}`)
}

func TestRepeatedUpdateIsSkipped(t *testing.T) {
	s, _ := testkit.Service(t)
	u := testkit.User(t, s, testkit.Alice)
	tg := &testkit.Telegram{}
	b := &bot.Bot{Service: s, Telegram: tg}
	h := httpapi.New(httpapi.Options{Service: s, WebhookSecret: "hook-secret", OnUpdate: b.Handle})
	send := func(updateID int) {
		t.Helper()
		body := fmt.Sprintf(`{"update_id":%d,"message":{"message_id":1,"from":{"id":1001,"first_name":"Тест"},"chat":{"id":1001,"type":"private"},"text":"Дело"}}`, updateID)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/telegram/webhook/hook-secret", strings.NewReader(body)))
		if w.Code != 200 {
			t.Errorf("код %d", w.Code)
		}
	}
	count := func() int {
		t.Helper()
		l, err := s.Tasks(context.Background(), u, app.TaskFilter{}, app.Page{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return len(l.Items)
	}
	send(77)
	send(77)
	if count() != 1 || len(tg.Messages) != 1 {
		t.Errorf("повтор обновления: дел %d, сообщений %d", count(), len(tg.Messages))
	}
	send(78)
	if count() != 2 {
		t.Errorf("новое обновление с тем же текстом — новое дело, дел %d", count())
	}
}
