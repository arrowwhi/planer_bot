package quick

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

var thursday = time.Date(2026, 12, 31, 13, 20, 0, 0, time.UTC)

func str(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

func TestParseDates(t *testing.T) {
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		when  string
		today time.Time
		want  string
	}{
		{"сегодня", thursday, "2026-12-31"},
		{"завтра", thursday, "2027-01-01"},
		{"Послезавтра", thursday, "2027-01-02"},
		{"пт", thursday, "2027-01-01"},
		{"сб", thursday, "2027-01-02"},
		{"вс", thursday, "2027-01-03"},
		{"пн", thursday, "2027-01-04"},
		{"вт", thursday, "2027-01-05"},
		{"ср", thursday, "2027-01-06"},
		{"чт", thursday, "2027-01-07"}, // сегодняшний день недели — через неделю
		{"31.12", thursday, "2026-12-31"},
		{"30.12", thursday, "2027-12-30"}, // уже прошло — следующий год
		{"12.01", thursday, "2027-01-12"},
		{"5.3", day(2026, 2, 1), "2026-03-05"},
		{"05.03.2030", thursday, "2030-03-05"},
		{"29.02", day(2026, 3, 1), "2028-02-29"},
		{"29.02", day(2028, 2, 1), "2028-02-29"},
	}
	for _, c := range cases {
		r := Parse("Дело; "+c.when, c.today, false)
		if !r.OK || str(r.Date) != c.want || r.Time != nil || r.Backlog {
			t.Errorf("%s: получили %+v (%s), ждали %s", c.when, r, str(r.Date), c.want)
		}
	}
}

func TestParseTimeAndDuration(t *testing.T) {
	cases := []struct {
		when, date, time string
		duration         int
	}{
		{"15:00", "2026-12-31", "15:00", 0},
		{"завтра 9:05", "2027-01-01", "09:05", 0},
		{"завтра 15:00 30м", "2027-01-01", "15:00", 30},
		{"завтра 15:00 1ч", "2027-01-01", "15:00", 60},
		{"12.01 18:30 1ч30м", "2027-01-12", "18:30", 90},
		{"12.01 18:30 1ч 30м", "2027-01-12", "18:30", 90},
	}
	for _, c := range cases {
		r := Parse("Дело; "+c.when, thursday, false)
		got := 0
		if r.DurationMinutes != nil {
			got = *r.DurationMinutes
		}
		if !r.OK || str(r.Date) != c.date || str(r.Time) != c.time || got != c.duration {
			t.Errorf("%s: %s %s %d, ошибка %+v", c.when, str(r.Date), str(r.Time), got, r.Error)
		}
	}
}

func TestParsePartsAndTags(t *testing.T) {
	cases := []struct {
		text    string
		backlog bool
		date    string
		tags    []string
		inBack  bool
	}{
		{"Дело", false, "2026-12-31", []string{}, false},
		{"Дело", true, "-", []string{}, true},
		{"Дело; потом", false, "-", []string{}, true},
		{"Дело; потом; дом", false, "-", []string{"дом"}, true},
		{"Дело; завтра", true, "2027-01-01", []string{}, false},
		{"Дело; Дом #Работа дом", false, "2026-12-31", []string{"дом", "работа"}, false},
		{"Дело; дом", true, "-", []string{"дом"}, true},
		{"Дело;; дом", false, "2026-12-31", []string{"дом"}, false},
		{"Дело;", false, "2026-12-31", []string{}, false},
		{"Дело; пт; дом", false, "2027-01-01", []string{"дом"}, false},
	}
	for _, c := range cases {
		r := Parse(c.text, thursday, c.backlog)
		if !r.OK || r.Title != "Дело" || str(r.Date) != c.date || r.Backlog != c.inBack || !reflect.DeepEqual(r.Tags, c.tags) {
			t.Errorf("%q: %+v", c.text, r)
		}
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct{ text, code, fragment, message string }{
		{"", ErrEmptyTitle, "", ""},
		{" ; завтра", ErrEmptyTitle, "", ""},
		{"Созвон; завтра в три", ErrBadDate, "завтра в три", "Не понял дату «завтра в три»"},
		{"Дело; 32.01", ErrBadDate, "32.01", ""},
		{"Дело; 29.02.2027", ErrBadDate, "29.02.2027", ""},
		{"Дело; 01.01.0000", ErrBadDate, "01.01.0000", ""},
		{"Дело; 31.12.9999", ErrBadDate, "31.12.9999", ""},
		{"Дело; чего-то; дом", ErrBadDate, "чего-то", ""},
		{"Дело; потом 15:00", ErrBadDate, "потом 15:00", ""},
		{"Дело; 25:00", ErrBadTime, "25:00", ""},
		{"Дело; завтра 15:60", ErrBadTime, "15:60", ""},
		{"Дело; завтра 15", ErrBadTime, "15", ""},
		{"Дело; завтра 1ч", ErrBadDuration, "1ч", ""},
		{"Дело; 1ч; дом", ErrBadDuration, "1ч", ""},
		{"Дело; завтра 15:00 долго", ErrBadDuration, "долго", ""},
		{"Дело; завтра 15:00 0м", ErrBadDuration, "0м", ""},
		{"Дело; завтра; дом; лишнее", ErrTooManyParts, "", ""},
	}
	for _, c := range cases {
		r := Parse(c.text, thursday, false)
		if r.OK || r.Error == nil || r.Error.Code != c.code || r.Error.Fragment != c.fragment {
			t.Errorf("%q: %+v %+v", c.text, r, r.Error)
			continue
		}
		if c.message != "" && r.Error.Message != c.message {
			t.Errorf("%q: сообщение %q", c.text, r.Error.Message)
		}
	}
}

func TestSummary(t *testing.T) {
	cases := map[string]string{
		"Созвон; завтра 15:00 1ч; работа": "завтра, пт 1 января · 15:00–16:00 · #работа",
		"Дело":                 "сегодня, чт 31 декабря",
		"Дело; потом; дом быт": "в копилку · #дом #быт",
		"Дело; 12.01 18:30":    "вт 12 января · 18:30",
		"Дело; 23:30 1ч":       "сегодня, чт 31 декабря · 23:30–00:30",
		"Дело; 30.12":          "чт 30 декабря 2027",
	}
	for text, want := range cases {
		if got := Parse(text, thursday, false).Summary; got != want {
			t.Errorf("%q: %q, ждали %q", text, got, want)
		}
	}
}

func TestResultJSON(t *testing.T) {
	b, _ := json.Marshal(Parse("Дело; 25:00", thursday, false))
	want := `{"error":{"code":"bad_time","message":"Не понял время «25:00»","fragment":"25:00"},"ok":false}`
	if string(b) != want {
		t.Errorf("получили %s", b)
	}
	b, _ = json.Marshal(Parse("Дело; потом", thursday, false))
	want = `{"backlog":true,"date":null,"duration_minutes":null,"error":null,"ok":true,"summary":"в копилку","tags":[],"time":null,"title":"Дело"}`
	if string(b) != want {
		t.Errorf("получили %s", b)
	}
}
