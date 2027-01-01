package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// RecurringDay — регулярное дело в сводке дня.
type RecurringDay struct {
	Recurring    Recurring `json:"recurring"`
	EntriesCount int       `json:"entries_count"`
	Seconds      int       `json:"seconds"`
	Running      bool      `json:"running"`
}

// DayView — всё для экрана «Сегодня».
type DayView struct {
	Date       string         `json:"date"`
	IsToday    bool           `json:"is_today"`
	ServerTime time.Time      `json:"server_time"`
	Current    *Activity      `json:"current"`
	Paused     []Activity     `json:"paused"`
	Timed      []Task         `json:"timed"`
	Tasks      []Task         `json:"tasks"`
	Recurring  []RecurringDay `json:"recurring"`
	Counts     DayCounts      `json:"counts"`
}

// DayCounts — число строк без фильтра и с фильтром.
type DayCounts struct {
	Total int `json:"total"`
	Shown int `json:"shown"`
}

func (d *DayView) rows() int {
	return len(d.Paused) + len(d.Timed) + len(d.Tasks) + len(d.Recurring)
}

// Day собирает сводный вид дня; date — ГГГГ-ММ-ДД или today.
func (s *Service) Day(ctx context.Context, u *User, date, tag string) (*DayView, error) {
	now := s.Now()
	today := u.DateOf(now)
	if date == "today" {
		date = today
	}
	if !ValidDate(date) {
		return nil, invalid("date", "Дата должна быть в формате ГГГГ-ММ-ДД или today")
	}
	v := &DayView{Date: date, IsToday: date == today, ServerTime: now,
		Paused: []Activity{}, Timed: []Task{}, Tasks: []Task{}, Recurring: []RecurringDay{}}
	if v.IsToday {
		cur, err := s.Current(ctx, u)
		if err != nil {
			return nil, err
		}
		v.Current = cur
		paused, err := s.Paused(ctx, u)
		if err != nil {
			return nil, err
		}
		v.Paused = append(v.Paused, paused...)
	}
	tasks, err := s.dayTasks(ctx, u, date)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.Time != nil {
			v.Timed = append(v.Timed, t)
		} else {
			v.Tasks = append(v.Tasks, t)
		}
	}
	recs, err := s.RecurringOn(ctx, u, date)
	if err != nil {
		return nil, err
	}
	counts, err := s.entryCounts(ctx, u, date)
	if err != nil {
		return nil, err
	}
	from, to := dayBounds(date, u.loc)
	acts, err := s.activitiesBetween(ctx, u, now, from, to)
	if err != nil {
		return nil, err
	}
	seconds := map[string]int{}
	for i := range acts {
		if id := acts[i].RecurringID; id != nil {
			seconds[*id] += acts[i].secondsIn(from, to, now)
		}
	}
	for _, r := range recs {
		v.Recurring = append(v.Recurring, RecurringDay{
			Recurring: r, EntriesCount: counts[r.ID], Seconds: seconds[r.ID],
			Running: v.Current != nil && deref(v.Current.RecurringID) == r.ID,
		})
	}

	v.Counts.Total = v.rows()
	if tag = normalizeTag(tag); tag != "" {
		v.Paused = slices.DeleteFunc(v.Paused, func(a Activity) bool { return !slices.Contains(a.Tags, tag) })
		noTag := func(t Task) bool { return !slices.Contains(t.Tags, tag) }
		v.Timed = slices.DeleteFunc(v.Timed, noTag)
		v.Tasks = slices.DeleteFunc(v.Tasks, noTag)
		v.Recurring = slices.DeleteFunc(v.Recurring, func(r RecurringDay) bool { return !slices.Contains(r.Recurring.Tags, tag) })
	}
	v.Counts.Shown = v.rows()
	return v, nil
}

// entryCounts — число подходов за день по регулярным делам.
func (s *Service) entryCounts(ctx context.Context, u *User, date string) (map[string]int, error) {
	args := entryArgs(u)
	list, err := queryEntries(ctx, s.DB, u, args, `WHERE x.date = `+args.add(date))
	out := map[string]int{}
	for _, e := range list {
		out[e.RecurringID]++
	}
	return out, err
}

// activitiesBetween — занятия с отрезками внутри [from, to) по времени первого такого отрезка.
func (s *Service) activitiesBetween(ctx context.Context, u *User, now, from, to time.Time) ([]Activity, error) {
	args := userArgs(u)
	list, err := queryActivities(ctx, s.DB, u, now, args, `AND `+segmentIn(args, now, &from, &to))
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Segments = slices.DeleteFunc(list[i].Segments, func(g Segment) bool {
			return !g.StartedAt.Before(to) || !g.end(now).After(from) && g.StartedAt.Before(from)
		})
	}
	slices.SortStableFunc(list, func(a, b Activity) int { return a.Segments[0].StartedAt.Compare(b.Segments[0].StartedAt) })
	return list, nil
}

// TagTime — время по тегу; nil — занятия без тегов.
type TagTime struct {
	Tag     *string `json:"tag"`
	Seconds int     `json:"seconds"`
}

// tagTimes складывает время по тегам: большее сверху, «без тега» — в конце.
func tagTimes(acts []Activity, from, to, now time.Time) []TagTime {
	sums := map[string]int{}
	for i := range acts {
		sec := acts[i].secondsIn(from, to, now)
		if len(acts[i].Tags) == 0 {
			sums[""] += sec
		}
		for _, t := range acts[i].Tags {
			sums[t] += sec
		}
	}
	out := make([]TagTime, 0, len(sums))
	for t, sec := range sums {
		tt := TagTime{Seconds: sec}
		if t != "" {
			tt.Tag = &t
		}
		out = append(out, tt)
	}
	slices.SortFunc(out, func(a, b TagTime) int {
		if (a.Tag == nil) != (b.Tag == nil) {
			if a.Tag == nil {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(deref(a.Tag), deref(b.Tag)))
	})
	return out
}

// JournalDay — журнал за день.
type JournalDay struct {
	Date         string     `json:"date"`
	TotalSeconds int        `json:"total_seconds"`
	ByTag        []TagTime  `json:"by_tag"`
	Activities   []Activity `json:"activities"`
}

// JournalDay собирает журнал дня. tag == nil — без фильтра, пустая строка — занятия без тегов.
func (s *Service) JournalDay(ctx context.Context, u *User, date string, tag *string) (*JournalDay, error) {
	if !ValidDate(date) {
		return nil, invalid("date", "Нужна дата в формате ГГГГ-ММ-ДД")
	}
	now := s.Now()
	from, to := dayBounds(date, u.loc)
	acts, err := s.activitiesBetween(ctx, u, now, from, to)
	if err != nil {
		return nil, err
	}
	out := &JournalDay{Date: date, ByTag: tagTimes(acts, from, to, now), Activities: []Activity{}}
	for _, a := range acts {
		if tag != nil {
			name := normalizeTag(*tag)
			if name == "" && len(a.Tags) > 0 || name != "" && !slices.Contains(a.Tags, name) {
				continue
			}
		}
		a.TotalSeconds = a.secondsIn(from, to, now)
		out.TotalSeconds += a.TotalSeconds
		out.Activities = append(out.Activities, a)
	}
	return out, nil
}

// JournalWeek — журнал за неделю.
type JournalWeek struct {
	From         string       `json:"from"`
	To           string       `json:"to"`
	TotalSeconds int          `json:"total_seconds"`
	Days         []DaySeconds `json:"days"`
	ByTag        []TagTime    `json:"by_tag"`
}

// DaySeconds — время за один день недели.
type DaySeconds struct {
	Date    string `json:"date"`
	Seconds int    `json:"seconds"`
}

// JournalWeek собирает журнал недели (пн–вс), в которую попадает дата.
func (s *Service) JournalWeek(ctx context.Context, u *User, date string) (*JournalWeek, error) {
	if !ValidDate(date) {
		return nil, invalid("date", "Нужна дата в формате ГГГГ-ММ-ДД")
	}
	now := s.Now()
	monday := AddDays(date, 1-Weekday(date))
	out := &JournalWeek{From: monday, To: AddDays(monday, 6)}
	from, _ := dayBounds(out.From, u.loc)
	_, to := dayBounds(out.To, u.loc)
	acts, err := s.activitiesBetween(ctx, u, now, from, to)
	if err != nil {
		return nil, err
	}
	for i := range 7 {
		d := DaySeconds{Date: AddDays(monday, i)}
		dayFrom, dayTo := dayBounds(d.Date, u.loc)
		for j := range acts {
			d.Seconds += acts[j].secondsIn(dayFrom, dayTo, now)
		}
		out.TotalSeconds += d.Seconds
		out.Days = append(out.Days, d)
	}
	out.ByTag = tagTimes(acts, from, to, now)
	return out, nil
}

// TagStat — тег и сколько дел и занятий с ним.
type TagStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Tags — теги пользователя по убыванию частоты; prefix — начало имени.
func (s *Service) Tags(ctx context.Context, u *User, prefix string) ([]TagStat, error) {
	rows, err := s.DB.Query(ctx, `SELECT tag, count(*) FROM (
			SELECT unnest(tags) AS tag FROM tasks WHERE user_id = $1 AND deleted_at IS NULL
			UNION ALL SELECT unnest(tags) FROM recurring WHERE user_id = $1 AND deleted_at IS NULL
			UNION ALL SELECT unnest(tags) FROM activities WHERE user_id = $1
		) x WHERE tag LIKE $2 GROUP BY tag ORDER BY count(*) DESC, tag`, u.ID, likePattern(normalizeTag(prefix), true))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[TagStat])
}

// SuggestionItem — вариант для экрана «Начать занятие».
type SuggestionItem struct {
	Kind           string   `json:"kind"`
	ID             *string  `json:"id,omitempty"`
	Title          string   `json:"title"`
	Tags           []string `json:"tags"`
	Time           *string  `json:"time"`
	TotalSeconds   *int     `json:"total_seconds"`
	LastComment    *string  `json:"last_comment"`
	PausedSince    *string  `json:"paused_since"`
	LastUsed       *string  `json:"last_used"`
	TypicalSeconds *int     `json:"typical_seconds"`
}

// Suggestions — варианты по группам.
type Suggestions struct {
	Paused  []SuggestionItem `json:"paused"`
	Today   []SuggestionItem `json:"today"`
	Backlog []SuggestionItem `json:"backlog"`
	History []SuggestionItem `json:"history"`
}

// historyLimit — сколько последних подходящих занятий просматривать для вариантов из истории.
const historyLimit = 500

// Suggest — варианты для старта занятия; q — подстрока названия.
func (s *Service) Suggest(ctx context.Context, u *User, q string) (*Suggestions, error) {
	q = strings.ToLower(strings.TrimSpace(q))
	out := &Suggestions{Paused: []SuggestionItem{}, Today: []SuggestionItem{}, Backlog: []SuggestionItem{}, History: []SuggestionItem{}}
	add := func(list *[]SuggestionItem, it SuggestionItem) {
		if strings.Contains(strings.ToLower(it.Title), q) {
			*list = append(*list, it)
		}
	}

	paused, err := s.Paused(ctx, u)
	if err != nil {
		return nil, err
	}
	for _, a := range paused {
		add(&out.Paused, SuggestionItem{Kind: "activity", ID: &a.ID, Title: a.Title, Tags: a.Tags,
			TotalSeconds: &a.TotalSeconds, LastComment: a.LastComment, PausedSince: a.PausedSince})
	}

	today := u.DateOf(s.Now())
	tasks, err := s.dayTasks(ctx, u, today)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.Status == "open" && t.ActivityState == nil {
			add(&out.Today, SuggestionItem{Kind: "task", ID: &t.ID, Title: t.Title, Tags: t.Tags, Time: t.Time})
		}
	}
	recs, err := s.RecurringOn(ctx, u, today)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		add(&out.Today, SuggestionItem{Kind: "recurring", ID: &r.ID, Title: r.Title, Tags: r.Tags, Time: r.Time})
	}

	backlog, err := queryTasks(ctx, s.DB, u, s.taskArgs(u),
		`AND t.deleted_at IS NULL AND t.status = 'open' AND t.date IS NULL ORDER BY t.seq DESC`)
	if err != nil {
		return nil, err
	}
	for _, t := range backlog {
		add(&out.Backlog, SuggestionItem{Kind: "task", ID: &t.ID, Title: t.Title, Tags: t.Tags})
	}

	if q != "" {
		if out.History, err = s.history(ctx, u, q); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// history — завершённые самостоятельные занятия, по одному варианту на название.
// Сравнение через правила ICU, чтобы регистр кириллицы не зависел от локали базы.
func (s *Service) history(ctx context.Context, u *User, q string) ([]SuggestionItem, error) {
	now := s.Now()
	args := userArgs(u)
	acts, err := queryActivities(ctx, s.DB, u, now, args, `AND a.state = 'finished' AND a.task_id IS NULL AND a.recurring_id IS NULL
		AND lower(a.title COLLATE "und-x-icu") LIKE `+args.add(likePattern(q, false))+` ORDER BY a.seq DESC LIMIT `+args.add(historyLimit))
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(acts, func(a, b Activity) int { return lastMoment(&b, now).Compare(lastMoment(&a, now)) })

	type group struct{ item, count, seconds int }
	out := []SuggestionItem{}
	groups := map[string]*group{}
	for i := range acts {
		a := &acts[i]
		key := strings.ToLower(a.Title)
		g := groups[key]
		if g == nil {
			g = &group{item: len(out)}
			groups[key] = g
			it := SuggestionItem{Kind: "history", Title: a.Title, Tags: a.Tags}
			if last := a.Last(); last != nil {
				d := u.DateOf(last.end(now))
				it.LastUsed = &d
			}
			out = append(out, it)
		}
		if a.SegmentsCount > 0 {
			g.count++
			g.seconds += a.TotalSeconds
			avg := g.seconds / g.count
			out[g.item].TypicalSeconds = &avg
		}
	}
	return out, nil
}

// EveningReport — данные вечернего итога.
type EveningReport struct {
	Done    int // выполнено дел за день
	Entries int // подходов регулярных дел
	ByTag   []TagTime
	Total   int    // всего секунд за день
	Moving  []Task // открытые дела дня, которые переезжают на завтра
	Paused  []Activity
}

// Evening собирает вечерний итог за дату.
func (s *Service) Evening(ctx context.Context, u *User, date string) (*EveningReport, error) {
	out := &EveningReport{}
	from, to := dayBounds(date, u.loc)
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM tasks WHERE user_id = $1 AND deleted_at IS NULL
		AND status = 'done' AND completed_at >= $2 AND completed_at < $3`, u.ID, from, to).Scan(&out.Done); err != nil {
		return nil, err
	}
	counts, err := s.entryCounts(ctx, u, date)
	if err != nil {
		return nil, err
	}
	for _, n := range counts {
		out.Entries += n
	}
	j, err := s.JournalDay(ctx, u, date, nil)
	if err != nil {
		return nil, err
	}
	out.ByTag, out.Total = j.ByTag, j.TotalSeconds
	// Если итог уходит после полуночи, дела этого дня уже перенесены на сегодня.
	tasks, err := s.dayTasks(ctx, u, u.DateOf(s.Now()))
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.Status == "open" && deref(t.OriginDate) <= date {
			out.Moving = append(out.Moving, t)
		}
	}
	out.Paused, err = s.Paused(ctx, u)
	return out, err
}

// ClaimNotification занимает ключ уведомления; false — оно уже отправлялось.
func (s *Service) ClaimNotification(ctx context.Context, u *User, key string) (bool, error) {
	tag, err := s.DB.Exec(ctx, `INSERT INTO notifications (user_id, key, sent_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		u.ID, key, s.Now())
	return tag.RowsAffected() == 1, err
}

// NotificationSent сообщает, занят ли ключ.
func (s *Service) NotificationSent(ctx context.Context, u *User, key string) (bool, error) {
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notifications WHERE user_id = $1 AND key = $2)`, u.ID, key).Scan(&ok)
	return ok, err
}

// ReleaseNotification освобождает ключ, чтобы повторить отправку.
func (s *Service) ReleaseNotification(ctx context.Context, u *User, key string) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM notifications WHERE user_id = $1 AND key = $2`, u.ID, key)
	return err
}

// PurgeNotifications удаляет записи старше age.
func (s *Service) PurgeNotifications(ctx context.Context, age time.Duration) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM notifications WHERE sent_at < $1`, s.Now().Add(-age))
	return err
}
