// Package bot обрабатывает сообщения, команды и кнопки чата Telegram.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

const (
	textForbidden = "Доступ закрыт"
	textFailure   = "Что-то пошло не так. Попробуй ещё раз."
	textIdle      = "Сейчас ничего не идёт"
	textHelp      = "Напиши дело одной строкой: <code>Название; дата и время; теги</code>\n" +
		"Например: <code>Созвон; завтра 15:00 1ч; работа</code>\n\n" +
		"Дата: сегодня, завтра, послезавтра, пн…вс, 12.01. Слово «потом» кладёт дело в копилку.\n\n" +
		"/now — что идёт сейчас\n/pause — поставить на паузу\n/done — завершить занятие\n/tokens — токены API"
)

// Commands — меню команд бота.
var Commands = []telegram.Command{
	{Command: "now", Description: "Что идёт сейчас"},
	{Command: "pause", Description: "Поставить занятие на паузу"},
	{Command: "done", Description: "Завершить занятие"},
	{Command: "tokens", Description: "Токены API"},
}

// Bot отвечает на обновления Telegram.
type Bot struct {
	Service   *app.Service
	Telegram  telegram.Client
	PublicURL string
}

// Handle обрабатывает одно обновление. Ошибки и паники уходят в лог, Telegram о них не узнаёт.
// Повторно доставленное обновление пропускается.
func (b *Bot) Handle(ctx context.Context, upd *telegram.Update) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("паника при обработке обновления Telegram", "update_id", upd.UpdateID, "panic", p, "stack", string(debug.Stack()))
		}
	}()
	fresh, err := b.Service.ClaimUpdate(ctx, upd.UpdateID)
	if err != nil {
		// Без отметки всё равно отвечаем: человек увидит хотя бы сообщение о сбое.
		slog.Error("не удалось отметить обновление Telegram", "update_id", upd.UpdateID, "err", err)
	} else if !fresh {
		return
	}
	switch {
	case upd.Message != nil && upd.Message.From != nil && upd.Message.Chat.Type == "private" && upd.Message.Text != "":
		err = b.message(ctx, upd.Message)
	case upd.CallbackQuery != nil:
		err = b.callback(ctx, upd.CallbackQuery)
	}
	if err != nil {
		slog.Error("ошибка обработки обновления Telegram", "update_id", upd.UpdateID, "err", err)
	}
}

// user находит или создаёт отправителя и переносит его дела на сегодня.
func (b *Bot) user(ctx context.Context, from *telegram.User) (*app.User, error) {
	u, err := b.Service.EnsureUser(ctx, from.ID, from.FirstName, from.Username)
	if err != nil {
		return nil, err
	}
	return u, b.Service.CarryOver(ctx, u)
}

func (b *Bot) message(ctx context.Context, m *telegram.Message) error {
	send := func(text string, kb telegram.Keyboard) error { return b.Telegram.SendMessage(ctx, m.Chat.ID, text, kb) }
	u, err := b.user(ctx, m.From)
	if errors.Is(err, app.ErrForbidden) {
		return send(textForbidden, nil)
	}
	var text string
	var kb telegram.Keyboard
	if err == nil {
		text, kb, err = b.reply(ctx, u, strings.TrimSpace(m.Text))
	}
	if msg, expected := userMessage(err); expected {
		return send(Esc(msg, 1000), nil)
	}
	if err != nil {
		return errors.Join(err, send(textFailure, nil))
	}
	return send(text, kb)
}

// userMessage — текст ожидаемой ошибки, который можно показать человеку.
func userMessage(err error) (string, bool) {
	var verr *app.ValidationError
	var conflict *app.ConflictError
	switch {
	case errors.As(err, &verr):
		return verr.Message, true
	case errors.As(err, &conflict):
		return conflict.Message, true
	case errors.Is(err, app.ErrNotFound):
		return "Не найдено: возможно, запись уже удалена", true
	}
	return "", false
}

func (b *Bot) reply(ctx context.Context, u *app.User, text string) (string, telegram.Keyboard, error) {
	if !strings.HasPrefix(text, "/") {
		return b.quick(ctx, u, text)
	}
	cmd, arg, _ := strings.Cut(text, " ")
	cmd, _, _ = strings.Cut(strings.ToLower(cmd), "@")
	switch cmd {
	case "/start":
		return "<b>Привет! Это планировщик</b>\n" + textHelp, OpenPlanner(b.PublicURL), nil
	case "/now":
		return b.now(ctx, u)
	case "/pause", "/done":
		return b.stopCurrent(ctx, u, cmd == "/done")
	case "/tokens":
		if arg = strings.TrimSpace(arg); arg != "" {
			text, err := b.issueToken(ctx, u, arg)
			return text, nil, err
		}
		return b.tokens(ctx, u)
	}
	return "<b>Не знаю такой команды</b>\n" + textHelp, nil, nil
}

func (b *Bot) quick(ctx context.Context, u *app.User, text string) (string, telegram.Keyboard, error) {
	t, parsed, err := b.Service.QuickTask(ctx, u, text, false)
	if err != nil {
		return "", nil, err
	}
	if !parsed.OK {
		return "<b>" + Esc(parsed.Error.Message, 500) + "</b>\n" +
			"Дело не сохранено. Примеры: завтра 15:00 · пт · 12.01 18:30 1ч · потом", nil, nil
	}
	out := "<b>Добавлено: " + Esc(t.Title, 200) + "</b>\n" + Esc(parsed.Summary, 1000)
	if t.EffectiveRemindMinutes != nil && t.Date != nil {
		// Если время дела уже прошло, напоминания не будет — не обещаем его.
		if b.Service.Now().Before(app.LocalTime(*t.Date, *t.Time, u.Loc())) {
			out += "\nНапомню за " + Minutes(*t.EffectiveRemindMinutes)
		}
	}
	row := append([]telegram.Button{btn("Отменить", cbTaskUndo, t.ID)}, webAppButton(b.PublicURL, "Изменить", "?task="+t.ID)...)
	return out, keyboard(row), nil
}

func (b *Bot) now(ctx context.Context, u *app.User) (string, telegram.Keyboard, error) {
	cur, err := b.Service.Current(ctx, u)
	if err != nil {
		return "", nil, err
	}
	if g := last(cur); g != nil {
		text := fmt.Sprintf("<b>Сейчас: %s</b>\nИдёт %s, с %s", Esc(cur.Title, 200), Spent(g.Seconds),
			clock(g.StartedAt, b.Service.Now(), u.Loc()))
		if cur.SegmentsCount > 1 {
			text += ". Всего " + Spent(cur.TotalSeconds)
		}
		return text, keyboard([]telegram.Button{btn("Пауза", cbPause, cur.ID), btn("Завершить", cbFinish, cur.ID)}), nil
	}
	paused, err := b.Service.Paused(ctx, u)
	return "<b>" + textIdle + "</b>" + section("На паузе", pausedLines(paused)), nil, err
}

func (b *Bot) stopCurrent(ctx context.Context, u *app.User, finish bool) (string, telegram.Keyboard, error) {
	cur, err := b.Service.Current(ctx, u)
	if err != nil {
		return "", nil, err
	}
	if cur == nil {
		return textIdle, nil, nil
	}
	stop := b.Service.Pause
	if finish {
		stop = b.Service.Finish
	}
	a, err := stop(ctx, u, cur.ID, app.StopInput{})
	if err != nil {
		return "", nil, err
	}
	return "<b>" + stopped(a) + ": " + Esc(a.Title, 200) + "</b>\nВсего " + Spent(a.TotalSeconds), nil, nil
}

// last — последний отрезок; nil, если занятия или отрезков нет.
func last(a *app.Activity) *app.Segment {
	if a == nil {
		return nil
	}
	return a.Last()
}

func stopped(a *app.Activity) string {
	if a.State == app.StateFinished {
		return "Завершено"
	}
	return "На паузе"
}

func (b *Bot) issueToken(ctx context.Context, u *app.User, name string) (string, error) {
	plain, err := b.Service.CreateToken(ctx, u, name)
	if err != nil {
		return "", err
	}
	return "<b>Токен «" + Esc(strings.TrimSpace(name), 50) + "»</b>\n<code>" + plain +
		"</code>\nСохрани его: больше он не покажется. Отозвать — /tokens", nil
}

func (b *Bot) tokens(ctx context.Context, u *app.User) (string, telegram.Keyboard, error) {
	list, err := b.Service.Tokens(ctx, u)
	if err != nil {
		return "", nil, err
	}
	text := "<b>Токены API</b>"
	if len(list) == 0 {
		text += "\nПока нет ни одного."
	}
	var kb telegram.Keyboard
	for i, t := range list {
		// Дальше сообщение и клавиатура вышли бы за ограничения Telegram.
		if i == 20 {
			text += fmt.Sprintf("\n…и ещё %d", len(list)-i)
			break
		}
		used := "не использовался"
		if t.LastUsedAt != nil {
			used = "использован " + t.LastUsedAt.In(u.Loc()).Format("02.01.2006 15:04")
		}
		text += fmt.Sprintf("\n• %s — выдан %s, %s", Esc(t.Name, 50), t.CreatedAt.In(u.Loc()).Format("02.01.2006"), used)
		kb = append(kb, []telegram.Button{btn("Отозвать «"+t.Name+"»", cbTokenRevoke, t.ID)})
	}
	text += "\n\nИменованный токен: <code>/tokens имя</code>"
	return text, append(kb, []telegram.Button{{Text: "Выдать токен", Data: cbTokenNew}}), nil
}

func (b *Bot) callback(ctx context.Context, q *telegram.CallbackQuery) error {
	answer := func(text string) error { return b.Telegram.AnswerCallbackQuery(ctx, q.ID, text) }
	if q.Message != nil && q.Message.Chat.Type != "private" {
		return answer("")
	}
	u, err := b.user(ctx, &q.From)
	if errors.Is(err, app.ErrForbidden) {
		return answer(textForbidden)
	}
	if err != nil {
		return errors.Join(err, answer(textFailure))
	}

	prefix, rest, _ := strings.Cut(q.Data, ":")
	if prefix == cbTokenNew || prefix == cbTokenRevoke {
		return b.tokenButton(ctx, u, q, prefix, rest)
	}
	result, err := b.press(ctx, u, prefix, rest)
	if msg, expected := userMessage(err); expected {
		result, err = msg, nil
	}
	if err != nil {
		return errors.Join(err, answer(textFailure))
	}
	err = answer(cut(result, 190))
	if q.Message == nil || q.Message.Text == "" {
		return err
	}
	text := "Отменено"
	if prefix != cbTaskUndo || result != text {
		// В нажатии приходит текст без разметки: первая строка у всех сообщений бота — заголовок.
		head, body, _ := strings.Cut(q.Message.Text, "\n")
		text = "<b>" + Esc(head, 500) + "</b>"
		if body != "" {
			text += "\n" + Esc(body, 2500)
		}
		text += "\n\n" + Esc(result, 500)
	}
	return errors.Join(err, b.Telegram.EditMessageText(ctx, q.Message.Chat.ID, q.Message.MessageID, text, nil))
}

// press выполняет действие кнопки и возвращает строку результата.
// Принадлежность записи проверяет предметный слой: чужой id — «не найдено».
func (b *Bot) press(ctx context.Context, u *app.User, prefix, rest string) (string, error) {
	id, arg, _ := strings.Cut(rest, ":")
	if !app.IsUUID(id) {
		return "", app.ErrNotFound
	}
	s := b.Service
	switch prefix {
	case cbTaskStart:
		return b.start(ctx, u, app.ActivityStart{TaskID: &id})
	case cbRecStart:
		return b.start(ctx, u, app.ActivityStart{RecurringID: &id})
	case cbTaskDone:
		_, err := s.CompleteTask(ctx, u, id)
		return "Готово", err
	case cbRecDone:
		_, err := s.AddEntry(ctx, u, id, app.EntryCreate{})
		return "Готово: подход отмечен", err
	case cbTaskSnooze1, cbRecSnooze1, cbTaskSnooze6, cbRecSnooze6:
		return b.snooze(ctx, u, prefix, id)
	case cbTaskUndo:
		return "Отменено", s.DeleteTask(ctx, u, id)
	case cbKeepGoing:
		_, err := s.Activity(ctx, u, id)
		return "Продолжаем", err
	case cbPause:
		a, err := s.Pause(ctx, u, id, app.StopInput{})
		if err != nil {
			return "", err
		}
		return stopped(a) + ", всего " + Spent(a.TotalSeconds), nil
	case cbFinish, cbFinishAt:
		return b.finish(ctx, u, id, arg)
	}
	return "", app.ErrNotFound
}

func (b *Bot) start(ctx context.Context, u *app.User, in app.ActivityStart) (string, error) {
	res, err := b.Service.Start(ctx, u, in)
	if err != nil {
		return "", err
	}
	text := "Начато"
	if g := last(res.Activity); g != nil {
		text += " в " + g.StartedAt.In(u.Loc()).Format("15:04")
	}
	if res.Paused != nil {
		text += ". " + stopped(res.Paused) + ": " + res.Paused.Title
	}
	return text, nil
}

func (b *Bot) snooze(ctx context.Context, u *app.User, prefix, id string) (string, error) {
	delay := 10 * time.Minute
	if prefix == cbTaskSnooze6 || prefix == cbRecSnooze6 {
		delay = time.Hour
	}
	until := b.Service.Now().Add(delay)
	snooze := b.Service.SnoozeTask
	if prefix == cbRecSnooze1 || prefix == cbRecSnooze6 {
		snooze = b.Service.SnoozeRecurring
	}
	return "Отложено до " + until.In(u.Loc()).Format("15:04"), snooze(ctx, u, id, until)
}

// finish завершает занятие; arg — unix-время для «Закончил в ЧЧ:00».
func (b *Bot) finish(ctx context.Context, u *app.User, id, arg string) (string, error) {
	var in app.StopInput
	if arg != "" {
		ts, err := strconv.ParseInt(arg, 10, 64)
		if err != nil {
			return "", app.ErrNotFound
		}
		// Кнопка относится к идущему отрезку: если таймер уже остановлен, время не к чему применить.
		a, err := b.Service.Activity(ctx, u, id)
		if err != nil {
			return "", err
		}
		if a.State != app.StateRunning {
			return "", &app.ConflictError{Message: "Занятие уже не идёт"}
		}
		in.EndedAt = app.Val(time.Unix(ts, 0))
	}
	a, err := b.Service.Finish(ctx, u, id, in)
	if err != nil {
		return "", err
	}
	text := "Завершено"
	if arg != "" && a.FinishedAt != nil {
		text += " в " + a.FinishedAt.In(u.Loc()).Format("15:04")
	}
	return text + ", всего " + Spent(a.TotalSeconds), nil
}

func (b *Bot) tokenButton(ctx context.Context, u *app.User, q *telegram.CallbackQuery, prefix, id string) error {
	if prefix == cbTokenNew {
		// Открытый токен уходит отдельным сообщением, список остаётся как есть.
		name := "Токен от " + b.Service.Now().In(u.Loc()).Format("02.01.2006 15:04")
		text, err := b.issueToken(ctx, u, name)
		if err != nil {
			return errors.Join(err, b.Telegram.AnswerCallbackQuery(ctx, q.ID, textFailure))
		}
		return errors.Join(b.Telegram.AnswerCallbackQuery(ctx, q.ID, "Токен выдан"),
			b.Telegram.SendMessage(ctx, q.From.ID, text, nil))
	}
	result, err := "Токен отозван", b.Service.RevokeToken(ctx, u, id)
	if errors.Is(err, app.ErrNotFound) {
		result, err = "Токен уже отозван", nil
	}
	if err != nil {
		return errors.Join(err, b.Telegram.AnswerCallbackQuery(ctx, q.ID, textFailure))
	}
	err = b.Telegram.AnswerCallbackQuery(ctx, q.ID, result)
	if q.Message == nil {
		return err
	}
	text, kb, lerr := b.tokens(ctx, u)
	if lerr != nil {
		return errors.Join(err, lerr)
	}
	return errors.Join(err, b.Telegram.EditMessageText(ctx, q.Message.Chat.ID, q.Message.MessageID, text, kb))
}
