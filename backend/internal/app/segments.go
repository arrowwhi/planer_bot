package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/planer_bot/backend/internal/quick"
	"github.com/arrowwhi/planer_bot/backend/internal/timeline"
)

// SegmentConflict — задетый отрезок и занятие, которому он принадлежит.
type SegmentConflict struct {
	Segment       Segment `json:"segment"`
	ActivityID    string  `json:"activity_id"`
	ActivityTitle string  `json:"activity_title"`
}

// SegmentChange — занятие после правки и отрезки, укороченные из-за пересечения.
type SegmentChange struct {
	Activity *Activity         `json:"activity"`
	Trimmed  []SegmentConflict `json:"trimmed"`
}

// SegmentCreate — новый отрезок задним числом.
type SegmentCreate struct {
	StartedAt Opt[time.Time] `json:"started_at"`
	EndedAt   Opt[time.Time] `json:"ended_at"`
	Comment   Opt[string]    `json:"comment"`
}

// SegmentPatch — новые границы или комментарий отрезка.
type SegmentPatch = SegmentCreate

// checkBounds проверяет границы; end == nil — отрезок идёт.
func checkBounds(start time.Time, end *time.Time, now time.Time) error {
	switch {
	case !quick.ValidYear(start.UTC().Year()):
		return invalid("started_at", "Слишком давняя дата")
	case start.After(now):
		return invalid("started_at", "Начало не может быть в будущем")
	case end != nil && end.After(now):
		return invalid("ended_at", "Конец не может быть в будущем")
	case end != nil && !start.Before(*end):
		return invalid("ended_at", "Конец должен быть позже начала")
	}
	return nil
}

// AddSegment добавляет занятию отрезок задним числом.
func (s *Service) AddSegment(ctx context.Context, u *User, activityID string, in SegmentCreate, trim bool) (*SegmentChange, error) {
	out := &SegmentChange{Trimmed: []SegmentConflict{}}
	var err error
	out.Activity, err = s.changeActivity(ctx, u, activityID, func(tx pgx.Tx, a *Activity, now time.Time) error {
		for _, f := range []struct {
			name string
			v    Opt[time.Time]
		}{{"started_at", in.StartedAt}, {"ended_at", in.EndedAt}} {
			if !f.v.Set || f.v.Null {
				return invalid(f.name, "Обязательное поле")
			}
		}
		start := in.StartedAt.Value.UTC().Truncate(time.Second)
		end := in.EndedAt.Value.UTC().Truncate(time.Second)
		if err := checkBounds(start, &end, now); err != nil {
			return err
		}
		trimmed, err := makeRoom(ctx, tx, u, now, start, &end, "", trim)
		if err != nil {
			return err
		}
		out.Trimmed = append(out.Trimmed, trimmed...)
		_, err = tx.Exec(ctx, `INSERT INTO segments (user_id, activity_id, started_at, ended_at, comment) VALUES ($1, $2, $3, $4, $5)`,
			u.ID, a.ID, start, end, cleanComment(in.Comment.Value))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PatchSegment меняет границы или комментарий. Конец у идущего отрезка останавливает таймер.
func (s *Service) PatchSegment(ctx context.Context, u *User, id string, in SegmentPatch, trim bool) (*SegmentChange, error) {
	out := &SegmentChange{Trimmed: []SegmentConflict{}}
	err := s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		now := s.Now()
		g, err := getSegment(ctx, tx, u, now, id)
		if err != nil {
			return err
		}
		if err := errors.Join(notNull("started_at", in.StartedAt), notNull("ended_at", in.EndedAt)); err != nil {
			return err
		}
		start, end := g.StartedAt, g.EndedAt
		if in.StartedAt.Set {
			start = in.StartedAt.Value.UTC().Truncate(time.Second)
		}
		if in.EndedAt.Set {
			e := in.EndedAt.Value.UTC().Truncate(time.Second)
			end = &e
		}
		if in.StartedAt.Set || in.EndedAt.Set {
			if err := checkBounds(start, end, now); err != nil {
				return err
			}
			trimmed, err := makeRoom(ctx, tx, u, now, start, end, g.ID, trim)
			if err != nil {
				return err
			}
			out.Trimmed = append(out.Trimmed, trimmed...)
		}
		comment := g.Comment
		if in.Comment.Set {
			comment = cleanComment(in.Comment.Value)
		}
		if _, err := tx.Exec(ctx, `UPDATE segments SET started_at = $3, ended_at = $4, comment = $5 WHERE user_id = $1 AND id = $2`,
			u.ID, g.ID, start, end, comment); err != nil {
			return err
		}
		if g.EndedAt == nil && end != nil {
			a, err := getActivity(ctx, tx, u, now, g.ActivityID)
			if err != nil {
				return err
			}
			if err := stop(ctx, tx, u, a, *end, Opt[string]{}, false); err != nil {
				return err
			}
		}
		out.Activity, err = getActivity(ctx, tx, u, now, g.ActivityID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteSegment удаляет законченный отрезок; занятие без отрезков остаётся.
func (s *Service) DeleteSegment(ctx context.Context, u *User, id string) error {
	return s.tx(ctx, u.ID, func(tx pgx.Tx) error {
		g, err := getSegment(ctx, tx, u, s.Now(), id)
		if err != nil {
			return err
		}
		if g.EndedAt == nil {
			return &ConflictError{"Отрезок идёт: сначала останови таймер"}
		}
		_, err = tx.Exec(ctx, `DELETE FROM segments WHERE user_id = $1 AND id = $2`, u.ID, g.ID)
		return err
	})
}

func getSegment(ctx context.Context, q querier, u *User, now time.Time, id string) (*Segment, error) {
	if !IsUUID(id) {
		return nil, ErrNotFound
	}
	rows, err := q.Query(ctx, `SELECT id::text, activity_id::text, started_at, ended_at, comment FROM segments
		WHERE user_id = $1 AND id = $2`, u.ID, id)
	if err != nil {
		return nil, err
	}
	g, err := pgx.CollectExactlyOneRow(rows, scanSegment(now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &g, err
}

// makeRoom освобождает интервал [start, end) от чужих отрезков пользователя, кроме except.
// Без trim при пересечении возвращает OverlapError, с trim — укорачивает задетые отрезки.
func makeRoom(ctx context.Context, tx pgx.Tx, u *User, now, start time.Time, end *time.Time, except string, trim bool) ([]SegmentConflict, error) {
	rows, err := tx.Query(ctx, `SELECT s.id::text, s.activity_id::text, s.started_at, s.ended_at, s.comment, a.title
		FROM segments s JOIN activities a ON a.id = s.activity_id
		WHERE s.user_id = $1 AND s.id::text <> $2 AND (s.ended_at IS NULL OR s.ended_at > $3)
			AND ($4::timestamptz IS NULL OR s.started_at < $4) ORDER BY s.started_at`, u.ID, except, start, end)
	if err != nil {
		return nil, err
	}
	hit, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SegmentConflict, error) {
		var c SegmentConflict
		g := &c.Segment
		err := r.Scan(&g.ID, &g.ActivityID, &g.StartedAt, &g.EndedAt, &g.Comment, &c.ActivityTitle)
		g.setSeconds(now)
		c.ActivityID = g.ActivityID
		return c, err
	})
	if err != nil || len(hit) == 0 {
		return nil, err
	}
	if !trim {
		return nil, &OverlapError{Conflicts: hit}
	}

	byID := map[string]SegmentConflict{}
	segs := make([]timeline.Seg, len(hit))
	for i, c := range hit {
		byID[c.Segment.ID] = c
		segs[i] = timeline.Seg{ID: c.Segment.ID, Start: c.Segment.StartedAt, End: c.Segment.EndedAt}
	}
	var out []SegmentConflict
	for _, ch := range timeline.Plan(segs, start, end) {
		c := byID[ch.Seg.ID]
		if ch.Kind == timeline.Delete {
			if _, err := tx.Exec(ctx, `DELETE FROM segments WHERE id = $1`, c.Segment.ID); err != nil {
				return nil, err
			}
			at := c.Segment.StartedAt
			c.Segment.EndedAt, c.Segment.Seconds = &at, 0
			out = append(out, c)
			continue
		}
		c.Segment.StartedAt, c.Segment.EndedAt = ch.Start, ch.End
		c.Segment.setSeconds(now)
		if _, err := tx.Exec(ctx, `UPDATE segments SET started_at = $2, ended_at = $3 WHERE id = $1`,
			c.Segment.ID, ch.Start, ch.End); err != nil {
			return nil, err
		}
		out = append(out, c)
		if ch.Kind == timeline.Split {
			// Комментарий остаётся у обеих частей, чтобы не потеряться из last_comment.
			tail := c
			tail.Segment.StartedAt, tail.Segment.EndedAt = ch.TailStart, ch.TailEnd
			tail.Segment.setSeconds(now)
			if err := tx.QueryRow(ctx, `INSERT INTO segments (user_id, activity_id, started_at, ended_at, comment)
				VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
				u.ID, tail.ActivityID, ch.TailStart, ch.TailEnd, tail.Segment.Comment).Scan(&tail.Segment.ID); err != nil {
				return nil, err
			}
			out = append(out, tail)
		}
	}
	return out, nil
}
