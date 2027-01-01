// Package notify раз в минуту отправляет наступившие напоминания и сводки.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/bot"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

const (
	tickInterval  = time.Minute
	purgeInterval = 24 * time.Hour
	keepFor       = 30 * 24 * time.Hour
)

// Notifier — планировщик уведомлений.
type Notifier struct {
	Service   *app.Service
	Telegram  telegram.Client
	PublicURL string

	purgedAt time.Time
}

// Run выполняет тик сразу и затем раз в минуту, пока не отменят контекст.
func (n *Notifier) Run(ctx context.Context) {
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		n.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick проверяет всех пользователей; ошибка или паника по одному не мешает остальным.
func (n *Notifier) Tick(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("планировщик: паника", "panic", p, "stack", string(debug.Stack()))
		}
	}()
	users, err := n.Service.Users(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("планировщик: не удалось получить пользователей", "err", err)
		}
		return
	}
	for _, u := range users {
		if ctx.Err() != nil {
			return
		}
		if err := n.user(ctx, u); err != nil && ctx.Err() == nil {
			slog.Error("планировщик: ошибка по пользователю", "user", u.ID, "err", err)
		}
	}
	if now := n.Service.Now(); now.Sub(n.purgedAt) >= purgeInterval {
		if err := n.Service.Purge(ctx, keepFor); err != nil {
			slog.Error("планировщик: не удалось удалить старые служебные записи", "err", err)
			return
		}
		n.purgedAt = now
	}
}

// user выполняет проверки независимо: сбой одной не отменяет другие.
func (n *Notifier) user(ctx context.Context, u *app.User) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("паника: %v\n%s", p, debug.Stack())
		}
	}()
	if err := n.Service.CarryOver(ctx, u); err != nil {
		return err
	}
	return errors.Join(n.reminders(ctx, u), n.timer(ctx, u), n.morning(ctx, u), n.evening(ctx, u))
}

func (n *Notifier) reminders(ctx context.Context, u *app.User) error {
	now := n.Service.Now()
	tasks, err := n.Service.ReminderTasks(ctx, u)
	if err != nil {
		return err
	}
	recs, err := n.Service.RecurringList(ctx, u, false)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range append(taskReminders(tasks, now, u.Loc()), recurringReminders(recs, now, u.Loc())...) {
		text, kb := bot.ReminderMessage(d.reminder, now, u.Loc())
		errs = append(errs, n.send(ctx, u, d.key, text, kb))
	}
	return errors.Join(errs...)
}

func (n *Notifier) timer(ctx context.Context, u *app.User) error {
	hours := u.Settings.TimerReminderHours
	if hours == nil {
		return nil
	}
	a, err := n.Service.Current(ctx, u)
	if err != nil || a == nil || a.Last() == nil {
		return err
	}
	now, g := n.Service.Now(), a.Last()
	count := timerCount(g.StartedAt, now, *hours)
	if count < 1 {
		return nil
	}
	text, kb := bot.TimerMessage(a, g.StartedAt, now, u.Loc(), n.PublicURL)
	return n.send(ctx, u, fmt.Sprintf("timer:%s:%d:%d", g.ID, *hours, count), text, kb)
}

func (n *Notifier) morning(ctx context.Context, u *app.User) error {
	return n.summary(ctx, u, "morning", u.Settings.MorningSummary, func(string, time.Time) (string, error) {
		d, err := n.Service.Day(ctx, u, "today", "")
		if err != nil {
			return "", err
		}
		return bot.MorningMessage(d, n.Service.Now(), u.Loc()), nil
	})
}

func (n *Notifier) evening(ctx context.Context, u *app.User) error {
	return n.summary(ctx, u, "evening", u.Settings.EveningSummary, func(date string, now time.Time) (string, error) {
		r, err := n.Service.Evening(ctx, u, date)
		if err != nil {
			return "", err
		}
		return bot.EveningMessage(r, date, now, u.Loc()), nil
	})
}

// summary отправляет сводку, если идёт её окно; пустая сводка ключ не занимает.
func (n *Notifier) summary(ctx context.Context, u *app.User, kind string, st app.SummarySetting,
	build func(date string, now time.Time) (string, error),
) error {
	now := n.Service.Now()
	date, ok := summaryDue(st.Time, now, u.Loc())
	if !st.Enabled || !ok {
		return nil
	}
	key := kind + ":" + date
	if sent, err := n.Service.NotificationSent(ctx, u, key); err != nil || sent {
		return err
	}
	text, err := build(date, now)
	if err != nil || text == "" {
		return err
	}
	return n.send(ctx, u, key, text, bot.OpenPlanner(n.PublicURL))
}

// send занимает ключ и отправляет сообщение. Если Telegram явно отказал временной ошибкой,
// ключ освобождается до следующего тика. При сетевом сбое сообщение могло уйти, поэтому ключ остаётся.
func (n *Notifier) send(ctx context.Context, u *app.User, key, text string, kb telegram.Keyboard) error {
	// Остановка сервиса не должна прерывать отправку между ключом и сообщением.
	ctx = context.WithoutCancel(ctx)
	claimed, err := n.Service.ClaimNotification(ctx, u, key)
	if err != nil || !claimed {
		return err
	}
	err = n.Telegram.SendMessage(ctx, u.TelegramID, text, kb)
	var apiErr *telegram.APIError
	if errors.As(err, &apiErr) && apiErr.Temporary() {
		return errors.Join(err, n.Service.ReleaseNotification(ctx, u, key))
	}
	return err
}
