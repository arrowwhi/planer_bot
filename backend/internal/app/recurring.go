package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Recurring — регулярное дело.
type Recurring struct {
	ID                     string     `json:"id"`
	Title                  string     `json:"title"`
	Weekdays               []int      `json:"weekdays"`
	Time                   *string    `json:"time"`
	RemindMode             string     `json:"remind_mode"`
	RemindMinutes          *int       `json:"remind_minutes"`
	EffectiveRemindMinutes *int       `json:"effective_remind_minutes"`
	Tags                   []string   `json:"tags"`
	Note                   string     `json:"note"`
	DeletedAt              *time.Time `json:"deleted_at"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`

	SnoozedUntil *time.Time `json:"-"`
}

// OnDate сообщает, запланировано ли дело на день недели этой даты.
func (r *Recurring) OnDate(date string) bool {
	return len(r.Weekdays) == 0 || slices.Contains(r.Weekdays, Weekday(date))
}

// RecurringPatch — поля регулярного дела; при создании обязательно только название.
type RecurringPatch struct {
	Title         Opt[string]   `json:"title"`
	Weekdays      Opt[[]int]    `json:"weekdays"`
	Time          Opt[string]   `json:"time"`
	RemindMode    Opt[string]   `json:"remind_mode"`
	RemindMinutes Opt[int]      `json:"remind_minutes"`
	Tags          Opt[[]string] `json:"tags"`
	Note          Opt[string]   `json:"note"`
}

// RecurringEntry — подход: галочка или завершённое занятие.
type RecurringEntry struct {
	ID          string     `json:"id"`
	RecurringID string     `json:"recurring_id"`
	Date        string     `json:"date"`
	Kind        string     `json:"kind"`
	ActivityID  *string    `json:"activity_id"`
	StartedAt   *time.Time `json:"started_at"`
	Seconds     int        `json:"seconds"`
	Comment     *string    `json:"comment"`
	CreatedAt   time.Time  `json:"created_at"`
}

func queryRecurring(ctx context.Context, q querier, u *User, tail string, args ...any) ([]Recurring, error) {
	rows, err := q.Query(ctx, `SELECT r.id::text, r.title, r.weekdays, r.time, r.remind_mode, r.remind_minutes, r.tags,
		r.note, r.snoozed_until, r.deleted_at, r.created_at, r.updated_at
		FROM recurring r WHERE r.user_id = $1 `+tail, append([]any{u.ID}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Recurring, error) {
		var r Recurring
		err := row.Scan(&r.ID, &r.Title, &r.Weekdays, &r.Time, &r.RemindMode, &r.RemindMinutes, &r.Tags,
			&r.Note, &r.SnoozedUntil, &r.DeletedAt, &r.CreatedAt, &r.UpdatedAt)
		r.EffectiveRemindMinutes = effectiveRemind(r.RemindMode, r.RemindMinutes, r.Time != nil, u.Settings.DefaultRemindMinutes)
		return r, err
	})
}

func getRecurring(ctx context.Context, q querier, u *User, id string) (*Recurring, error) {
	if !IsUUID(id) {
		return nil, ErrNotFound
	}
	list, err := queryRecurring(ctx, q, u, `AND r.id = $2`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

func getActiveRecurring(ctx context.Context, q querier, u *User, id string) (*Recurring, error) {
	r, err := getRecurring(ctx, q, u, id)
	if err == nil && r.DeletedAt != nil {
		return nil, ErrNotFound
	}
	return r, err
}

// Recurring возвращает регулярное дело, в том числе удалённое.
func (s *Service) Recurring(ctx context.Context, u *User, id string) (*Recurring, error) {
	return getRecurring(ctx, s.DB, u, id)
}

// RecurringList — регулярные дела; удалённые — только с includeArchived.
func (s *Service) RecurringList(ctx context.Context, u *User, includeArchived bool) ([]Recurring, error) {
	tail := `AND r.deleted_at IS NULL `
	if includeArchived {
		tail = ``
	}
	return queryRecurring(ctx, s.DB, u, tail+`ORDER BY r.seq`)
}

// RecurringOn — неудалённые регулярные дела, запланированные на дату.
func (s *Service) RecurringOn(ctx context.Context, u *User, date string) ([]Recurring, error) {
	return queryRecurring(ctx, s.DB, u, `AND r.deleted_at IS NULL AND (r.weekdays = '{}' OR $2 = ANY(r.weekdays))
		ORDER BY r.time NULLS LAST, r.seq`, Weekday(date))
}

func (r *Recurring) apply(in RecurringPatch) error {
	if err := errors.Join(notNull("weekdays", in.Weekdays), validOptTime(in.Time), notNull("tags", in.Tags), notNull("note", in.Note)); err != nil {
		return err
	}
	if in.Title.Set {
		title, verr := validTitle(in.Title.Value)
		if verr != nil {
			return verr
		}
		r.Title = title
	}
	if in.Weekdays.Set {
		days := append([]int{}, in.Weekdays.Value...)
		for _, d := range days {
			if d < 1 || d > 7 {
				return invalid("weekdays", "Дни недели — числа от 1 до 7")
			}
		}
		slices.Sort(days)
		r.Weekdays = slices.Compact(days)
	}
	if in.Time.Set {
		t := optPtr(in.Time)
		if deref(t) != deref(r.Time) {
			r.SnoozedUntil = nil
		}
		r.Time = t
	}
	if verr := applyRemind(&r.RemindMode, &r.RemindMinutes, in.RemindMode, in.RemindMinutes); verr != nil {
		return verr
	}
	if in.Tags.Set {
		tags, verr := validTags(in.Tags.Value)
		if verr != nil {
			return verr
		}
		r.Tags = tags
	}
	if in.Note.Set {
		r.Note = in.Note.Value
	}
	return nil
}

// CreateRecurring создаёт регулярное дело.
func (s *Service) CreateRecurring(ctx context.Context, u *User, in RecurringPatch) (*Recurring, error) {
	in.Title.Set = true
	r := &Recurring{Weekdays: []int{}, RemindMode: "default", Tags: []string{}}
	if err := r.apply(in); err != nil {
		return nil, err
	}
	var id string
	err := s.DB.QueryRow(ctx, `INSERT INTO recurring
		(user_id, title, weekdays, time, remind_mode, remind_minutes, tags, note, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9) RETURNING id::text`,
		u.ID, r.Title, r.Weekdays, r.Time, r.RemindMode, r.RemindMinutes, r.Tags, r.Note, s.Now()).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.Recurring(ctx, u, id)
}

// PatchRecurring меняет переданные поля регулярного дела.
func (s *Service) PatchRecurring(ctx context.Context, u *User, id string, in RecurringPatch) (*Recurring, error) {
	var out *Recurring
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		r, err := getActiveRecurring(ctx, tx, u, id)
		if err != nil {
			return err
		}
		if err := r.apply(in); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE recurring SET title = $3, weekdays = $4, time = $5, remind_mode = $6,
			remind_minutes = $7, tags = $8, note = $9, snoozed_until = $10, updated_at = $11 WHERE user_id = $1 AND id = $2`,
			u.ID, id, r.Title, r.Weekdays, r.Time, r.RemindMode, r.RemindMinutes, r.Tags, r.Note, r.SnoozedUntil, s.Now()); err != nil {
			return err
		}
		out, err = getRecurring(ctx, tx, u, id)
		return err
	})
	return out, err
}

// DeleteRecurring мягко удаляет регулярное дело; подходы и занятия остаются.
func (s *Service) DeleteRecurring(ctx context.Context, u *User, id string) error {
	return s.setDeleted(ctx, u, "recurring", id, true)
}

// RestoreRecurring возвращает удалённое регулярное дело.
func (s *Service) RestoreRecurring(ctx context.Context, u *User, id string) (*Recurring, error) {
	if err := s.setDeleted(ctx, u, "recurring", id, false); err != nil {
		return nil, err
	}
	return s.Recurring(ctx, u, id)
}

// SnoozeRecurring откладывает напоминание о регулярном деле.
func (s *Service) SnoozeRecurring(ctx context.Context, u *User, id string, until time.Time) error {
	tag, err := s.DB.Exec(ctx, `UPDATE recurring SET snoozed_until = $3 WHERE user_id = $1 AND id = $2 AND deleted_at IS NULL`,
		u.ID, id, until)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// queryEntries объединяет галочки и завершённые занятия. Занятие, у которого удалили
// все отрезки, относится к дню своего создания.
func queryEntries(ctx context.Context, q querier, u *User, args *sqlArgs, tail string) ([]RecurringEntry, error) {
	rows, err := q.Query(ctx, `
		SELECT id, recurring_id, date::text, kind, activity_id, started_at, seconds, comment, created_at FROM (
			SELECT e.id::text, e.recurring_id::text, e.date, 'check' AS kind, NULL::text AS activity_id,
				NULL::timestamptz AS started_at, 0::bigint AS seconds, e.comment, e.created_at, e.seq
			FROM recurring_entries e WHERE e.user_id = $1
			UNION ALL
			SELECT a.id::text, a.recurring_id::text, (COALESCE(g.started_at, a.created_at) AT TIME ZONE $2::text)::date,
				'activity', a.id::text, g.started_at, COALESCE(g.seconds, 0)::bigint,
				(SELECT s.comment FROM segments s WHERE s.activity_id = a.id ORDER BY s.started_at DESC LIMIT 1),
				a.created_at, a.seq
			FROM activities a
			LEFT JOIN LATERAL (SELECT min(s.started_at) AS started_at, sum(extract(epoch FROM s.ended_at - s.started_at)) AS seconds
				FROM segments s WHERE s.activity_id = a.id) g ON true
			WHERE a.user_id = $1 AND a.recurring_id IS NOT NULL AND a.state = 'finished'
		) x `+tail, args.vals...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RecurringEntry])
}

func entryArgs(u *User) *sqlArgs { return &sqlArgs{vals: []any{u.ID, u.loc.String()}} }

// Entries — подходы регулярного дела, новые сверху; from и to — даты включительно или пустые строки.
func (s *Service) Entries(ctx context.Context, u *User, recurringID, from, to string, p Page) (*List[RecurringEntry], error) {
	if _, err := s.Recurring(ctx, u, recurringID); err != nil {
		return nil, err
	}
	if err := validRange(from, to); err != nil {
		return nil, err
	}
	args := entryArgs(u)
	tail := `WHERE x.recurring_id = ` + args.add(recurringID) + `::uuid::text`
	if from != "" {
		tail += ` AND x.date >= ` + args.add(from)
	}
	if to != "" {
		tail += ` AND x.date <= ` + args.add(to)
	}
	rows, err := queryEntries(ctx, s.DB, u, args,
		tail+` ORDER BY x.date DESC, COALESCE(x.started_at, x.created_at) DESC, x.seq DESC, x.id`+p.sql(args))
	if err != nil {
		return nil, err
	}
	return paginate(rows, p), nil
}

func validRange(from, to string) error {
	if from != "" && !ValidDate(from) {
		return invalid("from", "Дата должна быть в формате ГГГГ-ММ-ДД")
	}
	if to != "" && !ValidDate(to) {
		return invalid("to", "Дата должна быть в формате ГГГГ-ММ-ДД")
	}
	return nil
}

func getEntry(ctx context.Context, q querier, u *User, recurringID, id string) (*RecurringEntry, error) {
	if !IsUUID(recurringID) || !IsUUID(id) {
		return nil, ErrNotFound
	}
	args := entryArgs(u)
	list, err := queryEntries(ctx, q, u, args,
		`WHERE x.recurring_id = `+args.add(recurringID)+`::uuid::text AND x.id = `+args.add(id)+`::uuid::text`)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// EntryCreate — новая галочка; дата по умолчанию сегодня.
type EntryCreate struct {
	Date    Opt[string] `json:"date"`
	Comment Opt[string] `json:"comment"`
}

// AddEntry добавляет подход-галочку.
func (s *Service) AddEntry(ctx context.Context, u *User, recurringID string, in EntryCreate) (*RecurringEntry, error) {
	if _, err := getActiveRecurring(ctx, s.DB, u, recurringID); err != nil {
		return nil, err
	}
	now := s.Now()
	date := u.DateOf(now)
	if in.Date.Set {
		if !ValidDate(in.Date.Value) {
			return nil, invalid("date", "Дата должна быть в формате ГГГГ-ММ-ДД")
		}
		date = in.Date.Value
	}
	var out *RecurringEntry
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO recurring_entries (user_id, recurring_id, date, comment, created_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			u.ID, recurringID, date, cleanComment(in.Comment.Value), now).Scan(&id)
		if err != nil {
			return err
		}
		if err := clearRecurringSnooze(ctx, tx, u, recurringID); err != nil {
			return err
		}
		out, err = getEntry(ctx, tx, u, recurringID, id)
		return err
	})
	return out, err
}

// clearRecurringSnooze снимает отложенное напоминание: подход начат или уже отмечен.
func clearRecurringSnooze(ctx context.Context, tx pgx.Tx, u *User, id string) error {
	_, err := tx.Exec(ctx, `UPDATE recurring SET snoozed_until = NULL WHERE user_id = $1 AND id = $2`, u.ID, id)
	return err
}

// EntryPatch — новый комментарий подхода; поле обязательно, null очищает.
type EntryPatch struct {
	Comment Opt[string] `json:"comment"`
}

// PatchEntry меняет комментарий подхода: у занятия — комментарий последнего отрезка.
func (s *Service) PatchEntry(ctx context.Context, u *User, recurringID, id string, in EntryPatch) (*RecurringEntry, error) {
	var out *RecurringEntry
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		e, err := getEntry(ctx, tx, u, recurringID, id)
		if err != nil {
			return err
		}
		if !in.Comment.Set {
			return invalid("comment", "Нужно поле comment")
		}
		sql := `UPDATE recurring_entries SET comment = $3 WHERE user_id = $1 AND id = $2`
		if e.Kind == "activity" {
			sql = `UPDATE segments SET comment = $3 WHERE user_id = $1 AND id =
				(SELECT id FROM segments WHERE activity_id = $2 ORDER BY started_at DESC LIMIT 1)`
		}
		tag, err := tx.Exec(ctx, sql, u.ID, id, cleanComment(in.Comment.Value))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return &ConflictError{"У подхода нет отрезков, комментарий сохранить некуда"}
		}
		out, err = getEntry(ctx, tx, u, recurringID, id)
		return err
	})
	return out, err
}

// DeleteEntry удаляет подход-галочку.
func (s *Service) DeleteEntry(ctx context.Context, u *User, recurringID, id string) error {
	e, err := getEntry(ctx, s.DB, u, recurringID, id)
	if err != nil {
		return err
	}
	if e.Kind == "activity" {
		return &ConflictError{"Подход создан занятием: удали или верни само занятие"}
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM recurring_entries WHERE user_id = $1 AND id = $2`, u.ID, id)
	return err
}
