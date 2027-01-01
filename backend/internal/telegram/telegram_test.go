package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const token = "123456:TEST"

var now = time.Date(2026, 12, 31, 10, 20, 0, 0, time.UTC)

func params(authDate time.Time) url.Values {
	return url.Values{
		"auth_date": {strconv.FormatInt(authDate.Unix(), 10)},
		"query_id":  {"AAE"},
		"user":      {`{"id":1001,"first_name":"Тест","username":"test"}`},
	}
}

func TestVerifyInitData(t *testing.T) {
	good := SignInitData(params(now.Add(-time.Hour)), token)
	u, err := VerifyInitData(good, token, now)
	if err != nil || u.ID != 1001 || u.FirstName != "Тест" || u.Username != "test" {
		t.Fatalf("%+v %v", u, err)
	}

	noUser := params(now)
	noUser.Del("user")
	bad := map[string]string{
		"другой токен":     SignInitData(params(now), "654321:OTHER"),
		"подмена":          strings.Replace(good, "1001", "1002", 1),
		"старше 24 часов":  SignInitData(params(now.Add(-24*time.Hour-time.Second)), token),
		"без пользователя": SignInitData(noUser, token),
		"без подписи":      params(now).Encode(),
		"пусто":            "",
		"мусор":            "%zz",
	}
	for name, data := range bad {
		if _, err := VerifyInitData(data, token, now); !errors.Is(err, ErrInitData) {
			t.Errorf("%s: ждали отказ, получили %v", name, err)
		}
	}
	if _, err := VerifyInitData(SignInitData(params(now.Add(-24*time.Hour)), token), token, now); err != nil {
		t.Errorf("ровно 24 часа ещё годятся: %v", err)
	}
}

// Эталон посчитан независимо (openssl), чтобы подпись не сверялась сама с собой.
func TestInitDataHashKnownValue(t *testing.T) {
	const data = "auth_date=1798712400&query_id=AAE&user=%7B%22id%22%3A1001%7D&hash=b388581157b4ec4e75d838ee560688ce289ace2110f8f456d3c2328895c67714"
	if _, err := VerifyInitData(data, token, time.Unix(1798712400, 0)); err != nil {
		t.Error(err)
	}
}

func TestClient(t *testing.T) {
	status, reply := 200, `{"ok":true,"result":{}}`
	var path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.URL.Path, string(b)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	c := NewClient(token)
	c.BaseURL = srv.URL
	ctx := context.Background()

	if err := c.SendMessage(ctx, 1001, "<b>Привет</b>", Keyboard{{{Text: "Да", Data: "x:1"}}}); err != nil {
		t.Fatal(err)
	}
	if path != "/bot"+token+"/sendMessage" || !strings.Contains(body, `"callback_data":"x:1"`) || !strings.Contains(body, `"parse_mode":"HTML"`) {
		t.Errorf("%s %s", path, body)
	}
	if err := c.SetWebhook(ctx, "https://planner.example/hook"); err != nil || !strings.Contains(body, `["message","callback_query"]`) {
		t.Errorf("%v %s", err, body)
	}

	for _, tc := range []struct {
		status    int
		temporary bool
	}{{429, true}, {502, true}, {403, false}, {400, false}} {
		status, reply = tc.status, `{"ok":false,"error_code":1,"description":"нет"}`
		var apiErr *APIError
		if err := c.SendMessage(ctx, 1, "x", nil); !errors.As(err, &apiErr) || apiErr.Temporary() != tc.temporary {
			t.Errorf("%d: %v", tc.status, err)
		}
	}

	srv.Close()
	err := c.SendMessage(ctx, 1, "x", nil)
	var apiErr *APIError
	if err == nil || errors.As(err, &apiErr) || strings.Contains(err.Error(), token) {
		t.Errorf("сетевая ошибка не должна быть APIError и раскрывать токен: %v", err)
	}
}
