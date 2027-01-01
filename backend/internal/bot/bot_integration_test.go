package bot_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
	"github.com/arrowwhi/planer_bot/backend/internal/testkit"
)

var ctx = context.Background()

type env struct {
	t     *testing.T
	s     *app.Service
	clock *testkit.Clock
	u     *app.User
	tg    *testkit.Telegram
	b     *bot.Bot
	last  int64 // update_id последнего обновления
}

// handle передаёт боту новое обновление.
func (e *env) handle(upd *telegram.Update) {
	e.last++
	upd.UpdateID = e.last
	e.b.Handle(ctx, upd)
}

func setup(t *testing.T) *env {
	s, clock := testkit.Service(t)
	tg := &testkit.Telegram{}
	return &env{t: t, s: s, clock: clock, u: testkit.User(t, s, testkit.Alice), tg: tg, b: &bot.Bot{Service: s, Telegram: tg, PublicURL: "https://planner.example"}}
}

// say отправляет боту сообщение и возвращает ответ.
func (e *env) say(from int64, text string) testkit.Sent {
	e.t.Helper()
	before := len(e.tg.Messages)
	e.handle(&telegram.Update{Message: &telegram.Message{
		MessageID: 1, From: &telegram.User{ID: from, FirstName: "Тест"}, Chat: telegram.Chat{ID: from, Type: "private"}, Text: text,
	}})
	if len(e.tg.Messages) != before+1 {
		e.t.Fatalf("%q: ответов %d", text, len(e.tg.Messages)-before)
	}
	return e.tg.Messages[before]
}

var reTag = regexp.MustCompile(`<[^>]+>`)

// press нажимает кнопку под сообщением и возвращает текст всплывающего ответа.
func (e *env) press(from int64, m testkit.Sent, button string) string {
	e.t.Helper()
	before := len(e.tg.Answers)
	data := m.Button(e.t, button).Data
	if data == "" || len(data) > 64 {
		e.t.Fatalf("callback_data %q", data)
	}
	e.handle(&telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID: "q", From: telegram.User{ID: from, FirstName: "Тест"}, Data: data,
		Message: &telegram.Message{MessageID: 7, Chat: telegram.Chat{ID: from, Type: "private"}, Text: reTag.ReplaceAllString(m.Text, "")},
	}})
	if len(e.tg.Answers) != before+1 {
		e.t.Fatalf("на нажатие нужен ровно один ответ, получено %d", len(e.tg.Answers)-before)
	}
	return e.tg.Answers[before]
}

func (e *env) tasks() []app.Task {
	e.t.Helper()
	l, err := e.s.Tasks(ctx, e.u, app.TaskFilter{}, app.Page{Limit: 50})
	if err != nil {
		e.t.Fatal(err)
	}
	return l.Items
}

func (e *env) start(title string) *app.Activity {
	e.t.Helper()
	r, err := e.s.Start(ctx, e.u, app.ActivityStart{Title: &title})
	if err != nil {
		e.t.Fatal(err)
	}
	return r.Activity
}

func (e *env) contains(s string, want ...string) {
	e.t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			e.t.Errorf("нет %q в %q", w, s)
		}
	}
}

func TestQuickLineCreatesTask(t *testing.T) {
	e := setup(t)
	m := e.say(testkit.Alice, "Созвон <с Олей>; завтра 15:00 1ч; работа")
	want := "<b>Добавлено: Созвон &lt;с Олей&gt;</b>\nзавтра, пт 1 января · 15:00–16:00 · #работа\nНапомню за 10 мин"
	if m.Text != want {
		t.Errorf("%q", m.Text)
	}
	list := e.tasks()
	if len(list) != 1 || list[0].Title != "Созвон <с Олей>" || *list[0].Date != "2027-01-01" {
		t.Fatalf("%+v", list)
	}
	if url := m.Button(t, "Изменить").WebApp.URL; url != "https://planner.example/?task="+list[0].ID {
		t.Errorf("%s", url)
	}

	// Чужое нажатие ничего не удаляет.
	e.contains(e.press(testkit.Bob, m, "Отменить"), "Не найдено")
	if len(e.tasks()) != 1 {
		t.Fatal("чужая кнопка удалила дело")
	}
	e.press(testkit.Alice, m, "Отменить")
	edit := e.tg.Edits[len(e.tg.Edits)-1]
	if len(e.tasks()) != 0 || edit.Text != "Отменено" || edit.Keyboard != nil || edit.MessageID != 7 {
		t.Errorf("%+v", edit)
	}
}

func TestQuickLineErrorSavesNothing(t *testing.T) {
	e := setup(t)
	m := e.say(testkit.Alice, "Созвон; завтра в три")
	want := "<b>Не понял дату «завтра в три»</b>\nДело не сохранено. Примеры: завтра 15:00 · пт · 12.01 18:30 1ч · потом"
	if m.Text != want || len(e.tasks()) != 0 {
		t.Errorf("%q, дел %d", m.Text, len(e.tasks()))
	}
}

func TestAccessAndChats(t *testing.T) {
	e := setup(t)
	if m := e.say(testkit.Stranger, "Дело"); m.Text != "Доступ закрыт" {
		t.Errorf("%q", m.Text)
	}
	var n int
	if err := e.s.DB.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n != 1 {
		t.Errorf("пользователей %d, %v", n, err)
	}
	before := len(e.tg.Messages)
	e.handle(&telegram.Update{Message: &telegram.Message{From: &telegram.User{ID: testkit.Alice}, Chat: telegram.Chat{ID: -5, Type: "group"}, Text: "Дело"}})
	if len(e.tg.Messages) != before || len(e.tasks()) != 0 {
		t.Error("группы бот не обслуживает")
	}
	m := e.say(testkit.Alice, "/start")
	if m.Button(t, "Открыть планировщик").WebApp.URL != "https://planner.example/" {
		t.Errorf("%+v", m.Keyboard)
	}
	e.contains(e.say(testkit.Alice, "/что").Text, "Не знаю такой команды")
}

func TestCurrentCommands(t *testing.T) {
	e := setup(t)
	for _, cmd := range []string{"/now", "/pause", "/done"} {
		e.contains(e.say(testkit.Alice, cmd).Text, "ничего не идёт")
	}
	a := e.start("Отчёт")
	e.clock.Add(42 * time.Minute)
	m := e.say(testkit.Alice, "/now@planner_bot")
	e.contains(m.Text, "Сейчас: Отчёт", "Идёт 42м, с 13:20")
	e.press(testkit.Alice, m, "Пауза")
	if got, _ := e.s.Activity(ctx, e.u, a.ID); got.State != app.StatePaused {
		t.Errorf("%+v", got)
	}
	e.contains(e.say(testkit.Alice, "/now").Text, "На паузе", "Отчёт — 42м")
	// Повторное нажатие на старом сообщении не ломается.
	e.contains(e.press(testkit.Alice, m, "Пауза"), "не идёт")
	e.start("Отчёт")
	e.contains(e.say(testkit.Alice, "/done").Text, "Завершено: Отчёт")
}

func TestReminderButtons(t *testing.T) {
	e := setup(t)
	task, err := e.s.CreateTask(ctx, e.u, app.TaskCreate{Title: "Врач", Time: app.Val("15:00")})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.s.CreateRecurring(ctx, e.u, app.RecurringPatch{Title: app.Val("Зарядка"), Time: app.Val("15:00")})
	if err != nil {
		t.Fatal(err)
	}
	message := func(kind bot.ReminderKind, id string) testkit.Sent {
		text, kb := bot.ReminderMessage(bot.Reminder{Kind: kind, ID: id, Title: "Врач", Start: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}, e.clock.Now(), e.u.Loc())
		return testkit.Sent{Text: text, Keyboard: kb}
	}
	tm, rm := message(bot.KindTask, task.ID), message(bot.KindRecurring, rec.ID)

	e.contains(e.press(testkit.Alice, tm, "Отложить на 10 мин"), "Отложено до 13:30")
	edit := e.tg.Edits[len(e.tg.Edits)-1]
	e.contains(edit.Text, "<b>Через 1 час 40 мин: Врач</b>\nсегодня, 15:00", "\n\nОтложено до 13:30")
	if edit.Keyboard != nil {
		t.Error("кнопки должны исчезнуть")
	}
	e.contains(e.press(testkit.Alice, rm, "Отложить на 1 ч"), "Отложено до 14:20")
	e.contains(e.press(testkit.Alice, tm, "Начать"), "Начато в 13:20")
	e.clock.Add(time.Minute)
	e.contains(e.press(testkit.Alice, rm, "Начать"), "На паузе: Врач")
	e.contains(e.press(testkit.Alice, rm, "Готово"), "Готово")
	e.contains(e.press(testkit.Alice, tm, "Готово"), "Готово")

	got, err := e.s.Task(ctx, e.u, task.ID)
	if err != nil || got.Status != "done" {
		t.Errorf("%+v %v", got, err)
	}
	entries, err := e.s.Entries(ctx, e.u, rec.ID, "", "", app.Page{Limit: 5})
	if err != nil || len(entries.Items) != 1 || entries.Items[0].Kind != "check" {
		t.Errorf("%+v %v", entries, err)
	}
}

func TestTimerButtons(t *testing.T) {
	e := setup(t)
	a := e.start("Отчёт")
	started := e.clock.Now()
	e.clock.Add(3 * time.Hour) // 16:20
	text, kb := bot.TimerMessage(a, started, e.clock.Now(), e.u.Loc(), "https://planner.example")
	m := testkit.Sent{Text: text, Keyboard: kb}

	e.press(testkit.Alice, m, "Да, продолжаю")
	if got, _ := e.s.Activity(ctx, e.u, a.ID); got.State != app.StateRunning {
		t.Fatal("подтверждение не должно менять занятие")
	}
	e.contains(e.press(testkit.Bob, m, "Закончил в 15:00"), "Не найдено")
	e.contains(e.press(testkit.Alice, m, "Закончил в 15:00"), "Завершено в 15:00, всего 1ч 40м")
	got, err := e.s.Activity(ctx, e.u, a.ID)
	if err != nil || got.State != app.StateFinished || got.TotalSeconds != 100*60 {
		t.Errorf("%+v %v", got, err)
	}
	e.contains(e.press(testkit.Alice, m, "Закончил в 16:00"), "уже не идёт")
}

func TestTokens(t *testing.T) {
	e := setup(t)
	m := e.say(testkit.Alice, "/tokens скрипт")
	plain := regexp.MustCompile(`plr_[A-Za-z0-9_-]{43}`).FindString(m.Text)
	if plain == "" {
		t.Fatalf("%q", m.Text)
	}
	if u, err := e.s.AuthToken(ctx, plain); err != nil || u.ID != e.u.ID {
		t.Fatalf("%+v %v", u, err)
	}
	var stored int
	if err := e.s.DB.QueryRow(ctx, `SELECT count(*) FROM api_tokens k WHERE k::text LIKE '%' || $1 || '%'`, plain).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("открытый токен в базе: %d %v", stored, err)
	}

	list := e.say(testkit.Alice, "/tokens")
	e.contains(list.Text, "скрипт — выдан 31.12.2026, использован 31.12.2026 13:20")
	if strings.Contains(list.Text, "plr_") {
		t.Error("список не должен показывать токены")
	}
	e.press(testkit.Alice, list, "Выдать токен")
	e.contains(e.tg.Messages[len(e.tg.Messages)-1].Text, "plr_")

	e.contains(e.press(testkit.Bob, list, "Отозвать «скрипт»"), "уже отозван")
	if _, err := e.s.AuthToken(ctx, plain); err != nil {
		t.Errorf("чужой отзыв сработал: %v", err)
	}
	e.contains(e.press(testkit.Alice, list, "Отозвать «скрипт»"), "отозван")
	if _, err := e.s.AuthToken(ctx, plain); !errors.Is(err, app.ErrUnauthorized) {
		t.Errorf("отозванный токен: %v", err)
	}
}

func TestUpdateDecoding(t *testing.T) {
	var u telegram.Update
	err := json.Unmarshal([]byte(`{"update_id":1,"callback_query":{"id":"5","from":{"id":1001},"data":"ts:x","message":{"message_id":3,"chat":{"id":1001,"type":"private"},"date":0}}}`), &u)
	if err != nil || u.CallbackQuery.Message.MessageID != 3 || u.CallbackQuery.From.ID != 1001 {
		t.Errorf("%+v %v", u, err)
	}
}

func TestPanicDoesNotEscapeHandle(t *testing.T) {
	e := setup(t)
	e.tg.OnSend = func(int64) { panic("сбой") }
	e.handle(&telegram.Update{Message: &telegram.Message{
		From: &telegram.User{ID: testkit.Alice}, Chat: telegram.Chat{ID: testkit.Alice, Type: "private"}, Text: "/now",
	}})
	e.tg.OnSend = nil
	e.contains(e.say(testkit.Alice, "/now").Text, "ничего не идёт")
}
