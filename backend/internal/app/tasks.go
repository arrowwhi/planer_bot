package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/planer_bot/backend/internal/quick"
)

// Task — дело на день или из копилки.
type Task struct {
	ID                     string     `json:"id"`
	Title                  string     `json:"title"`
	Date                   *string    `json:"date"`
	OriginDate             *string    `json:"origin_date"`
	CarriedDays            int        `json:"carried_days"`
	Time                   *string    `json:"time"`
	DurationMinutes        *int       `json:"duration_minutes"`
	RemindMode             string     `json:"remind_mode"`
	RemindMinutes          *int       `json:"remind_minutes"`
	EffectiveRemindMinutes *int       `json:"effective_remind_minutes"`
	Tags                   []string   `json:"tags"`
	Status                 string     `json:"status"`
	CompletedAt            *time.Time `json:"completed_at"`
	TrackedSeconds         int        `json:"tracked_seconds"`
	ActivityState          *string    `json:"activity_state"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`

	SnoozedUntil *time.Time `json:"-"`
}

// TaskCreate — поля нового дела. Date не передано — сегодня, null — в копилку.
type TaskCreate struct {
	Title           string        `json:"title"`
	Date            Opt[string]   `json:"date"`
	Time            Opt[string]   `json:"time"`
	DurationMinutes Opt[int]      `json:"duration_minutes"`
	RemindMode      Opt[string]   `json:"remind_mode"`
	RemindMinutes   Opt[int]      `json:"remind_minutes"`
	Tags            Opt[[]string] `json:"tags"`
}

// TaskPatch — изменяемые поля дела.
type TaskPatch struct {
	Title           Opt[string]   `json:"title"`
	Date            Opt[string]   `json:"date"`
	Time            Opt[string]   `json:"time"`
	DurationMinutes Opt[int]      `json:"duration_minutes"`
	RemindMode      Opt[string]   `json:"remind_mode"`
	RemindMinutes   Opt[int]      `json:"remind_minutes"`
	Tags            Opt[[]string] `json:"tags"`
}

// TaskFilter — условия списка дел.
type TaskFilter struct {
	Date    string
	Backlog bool
	Status  string
	Tag     string
}

// CarryOver переносит невыполненные дела прошлых дней на сегодня. Отложенное напоминание
// остаётся: его могли отложить через полночь.
func (s *Service) CarryOver(ctx context.Context, u *User) error {
	_, err := s.DB.Exec(ctx, `UPDATE tasks SET date = $2
		WHERE user_id = $1 AND status = 'open' AND deleted_at IS NULL AND date < $2`, u.ID, u.DateOf(s.Now()))
	return err
}

// queryTasks выбирает дела; $1 в args — пользователь, $2 — текущий момент.
func queryTasks(ctx context.Context, q querier, u *User, args *sqlArgs, tail string) ([]Task, error) {
	rows, err := q.Query(ctx, `
		SELECT t.id::text, t.title, t.date::text, t.origin_date::text, t.time, t.duration_minutes,
			t.remind_mode, t.remind_minutes, t.tags, t.status, t.completed_at, t.snoozed_until, t.created_at, t.updated_at,
			COALESCE((SELECT sum(extract(epoch FROM GREATEST(COALESCE(s.ended_at, $2), s.started_at) - s.started_at))
				FROM segments s JOIN activities a ON a.id = s.activity_id WHERE a.task_id = t.id), 0)::bigint,
			(SELECT a.state FROM activities a WHERE a.task_id = t.id AND a.state <> 'finished'
				ORDER BY a.state = 'running' DESC LIMIT 1)
		FROM tasks t WHERE t.user_id = $1 `+tail, args.vals...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Task, error) {
		var t Task
		err := r.Scan(&t.ID, &t.Title, &t.Date, &t.OriginDate, &t.Time, &t.DurationMinutes,
			&t.RemindMode, &t.RemindMinutes, &t.Tags, &t.Status, &t.CompletedAt, &t.SnoozedUntil, &t.CreatedAt, &t.UpdatedAt,
			&t.TrackedSeconds, &t.ActivityState)
		if err != nil {
			return t, err
		}
		if t.Date != nil && t.OriginDate != nil {
			t.CarriedDays = max(daysBetween(*t.OriginDate, *t.Date), 0)
		}
		t.EffectiveRemindMinutes = effectiveRemind(t.RemindMode, t.RemindMinutes, t.Time != nil, u.Settings.DefaultRemindMinutes)
		return t, nil
	})
}

func daysBetween(from, to string) int {
	a, _ := time.Parse(quick.DateLayout, from)
	b, _ := time.Parse(quick.DateLayout, to)
	return int(b.Sub(a) / (24 * time.Hour))
}

func (s *Service) taskArgs(u *User) *sqlArgs { return &sqlArgs{vals: []any{u.ID, s.Now()}} }

func (s *Service) getTask(ctx context.Context, q querier, u *User, id string) (*Task, error) {
	if !IsUUID(id) {
		return nil, ErrNotFound
	}
	args := s.taskArgs(u)
	list, err := queryTasks(ctx, q, u, args, `AND t.deleted_at IS NULL AND t.id = `+args.add(id))
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// Task возвращает неудалённое дело.
func (s *Service) Task(ctx context.Context, u *User, id string) (*Task, error) {
	return s.getTask(ctx, s.DB, u, id)
}

// Tasks — список дел.
func (s *Service) Tasks(ctx context.Context, u *User, f TaskFilter, p Page) (*List[Task], error) {
	if f.Date != "" && f.Backlog {
		return nil, invalid("backlog", "date и backlog=true нельзя передавать вместе")
	}
	args := s.taskArgs(u)
	tail := `AND t.deleted_at IS NULL`
	order := ` ORDER BY t.seq DESC`
	if f.Date != "" {
		if !ValidDate(f.Date) {
			return nil, invalid("date", "Дата должна быть в формате ГГГГ-ММ-ДД")
		}
		tail += ` AND t.date = ` + args.add(f.Date)
		order = ` ORDER BY t.time NULLS LAST, t.seq`
	}
	if f.Backlog {
		tail += ` AND t.date IS NULL`
	}
	if f.Status != "" {
		if f.Status != "open" && f.Status != "done" {
			return nil, invalid("status", "Допустимые значения: open, done")
		}
		tail += ` AND t.status = ` + args.add(f.Status)
	}
	if f.Tag != "" {
		tail += ` AND ` + args.add(normalizeTag(f.Tag)) + ` = ANY(t.tags)`
	}
	rows, err := queryTasks(ctx, s.DB, u, args, tail+order+p.sql(args))
	if err != nil {
		return nil, err
	}
	return paginate(rows, p), nil
}

// dayTasks — все неудалённые дела дня.
func (s *Service) dayTasks(ctx context.Context, u *User, date string) ([]Task, error) {
	args := s.taskArgs(u)
	return queryTasks(ctx, s.DB, u, args,
		`AND t.deleted_at IS NULL AND t.date = `+args.add(date)+` ORDER BY t.time NULLS LAST, t.seq`)
}

func validOptTime(o Opt[string]) error {
	if o.Set && !o.Null && !reTime.MatchString(o.Value) {
		return invalid("time", "Время должно быть в формате ЧЧ:ММ")
	}
	return nil
}

func validOptDuration(o Opt[int]) error {
	if o.Set && !o.Null && o.Value < 1 {
		return invalid("duration_minutes", "Длительность должна быть не меньше минуты")
	}
	return nil
}

// CreateTask создаёт дело из полей.
func (s *Service) CreateTask(ctx context.Context, u *User, in TaskCreate) (*Task, error) {
	now := s.Now()
	title, verr := validTitle(in.Title)
	if verr != nil {
		return nil, verr
	}
	var date *string
	switch {
	case !in.Date.Set:
		d := u.DateOf(now)
		date = &d
	case !in.Date.Null:
		if !ValidDate(in.Date.Value) {
			return nil, invalid("date", "Дата должна быть в формате ГГГГ-ММ-ДД")
		}
		date = &in.Date.Value
	}
	if err := errors.Join(validOptTime(in.Time), validOptDuration(in.DurationMinutes), notNull("tags", in.Tags)); err != nil {
		return nil, err
	}
	if date == nil && optPtr(in.Time) != nil {
		return nil, invalid("time", "У дела без даты не может быть времени")
	}
	mode, minutes := "default", (*int)(nil)
	if verr := applyRemind(&mode, &minutes, in.RemindMode, in.RemindMinutes); verr != nil {
		return nil, verr
	}
	tags, verr := validTags(in.Tags.Value)
	if verr != nil {
		return nil, verr
	}
	var id string
	err := s.DB.QueryRow(ctx, `INSERT INTO tasks
		(user_id, title, date, origin_date, time, duration_minutes, remind_mode, remind_minutes, tags, created_at, updated_at)
		VALUES ($1, $2, $3, $3, $4, $5, $6, $7, $8, $9, $9) RETURNING id::text`,
		u.ID, title, date, optPtr(in.Time), optPtr(in.DurationMinutes), mode, minutes, tags, now).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.Task(ctx, u, id)
}

// PatchTask меняет переданные поля дела.
func (s *Service) PatchTask(ctx context.Context, u *User, id string, in TaskPatch) (*Task, error) {
	var out *Task
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		t, err := s.getTask(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if in.Title.Set {
			title, verr := validTitle(in.Title.Value)
			if verr != nil {
				return verr
			}
			t.Title = title
		}
		if err := errors.Join(validOptTime(in.Time), validOptDuration(in.DurationMinutes), notNull("tags", in.Tags)); err != nil {
			return err
		}
		moved := false
		if in.Date.Set {
			if !in.Date.Null && !ValidDate(in.Date.Value) {
				return invalid("date", "Дата должна быть в формате ГГГГ-ММ-ДД")
			}
			date := optPtr(in.Date)
			if deref(date) != deref(t.Date) {
				t.Date, t.OriginDate = date, date
				moved = true
			}
		}
		if in.Time.Set {
			newTime := optPtr(in.Time)
			if t.Date == nil && newTime != nil {
				return invalid("time", "У дела без даты не может быть времени")
			}
			moved = moved || deref(newTime) != deref(t.Time)
			t.Time = newTime
		}
		if t.Date == nil {
			t.Time = nil
		}
		if moved {
			t.SnoozedUntil = nil
		}
		if in.DurationMinutes.Set {
			t.DurationMinutes = optPtr(in.DurationMinutes)
		}
		if verr := applyRemind(&t.RemindMode, &t.RemindMinutes, in.RemindMode, in.RemindMinutes); verr != nil {
			return verr
		}
		if in.Tags.Set {
			tags, verr := validTags(in.Tags.Value)
			if verr != nil {
				return verr
			}
			t.Tags = tags
		}
		_, err = tx.Exec(ctx, `UPDATE tasks SET title = $3, date = $4, origin_date = $5, time = $6, duration_minutes = $7,
			remind_mode = $8, remind_minutes = $9, tags = $10, snoozed_until = $11, updated_at = $12
			WHERE user_id = $1 AND id = $2`,
			u.ID, id, t.Title, t.Date, t.OriginDate, t.Time, t.DurationMinutes,
			t.RemindMode, t.RemindMinutes, t.Tags, t.SnoozedUntil, s.Now())
		if err != nil {
			return err
		}
		out, err = s.getTask(ctx, tx, u, id)
		return err
	})
	return out, err
}

// setDeleted мягко удаляет или возвращает запись в tasks или recurring; повторный вызов ничего не меняет.
func (s *Service) setDeleted(ctx context.Context, u *User, table, id string, deleted bool) error {
	if !IsUUID(id) {
		return ErrNotFound
	}
	var at *time.Time
	if deleted {
		now := s.Now()
		at = &now
	}
	tag, err := s.DB.Exec(ctx, `UPDATE `+table+` SET
		deleted_at = CASE WHEN $3::timestamptz IS NULL THEN NULL ELSE COALESCE(deleted_at, $3) END
		WHERE user_id = $1 AND id = $2`, u.ID, id, at)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// DeleteTask мягко удаляет дело.
func (s *Service) DeleteTask(ctx context.Context, u *User, id string) error {
	return s.setDeleted(ctx, u, "tasks", id, true)
}

// RestoreTask возвращает удалённое дело; если его день прошёл, дело сразу переносится на сегодня.
func (s *Service) RestoreTask(ctx context.Context, u *User, id string) (*Task, error) {
	if err := s.setDeleted(ctx, u, "tasks", id, false); err != nil {
		return nil, err
	}
	if err := s.CarryOver(ctx, u); err != nil {
		return nil, err
	}
	return s.Task(ctx, u, id)
}

// completeTask отмечает дело выполненным и завершает его незавершённые занятия. У уже
// выполненного дела статус и время не меняются, но занятия завершаются.
func completeTask(ctx context.Context, tx pgx.Tx, u *User, id string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE tasks SET status = 'done', completed_at = $3, updated_at = $3, snoozed_until = NULL
		WHERE user_id = $1 AND id = $2 AND status = 'open' AND deleted_at IS NULL`, u.ID, id, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE segments SET ended_at = GREATEST($3, started_at)
		WHERE user_id = $1 AND ended_at IS NULL AND activity_id IN (SELECT id FROM activities WHERE task_id = $2)`,
		u.ID, id, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE activities SET state = 'finished', finished_at = $3
		WHERE user_id = $1 AND task_id = $2 AND state <> 'finished'`, u.ID, id, now)
	return err
}

// CompleteTask отмечает дело выполненным.
func (s *Service) CompleteTask(ctx context.Context, u *User, id string) (*Task, error) {
	var out *Task
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		if _, err := s.getTask(ctx, tx, u, id); err != nil {
			return err
		}
		if err := completeTask(ctx, tx, u, id, s.Now()); err != nil {
			return err
		}
		var err error
		out, err = s.getTask(ctx, tx, u, id)
		return err
	})
	return out, err
}

// ReopenTask снимает отметку выполнения; занятия не трогает.
func (s *Service) ReopenTask(ctx context.Context, u *User, id string) (*Task, error) {
	if _, err := s.Task(ctx, u, id); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE tasks SET status = 'open', completed_at = NULL, updated_at = $3
		WHERE user_id = $1 AND id = $2 AND status = 'done'`, u.ID, id, s.Now()); err != nil {
		return nil, err
	}
	if err := s.CarryOver(ctx, u); err != nil {
		return nil, err
	}
	return s.Task(ctx, u, id)
}

// SnoozeTask откладывает напоминание об открытом деле.
func (s *Service) SnoozeTask(ctx context.Context, u *User, id string, until time.Time) error {
	tag, err := s.DB.Exec(ctx, `UPDATE tasks SET snoozed_until = $3
		WHERE user_id = $1 AND id = $2 AND deleted_at IS NULL AND status = 'open'`, u.ID, id, until)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ReminderTasks — открытые дела, о которых может быть пора напомнить: со временем
// в датах вчера…завтра или с отложенным напоминанием.
func (s *Service) ReminderTasks(ctx context.Context, u *User) ([]Task, error) {
	args := s.taskArgs(u)
	today := u.DateOf(s.Now())
	return queryTasks(ctx, s.DB, u, args, `AND t.deleted_at IS NULL AND t.status = 'open' AND (
		(t.time IS NOT NULL AND t.date BETWEEN `+args.add(AddDays(today, -1))+` AND `+args.add(AddDays(today, 1))+`)
		OR t.snoozed_until IS NOT NULL) ORDER BY t.date, t.time, t.seq`)
}

// ParseQuick разбирает быструю строку без сохранения.
func (s *Service) ParseQuick(u *User, text string, backlog bool) quick.Result {
	r := quick.Parse(text, s.Now().In(u.loc), backlog)
	if r.OK {
		if _, verr := validTitle(r.Title); verr != nil {
			// Отдельного кода для слишком длинного названия в контракте нет.
			return quick.Result{Error: &quick.Error{Code: quick.ErrEmptyTitle, Message: verr.Message}}
		}
	}
	return r
}

// QuickTask создаёт дело из быстрой строки. При ошибке разбора дело равно nil.
func (s *Service) QuickTask(ctx context.Context, u *User, text string, backlog bool) (*Task, quick.Result, error) {
	r := s.ParseQuick(u, text, backlog)
	if !r.OK {
		return nil, r, nil
	}
	in := TaskCreate{Title: r.Title, Tags: Val(r.Tags), Date: Null[string]()}
	if r.Date != nil {
		in.Date = Val(*r.Date)
	}
	if r.Time != nil {
		in.Time = Val(*r.Time)
	}
	if r.DurationMinutes != nil {
		in.DurationMinutes = Val(*r.DurationMinutes)
	}
	t, err := s.CreateTask(ctx, u, in)
	return t, r, err
}
