// Package timeline считает, как укоротить отрезки, задетые новым интервалом.
// Логика чистая: без базы и без часов.
package timeline

import "time"

// Seg — отрезок на оси времени. End == nil означает, что отрезок идёт.
type Seg struct {
	ID    string
	Start time.Time
	End   *time.Time
}

// Kind — что происходит с задетым отрезком.
type Kind int

const (
	// TrimEnd — конец отрезка сдвигается к началу нового интервала.
	TrimEnd Kind = iota
	// TrimStart — начало отрезка сдвигается к концу нового интервала.
	TrimStart
	// Delete — отрезок целиком накрыт новым интервалом.
	Delete
	// Split — новый интервал лежит внутри отрезка: остаются части до и после.
	Split
)

// Change — изменение одного задетого отрезка.
type Change struct {
	Seg  Seg
	Kind Kind
	// Start, End — новые границы отрезка (для Delete не используются).
	Start time.Time
	End   *time.Time
	// TailStart, TailEnd — вторая часть при Split.
	TailStart time.Time
	TailEnd   *time.Time
}

// Overlaps сообщает, пересекается ли отрезок с интервалом [start, end); end == nil — интервал открыт.
func Overlaps(s Seg, start time.Time, end *time.Time) bool {
	startsBeforeEnd := end == nil || s.Start.Before(*end)
	endsAfterStart := s.End == nil || s.End.After(start)
	return startsBeforeEnd && endsAfterStart
}

// Plan возвращает изменения для всех отрезков, пересекающихся с интервалом [start, end).
// Порядок результата совпадает с порядком входа.
func Plan(existing []Seg, start time.Time, end *time.Time) []Change {
	var out []Change
	for _, s := range existing {
		if !Overlaps(s, start, end) {
			continue
		}
		before := s.Start.Before(start)                                  // есть часть до интервала
		after := end != nil && (s.End == nil || s.End.After(*end))       // есть часть после интервала
		c := Change{Seg: s}
		switch {
		case before && after:
			st := start
			c.Kind, c.Start, c.End = Split, s.Start, &st
			c.TailStart, c.TailEnd = *end, s.End
		case before:
			st := start
			c.Kind, c.Start, c.End = TrimEnd, s.Start, &st
		case after:
			c.Kind, c.Start, c.End = TrimStart, *end, s.End
		default:
			c.Kind = Delete
		}
		out = append(out, c)
	}
	return out
}
