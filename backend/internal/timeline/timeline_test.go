package timeline

import (
	"testing"
	"time"
)

func at(h int) time.Time { return time.Date(2026, 12, 31, h, 0, 0, 0, time.UTC) }

func ptr(t time.Time) *time.Time { return &t }

func same(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func TestPlan(t *testing.T) {
	cases := []struct {
		name string
		seg  Seg
		end  *time.Time // новый интервал — с 10 до end
		want *Change
	}{
		{"начался раньше — сдвигаем конец", Seg{Start: at(9), End: ptr(at(11))}, ptr(at(12)), &Change{Kind: TrimEnd, Start: at(9), End: ptr(at(10))}},
		{"закончился позже — сдвигаем начало", Seg{Start: at(11), End: ptr(at(13))}, ptr(at(12)), &Change{Kind: TrimStart, Start: at(12), End: ptr(at(13))}},
		{"накрыт целиком", Seg{Start: at(10), End: ptr(at(12))}, ptr(at(12)), &Change{Kind: Delete}},
		{"интервал внутри", Seg{Start: at(9), End: ptr(at(13))}, ptr(at(12)), &Change{Kind: Split, Start: at(9), End: ptr(at(10)), TailStart: at(12), TailEnd: ptr(at(13))}},
		{"интервал внутри идущего", Seg{Start: at(9)}, ptr(at(12)), &Change{Kind: Split, Start: at(9), End: ptr(at(10)), TailStart: at(12)}},
		{"идущий начался внутри", Seg{Start: at(11)}, ptr(at(12)), &Change{Kind: TrimStart, Start: at(12)}},
		{"открытый интервал режет конец", Seg{Start: at(9), End: ptr(at(11))}, nil, &Change{Kind: TrimEnd, Start: at(9), End: ptr(at(10))}},
		{"открытый интервал накрывает", Seg{Start: at(11), End: ptr(at(12))}, nil, &Change{Kind: Delete}},
		{"стык слева", Seg{Start: at(8), End: ptr(at(10))}, ptr(at(12)), nil},
		{"стык справа", Seg{Start: at(12), End: ptr(at(13))}, ptr(at(12)), nil},
		{"идущий на стыке", Seg{Start: at(12)}, ptr(at(12)), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Plan([]Seg{c.seg}, at(10), c.end)
			if c.want == nil {
				if len(got) != 0 {
					t.Fatalf("не ждали изменений: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("изменений %d", len(got))
			}
			g := got[0]
			if g.Kind != c.want.Kind || !g.Start.Equal(c.want.Start) || !same(g.End, c.want.End) ||
				!g.TailStart.Equal(c.want.TailStart) || !same(g.TailEnd, c.want.TailEnd) {
				t.Errorf("получили %+v, ждали %+v", g, *c.want)
			}
		})
	}
}
