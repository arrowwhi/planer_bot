package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Состояния занятия.
const (
	StateRunning  = "running"
	StatePaused   = "paused"
	StateFinished = "finished"
)

// Activity — запись тайм-трекера.
type Activity struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	TaskID        *string    `json:"task_id"`
	RecurringID   *string    `json:"recurring_id"`
	Tags          []string   `json:"tags"`
	State         string     `json:"state"`
	TotalSeconds  int        `json:"total_seconds"`
	SegmentsCount int        `json:"segments_count"`
	LastComment   *string    `json:"last_comment"`
	NotePreview   *string    `json:"note_preview"`
	PausedSince   *string    `json:"paused_since"`
	Segments      []Segment  `json:"segments"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Segment — непрерывный отрезок занятия; EndedAt == nil — отрезок идёт.
type Segment struct {
	ID         string     `json:"id"`
	ActivityID string     `json:"activity_id"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	Seconds    int        `json:"seconds"`
	Comment    *string    `json:"comment"`
}

func (g *Segment) end(now time.Time) time.Time {
	if g.EndedAt != nil {
		return *g.EndedAt
	}
	return now
}

func (g *Segment) setSeconds(now time.Time) {
	g.Seconds = max(int(g.end(now).Sub(g.StartedAt)/time.Second), 0)
}

// Last — последний по времени отрезок или nil.
func (a *Activity) Last() *Segment {
	if len(a.Segments) == 0 {
		return nil
	}
	return &a.Segments[len(a.Segments)-1]
}

// secondsIn — время занятия внутри интервала [from, to).
func (a *Activity) secondsIn(from, to, now time.Time) int {
	sum := 0
	for i := range a.Segments {
		sum += clip(a.Segments[i].StartedAt, a.Segments[i].end(now), from, to)
	}
	return sum
}

// queryActivities выбирает занятия вместе с отрезками; $1 в args — пользователь.
// У занятия удалённого дела task_id отдаётся как null, связь в базе остаётся.
//
// Занятия и отрезки читаются двумя запросами, поэтому вне транзакции нужен общий снимок:
// иначе отрезок, удалённый между запросами, даст несогласованное занятие.
func queryActivities(ctx context.Context, q querier, u *User, now time.Time, args *sqlArgs, tail string) (list []Activity, err error) {
	pool, ok := q.(*pgxpool.Pool)
	if !ok {
		return readActivities(ctx, q, u, now, args, tail)
	}
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		list, err = readActivities(ctx, tx, u, now, args, tail)
		return err
	})
	return list, err
}

func readActivities(ctx context.Context, q querier, u *User, now time.Time, args *sqlArgs, tail string) ([]Activity, error) {
	rows, err := q.Query(ctx, `
		SELECT a.id::text, a.title, CASE WHEN t.deleted_at IS NULL THEN a.task_id::text END, a.recurring_id::text,
			a.tags, a.state, r.note, a.finished_at, a.created_at
		FROM activities a
		LEFT JOIN tasks t ON t.id = a.task_id
		LEFT JOIN recurring r ON r.id = a.recurring_id
		WHERE a.user_id = $1 `+tail, args.vals...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Activity, error) {
		a := Activity{Segments: []Segment{}}
		var note *string
		err := r.Scan(&a.ID, &a.Title, &a.TaskID, &a.RecurringID, &a.Tags, &a.State, &note, &a.FinishedAt, &a.CreatedAt)
		if line, _, _ := strings.Cut(strings.TrimSpace(deref(note)), "\n"); line != "" {
			line = strings.TrimSpace(line)
			a.NotePreview = &line
		}
		return a, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}

	ids := make([]string, len(list))
	byID := make(map[string]*Activity, len(list))
	for i := range list {
		ids[i] = list[i].ID
		byID[list[i].ID] = &list[i]
	}
	rows, err = q.Query(ctx, `SELECT id::text, activity_id::text, started_at, ended_at, comment FROM segments
		WHERE user_id = $1 AND activity_id = ANY($2::text[]::uuid[]) ORDER BY started_at, ended_at`, u.ID, ids)
	if err != nil {
		return nil, err
	}
	segs, err := pgx.CollectRows(rows, scanSegment(now))
	if err != nil {
		return nil, err
	}
	for _, g := range segs {
		a := byID[g.ActivityID]
		a.Segments = append(a.Segments, g)
		a.TotalSeconds += g.Seconds
		a.SegmentsCount++
	}
	for i := range list {
		a := &list[i]
		last := a.Last()
		if last == nil {
			continue
		}
		a.LastComment = last.Comment
		if a.State == StatePaused {
			d := u.DateOf(last.end(now))
			a.PausedSince = &d
		}
	}
	return list, nil
}

func scanSegment(now time.Time) pgx.RowToFunc[Segment] {
	return func(r pgx.CollectableRow) (Segment, error) {
		var g Segment
		err := r.Scan(&g.ID, &g.ActivityID, &g.StartedAt, &g.EndedAt, &g.Comment)
		g.setSeconds(now)
		return g, err
	}
}

func userArgs(u *User) *sqlArgs { return &sqlArgs{vals: []any{u.ID}} }

func getActivity(ctx context.Context, q querier, u *User, now time.Time, id string) (*Activity, error) {
	if !IsUUID(id) {
		return nil, ErrNotFound
	}
	args := userArgs(u)
	return oneActivity(queryActivities(ctx, q, u, now, args, `AND a.id = `+args.add(id)))
}

func oneActivity(list []Activity, err error) (*Activity, error) {
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

func runningActivity(ctx context.Context, q querier, u *User, now time.Time) (*Activity, error) {
	a, err := oneActivity(queryActivities(ctx, q, u, now, userArgs(u), `AND a.state = 'running'`))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return a, err
}

// Activity возвращает занятие с отрезками.
func (s *Service) Activity(ctx context.Context, u *User, id string) (*Activity, error) {
	return getActivity(ctx, s.DB, u, s.Now(), id)
}

// Current — идущее занятие или nil.
func (s *Service) Current(ctx context.Context, u *User) (*Activity, error) {
	return runningActivity(ctx, s.DB, u, s.Now())
}

// Paused — все занятия на паузе, недавние сверху.
func (s *Service) Paused(ctx context.Context, u *User) ([]Activity, error) {
	now := s.Now()
	list, err := queryActivities(ctx, s.DB, u, now, userArgs(u), `AND a.state = 'paused' ORDER BY a.seq DESC`)
	slices.SortStableFunc(list, func(a, b Activity) int { return lastMoment(&b, now).Compare(lastMoment(&a, now)) })
	return list, err
}

func lastMoment(a *Activity, now time.Time) time.Time {
	if g := a.Last(); g != nil {
		return g.end(now)
	}
	return a.CreatedAt
}

// ActivityFilter — условия списка занятий.
type ActivityFilter struct{ State, From, To, Tag string }

// segmentIn — условие «у занятия a есть отрезок, задевающий [from, to)»; nil — граница не задана.
func segmentIn(args *sqlArgs, now time.Time, from, to *time.Time) string {
	sql := `EXISTS (SELECT 1 FROM segments s WHERE s.activity_id = a.id`
	if from != nil {
		f := args.add(*from)
		sql += ` AND (COALESCE(s.ended_at, ` + args.add(now) + `) > ` + f + ` OR s.started_at >= ` + f + `)`
	}
	if to != nil {
		sql += ` AND s.started_at < ` + args.add(*to)
	}
	return sql + `)`
}

// Activities — список занятий, новые сверху.
func (s *Service) Activities(ctx context.Context, u *User, f ActivityFilter, p Page) (*List[Activity], error) {
	now := s.Now()
	args := userArgs(u)
	tail := ``
	if f.State != "" {
		if f.State != StateRunning && f.State != StatePaused && f.State != StateFinished {
			return nil, invalid("state", "Допустимые значения: running, paused, finished")
		}
		tail += ` AND a.state = ` + args.add(f.State)
	}
	if err := validRange(f.From, f.To); err != nil {
		return nil, err
	}
	var from, to *time.Time
	if f.From != "" {
		t, _ := dayBounds(f.From, u.loc)
		from = &t
	}
	if f.To != "" {
		_, t := dayBounds(f.To, u.loc)
		to = &t
	}
	if from != nil || to != nil {
		tail += ` AND ` + segmentIn(args, now, from, to)
	}
	if f.Tag != "" {
		tail += ` AND ` + args.add(normalizeTag(f.Tag)) + ` = ANY(a.tags)`
	}
	list, err := queryActivities(ctx, s.DB, u, now, args, tail+` ORDER BY a.seq DESC`+p.sql(args))
	if err != nil {
		return nil, err
	}
	return paginate(list, p), nil
}

// ActivityStart — что запустить: ровно одно из полей-идентификаторов или название.
type ActivityStart struct {
	ActivityID  *string  `json:"activity_id"`
	TaskID      *string  `json:"task_id"`
	RecurringID *string  `json:"recurring_id"`
	Title       *string  `json:"title"`
	Tags        []string `json:"tags"`
}

// StartResult — запущенное занятие и занятие, которое из-за этого остановлено.
type StartResult struct {
	Activity *Activity `json:"activity"`
	Paused   *Activity `json:"paused"`
}

// Start начинает или продолжает занятие; текущее при этом останавливается.
func (s *Service) Start(ctx context.Context, u *User, in ActivityStart) (*StartResult, error) {
	given := 0
	for _, p := range []*string{in.ActivityID, in.TaskID, in.RecurringID, in.Title} {
		if p != nil {
			given++
		}
	}
	if given != 1 {
		return nil, &ValidationError{Message: "Нужно ровно одно из полей: activity_id, task_id, recurring_id, title"}
	}
	if in.Tags != nil && in.Title == nil {
		return nil, invalid("tags", "Теги можно передать только вместе с title")
	}

	var out StartResult
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		now := s.Now()
		cur, err := runningActivity(ctx, tx, u, now)
		if err != nil {
			return err
		}
		existing, fresh, err := s.startTarget(ctx, tx, u, now, in)
		if err != nil {
			return err
		}
		if existing != nil && existing.State == StateRunning {
			out.Activity = existing
			return clearSnooze(ctx, tx, u, existing)
		}
		if cur != nil {
			if err := stop(ctx, tx, u, cur, now, Opt[string]{}, false); err != nil {
				return err
			}
			if out.Paused, err = getActivity(ctx, tx, u, now, cur.ID); err != nil {
				return err
			}
		}
		var id string
		if existing != nil {
			id = existing.ID
			_, err = tx.Exec(ctx, `UPDATE activities SET state = 'running' WHERE user_id = $1 AND id = $2`, u.ID, id)
		} else {
			err = tx.QueryRow(ctx, `INSERT INTO activities (user_id, title, task_id, recurring_id, tags, state, created_at)
				VALUES ($1, $2, $3, $4, $5, 'running', $6) RETURNING id::text`,
				u.ID, fresh.Title, fresh.TaskID, fresh.RecurringID, fresh.Tags, now).Scan(&id)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO segments (user_id, activity_id, started_at) VALUES ($1, $2, $3)`, u.ID, id, now); err != nil {
			return err
		}
		if out.Activity, err = getActivity(ctx, tx, u, now, id); err != nil {
			return err
		}
		return clearSnooze(ctx, tx, u, out.Activity)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// clearSnooze снимает отложенное напоминание с дела или регулярного дела, которое начали.
func clearSnooze(ctx context.Context, tx pgx.Tx, u *User, a *Activity) error {
	if a.TaskID != nil {
		if _, err := tx.Exec(ctx, `UPDATE tasks SET snoozed_until = NULL WHERE user_id = $1 AND id = $2`, u.ID, *a.TaskID); err != nil {
			return err
		}
	}
	if a.RecurringID != nil {
		return clearRecurringSnooze(ctx, tx, u, *a.RecurringID)
	}
	return nil
}

// startTarget находит занятие для продолжения либо описывает новое (название, теги, связи).
func (s *Service) startTarget(ctx context.Context, tx pgx.Tx, u *User, now time.Time, in ActivityStart) (existing, fresh *Activity, err error) {
	switch {
	case in.ActivityID != nil:
		a, err := getActivity(ctx, tx, u, now, *in.ActivityID)
		if err != nil {
			return nil, nil, err
		}
		if a.State == StateFinished {
			return nil, nil, &ConflictError{"Занятие завершено: сначала отмени завершение"}
		}
		return a, nil, nil

	case in.TaskID != nil:
		t, err := s.getTask(ctx, tx, u, *in.TaskID)
		if err != nil {
			return nil, nil, err
		}
		args := userArgs(u)
		a, err := oneActivity(queryActivities(ctx, tx, u, now, args, `AND a.task_id = `+args.add(t.ID)+
			` AND a.state <> 'finished' ORDER BY a.state = 'running' DESC, a.seq DESC LIMIT 1`))
		if errors.Is(err, ErrNotFound) {
			return nil, &Activity{Title: t.Title, Tags: t.Tags, TaskID: &t.ID}, nil
		}
		return a, nil, err

	case in.RecurringID != nil:
		r, err := getActiveRecurring(ctx, tx, u, *in.RecurringID)
		if err != nil {
			return nil, nil, err
		}
		return nil, &Activity{Title: r.Title, Tags: r.Tags, RecurringID: &r.ID}, nil
	}

	title, verr := validTitle(*in.Title)
	if verr != nil {
		return nil, nil, verr
	}
	tags, verr := validTags(in.Tags)
	if verr != nil {
		return nil, nil, verr
	}
	from, to := dayBounds(u.DateOf(now), u.loc)
	args := userArgs(u)
	list, err := queryActivities(ctx, tx, u, now, args, `AND a.state <> 'finished' AND a.task_id IS NULL AND a.recurring_id IS NULL
		AND (a.created_at >= `+args.add(from)+` OR `+segmentIn(args, now, &from, &to)+`)
		ORDER BY a.state = 'running' DESC, a.seq DESC`)
	if err != nil {
		return nil, nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Title, title) {
			return &list[i], nil, nil
		}
	}
	return nil, &Activity{Title: title, Tags: tags}, nil
}

// stop закрывает идущий отрезок занятия. Занятие встаёт на паузу, а при finish
// или если оно по регулярному делу — завершается.
func stop(ctx context.Context, tx pgx.Tx, u *User, a *Activity, at time.Time, comment Opt[string], finish bool) error {
	setComment := comment.Set && !comment.Null
	if _, err := tx.Exec(ctx, `UPDATE segments SET ended_at = GREATEST($3, started_at),
		comment = CASE WHEN $4 THEN $5 ELSE comment END
		WHERE user_id = $1 AND activity_id = $2 AND ended_at IS NULL`,
		u.ID, a.ID, at, setComment, cleanComment(comment.Value)); err != nil {
		return err
	}
	if finish || a.RecurringID != nil {
		return markFinished(ctx, tx, u, a.ID, at)
	}
	_, err := tx.Exec(ctx, `UPDATE activities SET state = 'paused' WHERE user_id = $1 AND id = $2`, u.ID, a.ID)
	return err
}

func markFinished(ctx context.Context, tx pgx.Tx, u *User, id string, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE activities SET state = 'finished', finished_at = $3 WHERE user_id = $1 AND id = $2`, u.ID, id, at)
	return err
}

// StopInput — комментарий и момент остановки. CompleteTask действует только при завершении.
type StopInput struct {
	Comment      Opt[string]    `json:"comment"`
	EndedAt      Opt[time.Time] `json:"ended_at"`
	CompleteTask bool           `json:"complete_task"`
}

// stopMoment — когда остановить идущее занятие: сейчас или задним числом.
func stopMoment(a *Activity, in StopInput, now time.Time) (time.Time, error) {
	if !in.EndedAt.Set {
		return now, nil
	}
	if in.EndedAt.Null {
		return now, notNull("ended_at", in.EndedAt)
	}
	at := in.EndedAt.Value.UTC().Truncate(time.Second)
	if g := a.Last(); g != nil && !at.After(g.StartedAt) {
		return now, invalid("ended_at", "Конец должен быть позже начала отрезка")
	}
	if at.After(now) {
		at = now
	}
	return at, nil
}

// changeActivity выполняет fn над занятием в транзакции и возвращает его новое состояние.
func (s *Service) changeActivity(ctx context.Context, u *User, id string, fn func(tx pgx.Tx, a *Activity, now time.Time) error) (*Activity, error) {
	var out *Activity
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		now := s.Now()
		a, err := getActivity(ctx, tx, u, now, id)
		if err != nil {
			return err
		}
		if err := fn(tx, a, now); err != nil {
			return err
		}
		out, err = getActivity(ctx, tx, u, now, id)
		return err
	})
	return out, err
}

// Pause ставит идущее занятие на паузу; занятие по регулярному делу завершает.
func (s *Service) Pause(ctx context.Context, u *User, id string, in StopInput) (*Activity, error) {
	return s.changeActivity(ctx, u, id, func(tx pgx.Tx, a *Activity, now time.Time) error {
		if a.State != StateRunning {
			return &ConflictError{"Занятие сейчас не идёт"}
		}
		at, err := stopMoment(a, in, now)
		if err != nil {
			return err
		}
		return stop(ctx, tx, u, a, at, in.Comment, false)
	})
}

// Finish завершает идущее занятие или занятие на паузе.
func (s *Service) Finish(ctx context.Context, u *User, id string, in StopInput) (*Activity, error) {
	return s.changeActivity(ctx, u, id, func(tx pgx.Tx, a *Activity, now time.Time) error {
		switch a.State {
		case StateRunning:
			at, err := stopMoment(a, in, now)
			if err != nil {
				return err
			}
			if err := stop(ctx, tx, u, a, at, in.Comment, true); err != nil {
				return err
			}
		case StatePaused:
			if g := a.Last(); g != nil && in.Comment.Set && !in.Comment.Null {
				if _, err := tx.Exec(ctx, `UPDATE segments SET comment = $3 WHERE user_id = $1 AND id = $2`,
					u.ID, g.ID, cleanComment(in.Comment.Value)); err != nil {
					return err
				}
			}
			if err := markFinished(ctx, tx, u, a.ID, now); err != nil {
				return err
			}
		}
		if in.CompleteTask && a.TaskID != nil {
			return completeTask(ctx, tx, u, *a.TaskID, now)
		}
		return nil
	})
}

// ReopenActivity отменяет завершение: занятие снова на паузе.
func (s *Service) ReopenActivity(ctx context.Context, u *User, id string) (*Activity, error) {
	return s.changeActivity(ctx, u, id, func(tx pgx.Tx, a *Activity, _ time.Time) error {
		if a.State != StateFinished {
			return &ConflictError{"Занятие не завершено"}
		}
		_, err := tx.Exec(ctx, `UPDATE activities SET state = 'paused', finished_at = NULL WHERE user_id = $1 AND id = $2`, u.ID, a.ID)
		return err
	})
}

// ActivityPatch — изменяемые поля занятия.
type ActivityPatch struct {
	Title Opt[string]   `json:"title"`
	Tags  Opt[[]string] `json:"tags"`
}

// PatchActivity меняет название и теги.
func (s *Service) PatchActivity(ctx context.Context, u *User, id string, in ActivityPatch) (*Activity, error) {
	return s.changeActivity(ctx, u, id, func(tx pgx.Tx, a *Activity, _ time.Time) error {
		if in.Title.Set {
			title, verr := validTitle(in.Title.Value)
			if verr != nil {
				return verr
			}
			a.Title = title
		}
		if in.Tags.Set {
			if err := notNull("tags", in.Tags); err != nil {
				return err
			}
			tags, verr := validTags(in.Tags.Value)
			if verr != nil {
				return verr
			}
			a.Tags = tags
		}
		_, err := tx.Exec(ctx, `UPDATE activities SET title = $3, tags = $4 WHERE user_id = $1 AND id = $2`, u.ID, a.ID, a.Title, a.Tags)
		return err
	})
}

// DeleteActivity удаляет занятие со всеми отрезками.
func (s *Service) DeleteActivity(ctx context.Context, u *User, id string) error {
	if !IsUUID(id) {
		return ErrNotFound
	}
	return s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM activities WHERE user_id = $1 AND id = $2`, u.ID, id)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}
