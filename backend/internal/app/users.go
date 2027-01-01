package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/arrowwhi/planer_bot/backend/internal/quick"
)

// User — пользователь и его настройки.
type User struct {
	ID         string   `json:"id"`
	TelegramID int64    `json:"telegram_id"`
	FirstName  string   `json:"first_name"`
	Username   *string  `json:"username"`
	Settings   Settings `json:"settings"`

	loc *time.Location
}

// Settings — настройки пользователя.
type Settings struct {
	Timezone             string         `json:"timezone"`
	DefaultRemindMinutes *int           `json:"default_remind_minutes"`
	TimerReminderHours   *int           `json:"timer_reminder_hours"`
	MorningSummary       SummarySetting `json:"morning_summary"`
	EveningSummary       SummarySetting `json:"evening_summary"`
}

// SummarySetting — включена ли сводка и во сколько она приходит.
type SummarySetting struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
}

// Loc — часовой пояс пользователя.
func (u *User) Loc() *time.Location { return u.loc }

// DateOf — календарная дата момента в поясе пользователя.
func (u *User) DateOf(t time.Time) string { return t.In(u.loc).Format(quick.DateLayout) }

const userCols = `u.id::text, u.telegram_id, u.first_name, u.username, u.timezone, u.default_remind_minutes,
	u.timer_reminder_hours, u.morning_enabled, u.morning_time, u.evening_enabled, u.evening_time`

func scanUser(row pgx.Row) (*User, error) {
	u := &User{}
	st := &u.Settings
	err := row.Scan(&u.ID, &u.TelegramID, &u.FirstName, &u.Username, &st.Timezone, &st.DefaultRemindMinutes,
		&st.TimerReminderHours, &st.MorningSummary.Enabled, &st.MorningSummary.Time,
		&st.EveningSummary.Enabled, &st.EveningSummary.Time)
	if err != nil {
		return nil, err
	}
	if u.loc, err = time.LoadLocation(st.Timezone); err != nil {
		u.loc = time.UTC
	}
	return u, nil
}

// EnsureUser возвращает пользователя Telegram, создавая его при первом обращении.
func (s *Service) EnsureUser(ctx context.Context, telegramID int64, firstName, username string) (*User, error) {
	if !s.Allowed[telegramID] {
		return nil, ErrForbidden
	}
	var uname *string
	if username != "" {
		uname = &username
	}
	u, err := scanUser(s.DB.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.telegram_id = $1`, telegramID))
	if err == nil && u.FirstName == firstName && deref(u.Username) == username {
		return u, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return scanUser(s.DB.QueryRow(ctx, `
		INSERT INTO users AS u (telegram_id, first_name, username, created_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (telegram_id) DO UPDATE SET first_name = EXCLUDED.first_name, username = EXCLUDED.username
		RETURNING `+userCols, telegramID, firstName, uname, s.Now()))
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Users возвращает пользователей из белого списка.
func (s *Service) Users(ctx context.Context) ([]*User, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+userCols+` FROM users u ORDER BY u.created_at, u.id`)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*User, error) { return scanUser(r) })
	if err != nil {
		return nil, err
	}
	var out []*User
	for _, u := range all {
		if s.Allowed[u.TelegramID] {
			out = append(out, u)
		}
	}
	return out, nil
}

// SettingsPatch — изменяемые настройки; передаются только нужные поля.
type SettingsPatch struct {
	Timezone             Opt[string]       `json:"timezone"`
	DefaultRemindMinutes Opt[int]          `json:"default_remind_minutes"`
	TimerReminderHours   Opt[int]          `json:"timer_reminder_hours"`
	MorningSummary       Opt[summaryPatch] `json:"morning_summary"`
	EveningSummary       Opt[summaryPatch] `json:"evening_summary"`
}

type summaryPatch struct {
	Enabled *bool   `json:"enabled"`
	Time    *string `json:"time"`
}

// PatchSettings меняет настройки и возвращает обновлённого пользователя.
func (s *Service) PatchSettings(ctx context.Context, u *User, in SettingsPatch) (*User, error) {
	fields := map[string]string{}
	var set []string
	args := &sqlArgs{vals: []any{u.ID}}

	if in.Timezone.Set {
		ok, err := s.validTimezone(ctx, in.Timezone.Value)
		if err != nil {
			return nil, err
		}
		if !ok {
			fields["timezone"] = "Неизвестный часовой пояс"
		}
		set = append(set, "timezone = "+args.add(in.Timezone.Value))
	}
	if o := in.DefaultRemindMinutes; o.Set {
		if !o.Null && !remindValues[o.Value] {
			fields["default_remind_minutes"] = "Допустимые значения: 5, 10, 30, 60, 120, 180 или null"
		}
		set = append(set, "default_remind_minutes = "+args.add(optPtr(o)))
	}
	if o := in.TimerReminderHours; o.Set {
		if !o.Null && (o.Value < 1 || o.Value > 12) {
			fields["timer_reminder_hours"] = "Допустимо от 1 до 12 часов или null"
		}
		set = append(set, "timer_reminder_hours = "+args.add(optPtr(o)))
	}
	for _, sm := range []struct {
		name string
		o    Opt[summaryPatch]
	}{{"morning", in.MorningSummary}, {"evening", in.EveningSummary}} {
		if !sm.o.Set {
			continue
		}
		v := sm.o.Value
		if v.Enabled == nil || v.Time == nil || !reTime.MatchString(*v.Time) {
			fields[sm.name+"_summary"] = "Нужны enabled и time в формате ЧЧ:ММ"
			continue
		}
		set = append(set, sm.name+"_enabled = "+args.add(*v.Enabled), sm.name+"_time = "+args.add(*v.Time))
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Message: "Неверные значения настроек", Fields: fields}
	}
	if len(set) == 0 {
		return u, nil
	}
	return scanUser(s.DB.QueryRow(ctx,
		`UPDATE users u SET `+strings.Join(set, ", ")+` WHERE u.id = $1 RETURNING `+userCols, args.vals...))
}

// validTimezone: зону должны знать и Go, и PostgreSQL — даты подходов считаются в базе.
func (s *Service) validTimezone(ctx context.Context, name string) (bool, error) {
	if name == "" || name == "Local" {
		return false, nil
	}
	if _, err := time.LoadLocation(name); err != nil {
		return false, nil
	}
	var t time.Time
	err := s.DB.QueryRow(ctx, `SELECT (now() AT TIME ZONE $1::text) AT TIME ZONE 'UTC'`, name).Scan(&t)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22023" {
		return false, nil
	}
	return err == nil, err
}

func optPtr[T any](o Opt[T]) *T {
	if o.Null || !o.Set {
		return nil
	}
	return &o.Value
}

// Token — персональный токен API. Сам токен нигде не хранится, только его SHA-256.
type Token struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// CreateToken выдаёт токен; открытое значение возвращается единственный раз.
func (s *Service) CreateToken(ctx context.Context, u *User, name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 50 {
		return "", invalid("name", "Имя токена должно быть от 1 до 50 символов")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	plain := "plr_" + base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(plain))
	_, err := s.DB.Exec(ctx, `INSERT INTO api_tokens (user_id, name, token_hash, created_at) VALUES ($1, $2, $3, $4)`,
		u.ID, name, hash[:], s.Now())
	return plain, err
}

// Tokens — действующие токены пользователя.
func (s *Service) Tokens(ctx context.Context, u *User) ([]Token, error) {
	rows, err := s.DB.Query(ctx, `SELECT id::text, name, created_at, last_used_at FROM api_tokens
		WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at, id`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Token])
}

// RevokeToken отзывает токен.
func (s *Service) RevokeToken(ctx context.Context, u *User, id string) error {
	if !IsUUID(id) {
		return ErrNotFound
	}
	tag, err := s.DB.Exec(ctx, `UPDATE api_tokens SET revoked_at = $3 WHERE user_id = $1 AND id = $2 AND revoked_at IS NULL`,
		u.ID, id, s.Now())
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// AuthToken находит владельца токена API и отмечает использование.
func (s *Service) AuthToken(ctx context.Context, plain string) (*User, error) {
	hash := sha256.Sum256([]byte(plain))
	u, err := scanUser(s.DB.QueryRow(ctx, `SELECT `+userCols+`
		FROM api_tokens k JOIN users u ON u.id = k.user_id
		WHERE k.token_hash = $1 AND k.revoked_at IS NULL`, hash[:]))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if !s.Allowed[u.TelegramID] {
		return nil, ErrForbidden
	}
	if _, err := s.DB.Exec(ctx, `UPDATE api_tokens SET last_used_at = $2 WHERE token_hash = $1`, hash[:], s.Now()); err != nil {
		return nil, fmt.Errorf("отметка использования токена: %w", err)
	}
	return u, nil
}
