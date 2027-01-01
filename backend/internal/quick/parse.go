// Package quick разбирает быструю строку «Название; дата и время; теги».
package quick

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DateLayout — формат календарной даты в API.
const DateLayout = "2006-01-02"

// Допустимые годы. Верхняя граница на год меньше 9999, чтобы соседние дни и конец недели
// оставались датами из четырёх цифр года.
const (
	minYear = 1970
	maxYear = 9998
)

// ValidYear сообщает, принимает ли сервис даты этого года.
func ValidYear(y int) bool { return y >= minYear && y <= maxYear }

// Коды ошибок разбора из контракта.
const (
	ErrEmptyTitle   = "empty_title"
	ErrBadDate      = "bad_date"
	ErrBadTime      = "bad_time"
	ErrBadDuration  = "bad_duration"
	ErrTooManyParts = "too_many_parts"
)

// Error — ошибка разбора.
type Error struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Fragment string `json:"fragment,omitempty"`
}

// Result — результат разбора строки.
type Result struct {
	OK              bool
	Title           string
	Date            *string
	Time            *string
	DurationMinutes *int
	Tags            []string
	Backlog         bool
	Summary         string
	Error           *Error
}

// MarshalJSON отдаёт разбор в форме ParseResult: при ошибке — только ok и error.
func (r Result) MarshalJSON() ([]byte, error) {
	if !r.OK {
		return json.Marshal(map[string]any{"ok": false, "error": r.Error})
	}
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	return json.Marshal(map[string]any{
		"ok": true, "title": r.Title, "date": r.Date, "time": r.Time,
		"duration_minutes": r.DurationMinutes, "tags": tags, "backlog": r.Backlog,
		"summary": r.Summary, "error": nil,
	})
}

var (
	reDate     = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})(?:\.(\d{4}))?$`)
	reTime     = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	reDuration = regexp.MustCompile(`^(?:(\d{1,3})ч)?(?:(\d{1,4})(?:м|мин))?$`)
	reDurLike  = regexp.MustCompile(`^\d+(ч|м|мин)`)

	weekdays = map[string]time.Weekday{
		"пн": time.Monday, "вт": time.Tuesday, "ср": time.Wednesday, "чт": time.Thursday,
		"пт": time.Friday, "сб": time.Saturday, "вс": time.Sunday,
	}
	relative = map[string]int{"сегодня": 0, "завтра": 1, "послезавтра": 2}

	weekdayShort = [...]string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}
	monthGen     = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня",
		"июля", "августа", "сентября", "октября", "ноября", "декабря"}
)

// Parse разбирает строку. today — текущая дата пользователя (используются год, месяц, день);
// backlogContext — строка введена на вкладке «Копилка».
func Parse(text string, today time.Time, backlogContext bool) Result {
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	parts := strings.Split(text, ";")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) > 3 {
		return fail(ErrTooManyParts, "Слишком много частей: нужно «Название; дата и время; теги»", "")
	}
	res := Result{OK: true, Title: parts[0], Tags: []string{}}
	if res.Title == "" {
		return fail(ErrEmptyTitle, "Нет названия дела", "")
	}

	var when *parsedWhen
	switch {
	case len(parts) == 2 && parts[1] != "" && !looksLikeWhen(parts[1]):
		res.Tags = NormalizeTags(strings.Fields(parts[1]))
	case len(parts) >= 2 && parts[1] != "":
		w, perr := parseWhen(parts[1], today)
		if perr != nil {
			return Result{Error: perr}
		}
		when = w
	}
	if len(parts) == 3 {
		res.Tags = NormalizeTags(strings.Fields(parts[2]))
	}

	switch {
	case when != nil && when.backlog:
		res.Backlog = true
	case when != nil:
		d := when.date.Format(DateLayout)
		res.Date = &d
		res.Time = when.time
		res.DurationMinutes = when.duration
	case backlogContext:
		res.Backlog = true
	default:
		d := today.Format(DateLayout)
		res.Date = &d
	}
	res.Summary = Summary(res.Date, res.Time, res.DurationMinutes, res.Tags, today)
	return res
}

type parsedWhen struct {
	backlog  bool
	date     time.Time
	time     *string
	duration *int
}

func fail(code, msg, fragment string) Result {
	return Result{Error: &Error{Code: code, Message: msg, Fragment: fragment}}
}

func looksLikeWhen(part string) bool {
	tok := strings.ToLower(strings.Fields(part)[0])
	if tok == "потом" {
		return true
	}
	if _, ok := relative[tok]; ok {
		return true
	}
	if _, ok := weekdays[tok]; ok {
		return true
	}
	return reDate.MatchString(tok) || reTime.MatchString(tok)
}

func parseWhen(part string, today time.Time) (*parsedWhen, *Error) {
	toks := strings.Fields(strings.ToLower(part))
	badDate := &Error{Code: ErrBadDate, Message: fmt.Sprintf("Не понял дату «%s»", part), Fragment: part}
	if toks[0] == "потом" {
		if len(toks) > 1 {
			return nil, badDate
		}
		return &parsedWhen{backlog: true}, nil
	}

	w := &parsedWhen{date: today}
	i := 0
	if d, ok, valid := parseDateToken(toks[0], today); ok {
		if !valid {
			return nil, badDate
		}
		w.date = d
		i = 1
	}
	if i == len(toks) {
		return w, nil
	}

	tok := toks[i]
	m := reTime.FindStringSubmatch(tok)
	if m == nil {
		switch {
		case strings.Contains(tok, ":") || isDigits(tok):
			return nil, &Error{Code: ErrBadTime, Message: fmt.Sprintf("Не понял время «%s»", tok), Fragment: tok}
		case reDurLike.MatchString(tok):
			return nil, &Error{Code: ErrBadDuration, Message: fmt.Sprintf("Длительность «%s» указана без времени начала", tok), Fragment: tok}
		}
		return nil, badDate
	}
	hh, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	if hh > 23 || mm > 59 {
		return nil, &Error{Code: ErrBadTime, Message: fmt.Sprintf("Не понял время «%s»", tok), Fragment: tok}
	}
	t := fmt.Sprintf("%02d:%02d", hh, mm)
	w.time = &t
	i++
	if i == len(toks) {
		return w, nil
	}

	rest := strings.Join(toks[i:], " ")
	dm := reDuration.FindStringSubmatch(strings.Join(toks[i:], ""))
	badDur := &Error{Code: ErrBadDuration, Message: fmt.Sprintf("Не понял длительность «%s»", rest), Fragment: rest}
	if dm == nil {
		return nil, badDur
	}
	hours, _ := strconv.Atoi(dm[1])
	mins, _ := strconv.Atoi(dm[2])
	total := hours*60 + mins
	if total <= 0 {
		return nil, badDur
	}
	w.duration = &total
	return w, nil
}

// parseDateToken: ok — токен похож на дату; valid — дата существует.
func parseDateToken(tok string, today time.Time) (d time.Time, ok, valid bool) {
	if n, found := relative[tok]; found {
		return today.AddDate(0, 0, n), true, true
	}
	if wd, found := weekdays[tok]; found {
		// Ближайший такой день недели строго после сегодняшнего.
		diff := (int(wd) - int(today.Weekday()) + 7) % 7
		if diff == 0 {
			diff = 7
		}
		return today.AddDate(0, 0, diff), true, true
	}
	m := reDate.FindStringSubmatch(tok)
	if m == nil {
		return time.Time{}, false, false
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	year := today.Year()
	explicitYear := m[3] != ""
	if explicitYear {
		year, _ = strconv.Atoi(m[3])
		if !ValidYear(year) {
			return time.Time{}, true, false
		}
	}
	d = time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if d.Day() != day || int(d.Month()) != month {
		// 29.02 без года: ищем ближайший високосный год.
		if !explicitYear && day == 29 && month == 2 {
			for y := year + 1; y <= year+4; y++ {
				if c := time.Date(y, 2, 29, 0, 0, 0, 0, time.UTC); c.Day() == 29 {
					return c, true, true
				}
			}
		}
		return time.Time{}, true, false
	}
	if !explicitYear && d.Before(today) {
		// Дата без года уже прошла — значит, речь о следующем годе.
		next := time.Date(year+1, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if next.Day() != day {
			return time.Time{}, true, false
		}
		d = next
	}
	return d, true, true
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// NormalizeTags приводит теги к виду из контракта: без «#», в нижнем регистре, без повторов.
func NormalizeTags(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.ToLower(strings.Trim(strings.TrimSpace(t), ","))
		t = strings.TrimLeft(t, "#")
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// Summary собирает строку для показа: «завтра, пт 1 января · 15:00–16:00 · #работа».
// date == nil означает копилку.
func Summary(date, hhmm *string, duration *int, tags []string, today time.Time) string {
	var parts []string
	if date == nil {
		parts = append(parts, "в копилку")
	} else {
		parts = append(parts, DateLabel(*date, today))
		if hhmm != nil {
			parts = append(parts, TimeRange(*hhmm, duration))
		}
	}
	if len(tags) > 0 {
		parts = append(parts, "#"+strings.Join(tags, " #"))
	}
	return strings.Join(parts, " · ")
}

// DateLabel — «завтра, пт 1 января» или «пт 1 января».
func DateLabel(date string, today time.Time) string {
	d, err := time.Parse(DateLayout, date)
	if err != nil {
		return date
	}
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	label := fmt.Sprintf("%s %d %s", weekdayShort[d.Weekday()], d.Day(), monthGen[d.Month()-1])
	if d.Year() != today.Year() && d.Sub(today).Abs() > 180*24*time.Hour {
		label += fmt.Sprintf(" %d", d.Year())
	}
	switch int(d.Sub(today).Hours() / 24) {
	case 0:
		return "сегодня, " + label
	case 1:
		return "завтра, " + label
	case 2:
		return "послезавтра, " + label
	}
	return label
}

// TimeRange — «15:00–16:00» или «15:00», если длительности нет.
func TimeRange(hhmm string, duration *int) string {
	if duration == nil {
		return hhmm
	}
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return hhmm
	}
	return hhmm + "–" + t.Add(time.Duration(*duration)*time.Minute).Format("15:04")
}
