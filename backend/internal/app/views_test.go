package app

import (
	"testing"
	"time"
)

func TestKeepSegmentsDropsEmptyActivities(t *testing.T) {
	from := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	seg := func(h int) Segment {
		start := from.Add(time.Duration(h) * time.Hour)
		end := start.Add(time.Hour)
		return Segment{StartedAt: start, EndedAt: &end}
	}
	list := []Activity{
		{ID: "без отрезков"},
		{ID: "поздний", Segments: []Segment{seg(-5), seg(10)}},
		{ID: "другой день", Segments: []Segment{seg(-5), seg(30)}},
		{ID: "ранний", Segments: []Segment{seg(8)}},
	}
	got := keepSegments(list, from, to, to)
	if len(got) != 2 || got[0].ID != "ранний" || got[1].ID != "поздний" || len(got[1].Segments) != 1 {
		t.Errorf("%+v", got)
	}
}
