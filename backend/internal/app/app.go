// Package app — предметная логика планировщика поверх PostgreSQL.
// Структуры с json-тегами совпадают со схемами docs/openapi.yaml.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/arrowwhi/planer_bot/backend/internal/quick"
)

// Service — вход во всю предметную логику.
type Service struct {
	DB *pgxpool.Pool
	// Allowed — белый список Telegram ID.
	Allowed map[int64]bool
	// Clock подменяется в тестах.
	Clock func() time.Time
}

// Connect открывает пул соединений; моменты времени из базы приходят в UTC.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.AfterConnect = func(_ context.Context, c *pgx.Conn) error {
		c.TypeMap().RegisterType(&pgtype.Type{
			Name: "timestamptz", OID: pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		})
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// New создаёт сервис с системными часами.
func New(db *pgxpool.Pool, allowed map[int64]bool) *Service {
	return &Service{DB: db, Allowed: allowed, Clock: time.Now}
}

// Now — текущий момент в UTC с точностью до секунды.
func (s *Service) Now() time.Time { return s.Clock().UTC().Truncate(time.Second) }

// Ошибки предметного слоя; HTTP-слой переводит их в коды ответа.
var (
	ErrNotFound     = errors.New("не найдено")
	ErrForbidden    = errors.New("пользователь не в белом списке")
	ErrUnauthorized = errors.New("нет или неверная авторизация")
)

// ValidationError — ошибка в данных запроса (422).
type ValidationError struct {
	Message string
	Fields  map[string]string
}

func (e *ValidationError) Error() string { return e.Message }

func invalid(field, msg string) *ValidationError {
	return &ValidationError{Message: msg, Fields: map[string]string{field: msg}}
}

// ConflictError — действие невозможно в текущем состоянии (409).
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return e.Message }

// OverlapError — отрезок пересекается с другими (409 со списком).
type OverlapError struct{ Conflicts []SegmentConflict }

func (e *OverlapError) Error() string {
	return "отрезок пересекается с другими"
}

// Opt — поле JSON, для которого важно отличать «не передано», null и значение.
type Opt[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// UnmarshalJSON вызывается только для переданных полей, в том числе для null.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

// Val создаёт переданное значение (удобно в коде бота и тестах).
func Val[T any](v T) Opt[T] { return Opt[T]{Set: true, Value: v} }

// Null создаёт переданный null.
func Null[T any]() Opt[T] { return Opt[T]{Set: true, Null: true} }

// querier — общее между пулом и транзакцией.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// tx выполняет fn в транзакции, заблокировав строку пользователя: все изменения
// занятий и отрезков одного пользователя идут строго по очереди.
func (s *Service) tx(ctx context.Context, userID string, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
			return err
		}
		return fn(tx)
	})
}

type sqlArgs struct{ vals []any }

func (a *sqlArgs) add(v any) string {
	a.vals = append(a.vals, v)
	return "$" + strconv.Itoa(len(a.vals))
}

var (
	reUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reTime = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

// IsUUID проверяет формат идентификатора.
func IsUUID(s string) bool { return reUUID.MatchString(s) }

// ValidDate проверяет календарную дату YYYY-MM-DD и то, что год в допустимом диапазоне.
func ValidDate(s string) bool {
	d, err := time.Parse(quick.DateLayout, s)
	return err == nil && quick.ValidYear(d.Year())
}

// AddDays сдвигает календарную дату.
func AddDays(date string, n int) string {
	d, _ := time.Parse(quick.DateLayout, date)
	return d.AddDate(0, 0, n).Format(quick.DateLayout)
}

// Weekday возвращает день недели даты: 1 — понедельник, 7 — воскресенье.
func Weekday(date string) int {
	d, _ := time.Parse(quick.DateLayout, date)
	if d.Weekday() == time.Sunday {
		return 7
	}
	return int(d.Weekday())
}

// LocalTime собирает момент из календарной даты и времени суток в часовом поясе.
func LocalTime(date, hhmm string, loc *time.Location) time.Time {
	d, _ := time.Parse(quick.DateLayout, date)
	h, m := 0, 0
	if len(hhmm) == 5 {
		h, _ = strconv.Atoi(hhmm[:2])
		m, _ = strconv.Atoi(hhmm[3:])
	}
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc)
}

// dayBounds — границы суток [from, to) в часовом поясе.
func dayBounds(date string, loc *time.Location) (time.Time, time.Time) {
	from := LocalTime(date, "00:00", loc)
	return from, LocalTime(AddDays(date, 1), "00:00", loc)
}

// clip возвращает длину пересечения отрезка с интервалом [from, to) в секундах.
func clip(start, end, from, to time.Time) int {
	if start.Before(from) {
		start = from
	}
	if end.After(to) {
		end = to
	}
	if !end.After(start) {
		return 0
	}
	return int(end.Sub(start) / time.Second)
}

func validTitle(v string) (string, *ValidationError) {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n < 1 || n > 200 {
		return "", invalid("title", "Название должно быть от 1 до 200 символов")
	}
	return v, nil
}

// normalizeTag приводит тег из запроса к хранимому виду.
func normalizeTag(t string) string {
	if out := quick.NormalizeTags([]string{t}); len(out) > 0 {
		return out[0]
	}
	return ""
}

// cleanComment обрезает пробелы; пустой комментарий хранится как null.
func cleanComment(c string) *string {
	c = strings.TrimSpace(c)
	if c == "" {
		return nil
	}
	return &c
}

// notNull запрещает null в поле, которое в контракте не nullable.
func notNull[T any](field string, o Opt[T]) error {
	if o.Null {
		return invalid(field, "Поле не может быть null")
	}
	return nil
}

func validTags(in []string) ([]string, *ValidationError) {
	for _, t := range in {
		if strings.ContainsAny(strings.TrimSpace(t), " \t\n") {
			return nil, invalid("tags", "Тег не может содержать пробелы")
		}
	}
	return quick.NormalizeTags(in), nil
}

var remindValues = map[int]bool{5: true, 10: true, 30: true, 60: true, 120: true, 180: true}

// applyRemind — общая часть правил напоминания у дела и регулярного дела.
func applyRemind(mode *string, minutes **int, inMode Opt[string], inMinutes Opt[int]) *ValidationError {
	if inMode.Set {
		if inMode.Null || (inMode.Value != "default" && inMode.Value != "off" && inMode.Value != "custom") {
			return invalid("remind_mode", "Допустимые значения: default, off, custom")
		}
		*mode = inMode.Value
	}
	if inMinutes.Set {
		if inMinutes.Null {
			*minutes = nil
		} else {
			if !remindValues[inMinutes.Value] {
				return invalid("remind_minutes", "Допустимые значения: 5, 10, 30, 60, 120, 180")
			}
			v := inMinutes.Value
			*minutes = &v
			if !inMode.Set {
				*mode = "custom"
			}
		}
	}
	if *mode == "custom" && *minutes == nil {
		return invalid("remind_minutes", "Для remind_mode=custom нужно remind_minutes")
	}
	if *mode != "custom" {
		*minutes = nil
	}
	return nil
}

// effectiveRemind — итоговое «за сколько минут напомнить»; nil — напоминания не будет.
func effectiveRemind(mode string, minutes *int, hasTime bool, def *int) *int {
	if !hasTime {
		return nil
	}
	switch mode {
	case "off":
		return nil
	case "custom":
		return minutes
	}
	return def
}

func likePattern(q string, prefixOnly bool) string {
	q = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	if prefixOnly {
		return q + "%"
	}
	return "%" + q + "%"
}

// List — страница списка.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// paginate собирает страницу из выборки, в которой запрошена одна лишняя строка.
func paginate[T any](rows []T, p Page) *List[T] {
	l := &List[T]{Items: rows}
	if len(rows) > p.Limit {
		l.Items = rows[:p.Limit]
		c := strconv.Itoa(p.Offset + p.Limit)
		l.NextCursor = &c
	}
	if l.Items == nil {
		l.Items = []T{}
	}
	return l
}

// Page — постраничный вывод: limit 1..200 (по умолчанию 50) и непрозрачный курсор.
type Page struct {
	Limit  int
	Offset int
}

func (p Page) sql(a *sqlArgs) string {
	return " LIMIT " + a.add(p.Limit+1) + " OFFSET " + a.add(p.Offset)
}

// ParsePage разбирает limit и cursor из запроса.
func ParsePage(limit, cursor string) (Page, error) {
	p := Page{Limit: 50}
	if limit != "" {
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 || n > 200 {
			return p, invalid("limit", "limit должен быть от 1 до 200")
		}
		p.Limit = n
	}
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return p, invalid("cursor", "Неверный курсор")
		}
		p.Offset = n
	}
	return p, nil
}
