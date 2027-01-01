// Package testkit — общая обвязка тестов: чистая схема PostgreSQL, управляемые часы
// и поддельный клиент Telegram.
package testkit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/migrate"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

// Выдуманные данные тестов.
const (
	BotToken = "123456:TEST"
	Alice    = int64(1001)
	Bob      = int64(1002)
	Stranger = int64(9999)
)

// Start — четверг 31 декабря 2026, 13:20 по Москве.
var Start = time.Date(2026, 12, 31, 10, 20, 0, 0, time.UTC)

// Clock — часы, которые переводит тест.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now возвращает установленное время.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set переводит часы на момент t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// Add переводит часы вперёд.
func (c *Clock) Add(d time.Duration) { c.Set(c.Now().Add(d)) }

// Service поднимает сервис в отдельной чистой схеме базы из TEST_DATABASE_URL.
func Service(t *testing.T) (*app.Service, *Clock) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	must(t, err)
	raw := make([]byte, 8)
	_, err = rand.Read(raw)
	must(t, err)
	schema := "test_" + hex.EncodeToString(raw)
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	must(t, err)

	u, err := url.Parse(dsn)
	must(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := app.Connect(ctx, u.String())
	must(t, err)
	t.Cleanup(func() {
		db.Close()
		_, err := admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
		if err != nil {
			t.Error(err)
		}
	})
	must(t, migrate.Up(ctx, db))

	clock := &Clock{now: Start}
	svc := app.New(db, map[int64]bool{Alice: true, Bob: true})
	svc.Clock = clock.Now
	return svc, clock
}

// User создаёт пользователя из белого списка.
func User(t *testing.T, s *app.Service, id int64) *app.User {
	t.Helper()
	u, err := s.EnsureUser(context.Background(), id, "Тест", "")
	must(t, err)
	return u
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Sent — сообщение, отправленное или исправленное ботом.
type Sent struct {
	ChatID, MessageID int64
	Text              string
	Keyboard          telegram.Keyboard
}

// Button ищет кнопку по тексту.
func (s Sent) Button(t *testing.T, text string) telegram.Button {
	t.Helper()
	for _, row := range s.Keyboard {
		for _, b := range row {
			if b.Text == text {
				return b
			}
		}
	}
	t.Fatalf("нет кнопки %q в сообщении %q", text, s.Text)
	return telegram.Button{}
}

// Telegram записывает вызовы вместо обращения к Bot API.
type Telegram struct {
	Messages []Sent
	Edits    []Sent
	Answers  []string
	// Err возвращает SendMessage вместо отправки.
	Err error
	// OnSend вызывается перед отправкой; тест может в нём запаниковать.
	OnSend func(chatID int64)
}

// SendMessage запоминает сообщение.
func (f *Telegram) SendMessage(_ context.Context, chatID int64, html string, kb telegram.Keyboard) error {
	if f.OnSend != nil {
		f.OnSend(chatID)
	}
	if f.Err != nil {
		return f.Err
	}
	f.Messages = append(f.Messages, Sent{ChatID: chatID, Text: html, Keyboard: kb})
	return nil
}

// EditMessageText запоминает правку.
func (f *Telegram) EditMessageText(_ context.Context, chatID, messageID int64, html string, kb telegram.Keyboard) error {
	f.Edits = append(f.Edits, Sent{chatID, messageID, html, kb})
	return nil
}

// AnswerCallbackQuery запоминает ответ на нажатие.
func (f *Telegram) AnswerCallbackQuery(_ context.Context, _, text string) error {
	f.Answers = append(f.Answers, text)
	return nil
}

// SetWebhook ничего не делает.
func (f *Telegram) SetWebhook(context.Context, string) error { return nil }

// SetMyCommands ничего не делает.
func (f *Telegram) SetMyCommands(context.Context, []telegram.Command) error { return nil }
