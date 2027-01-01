// Package httpapi — HTTP API по контракту docs/openapi.yaml, вебхук Telegram и раздача WebApp.
package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
	"github.com/arrowwhi/planer_bot/backend/internal/telegram"
)

// BasePath — общий префикс ручек API.
const BasePath = "/api/v1"

const maxBody = 1 << 20

// Options — зависимости HTTP-слоя.
type Options struct {
	Service       *app.Service
	BotToken      string
	WebhookSecret string
	StaticDir     string
	// OnUpdate обрабатывает обновление Telegram.
	OnUpdate func(ctx context.Context, upd *telegram.Update)
}

type server struct {
	svc      *app.Service
	botToken string
}

// response — успешный ответ ручки.
type response struct {
	status int
	body   any
}

func ok(body any) *response      { return &response{http.StatusOK, body} }
func created(body any) *response { return &response{http.StatusCreated, body} }

var noContent = &response{status: http.StatusNoContent}

type handler func(r *http.Request, u *app.User) (*response, error)

// New собирает обработчик всех путей сервиса.
func New(o Options) http.Handler {
	s := &server{svc: o.Service, botToken: o.BotToken}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+BasePath+"/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	for _, rt := range s.routes() {
		mux.HandleFunc(rt.method+" "+BasePath+rt.path, s.wrap(rt.h))
	}
	notFound := func(w http.ResponseWriter, _ *http.Request) { writeError(w, app.ErrNotFound) }
	mux.HandleFunc("/api/", notFound)
	mux.HandleFunc("/telegram/", notFound)
	mux.HandleFunc("POST /telegram/webhook/{secret}", webhook(o))
	mux.HandleFunc("/", static(o.StaticDir))
	return mux
}

// wrap проверяет авторизацию и идентификаторы в пути, переносит дела на сегодня и пишет ответ.
func (s *server) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := func() (*response, error) {
			u, err := s.authenticate(r)
			if err != nil {
				return nil, err
			}
			for _, name := range []string{"id", "entryId"} {
				if v := r.PathValue(name); v != "" && !app.IsUUID(v) {
					return nil, app.ErrNotFound
				}
			}
			if err := s.svc.CarryOver(r.Context(), u); err != nil {
				return nil, err
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			return h(r, u)
		}()
		switch {
		case err != nil:
			writeError(w, err)
		case res.body == nil:
			w.WriteHeader(res.status)
		default:
			writeJSON(w, res.status, res.body)
		}
	}
}

func (s *server) authenticate(r *http.Request) (*app.User, error) {
	scheme, cred, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	cred = strings.TrimSpace(cred)
	if cred == "" {
		return nil, app.ErrUnauthorized
	}
	switch strings.ToLower(scheme) {
	case "tma":
		tu, err := telegram.VerifyInitData(cred, s.botToken, s.svc.Now())
		if err != nil {
			return nil, app.ErrUnauthorized
		}
		return s.svc.EnsureUser(r.Context(), tu.ID, tu.FirstName, tu.Username)
	case "bearer":
		return s.svc.AuthToken(r.Context(), cred)
	}
	return nil, app.ErrUnauthorized
}

type errorBody struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeError(w http.ResponseWriter, err error) {
	var (
		verr     *app.ValidationError
		conflict *app.ConflictError
		overlap  *app.OverlapError
		pgErr    *pgconn.PgError
	)
	status, body := http.StatusInternalServerError, errorBody{Code: "internal", Message: "Внутренняя ошибка"}
	switch {
	case errors.As(err, &verr):
		status, body = http.StatusUnprocessableEntity, errorBody{"validation", verr.Message, verr.Fields}
	case errors.As(err, &overlap):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     errorBody{Code: "segment_overlap", Message: "Отрезок пересекается с другими"},
			"conflicts": overlap.Conflicts,
		})
		return
	case errors.As(err, &conflict):
		status, body = http.StatusConflict, errorBody{Code: "conflict", Message: conflict.Message}
	case errors.Is(err, app.ErrNotFound):
		status, body = http.StatusNotFound, errorBody{Code: "not_found", Message: "Не найдено"}
	case errors.Is(err, app.ErrUnauthorized):
		status, body = http.StatusUnauthorized, errorBody{Code: "unauthorized", Message: "Нет или неверная авторизация"}
	case errors.Is(err, app.ErrForbidden):
		status, body = http.StatusForbidden, errorBody{Code: "forbidden", Message: "Доступ закрыт"}
	case errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22"):
		// Класс 22 — ошибки данных: нулевой байт в строке, неверный формат, выход за диапазон.
		slog.Warn("PostgreSQL не принял данные запроса", "code", pgErr.Code, "err", err)
		status, body = http.StatusUnprocessableEntity, errorBody{Code: "validation", Message: "Недопустимое значение в запросе"}
	case errors.Is(err, context.Canceled):
		// Клиент ушёл, отвечать некому.
	default:
		slog.Error("ошибка обработки запроса", "err", err)
	}
	writeJSON(w, status, map[string]any{"error": body})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("не удалось записать ответ", "err", err)
	}
}

// readJSON разбирает тело запроса; optional разрешает пустое тело.
func readJSON(r *http.Request, dst any, optional bool) error {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return &app.ValidationError{Message: "Не удалось прочитать тело запроса"}
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		if optional {
			return nil
		}
		return &app.ValidationError{Message: "Нужно тело запроса в формате JSON"}
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return &app.ValidationError{Message: "Тело запроса должно быть объектом JSON"}
	}
	if json.Unmarshal(data, dst) == nil {
		return nil
	}
	// Разбираем поля по одному, чтобы назвать те, у которых неверный тип.
	fields := map[string]string{}
	t := reflect.TypeOf(dst).Elem()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if v, found := raw[name]; found && json.Unmarshal(v, reflect.New(t.Field(i).Type).Interface()) != nil {
			fields[name] = "Неверный тип или формат"
		}
	}
	return &app.ValidationError{Message: "Неверный тип или формат полей", Fields: fields}
}

// webhook принимает обновления Telegram. Секрет сравнивается за постоянное время.
func webhook(o Options) http.HandlerFunc {
	want := sha256.Sum256([]byte(o.WebhookSecret))
	return func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.PathValue("secret")))
		if o.WebhookSecret == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			writeError(w, app.ErrNotFound)
			return
		}
		var upd telegram.Update
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&upd); err != nil {
			slog.Warn("неразборчивое обновление Telegram", "err", err)
		} else {
			// Обработку доводим до конца, даже если Telegram закрыл соединение: иначе он повторит обновление.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
			defer cancel()
			o.OnUpdate(ctx, &upd)
		}
		w.WriteHeader(http.StatusOK)
	}
}

// static раздаёт сборку WebApp; неизвестные пути получают index.html.
func static(dir string) http.HandlerFunc {
	root := http.Dir(dir)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, app.ErrNotFound)
			return
		}
		name := path.Clean("/" + r.URL.Path)
		if name != "/index.html" && serveFile(w, r, root, name) {
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		if !serveFile(w, r, root, "/index.html") {
			writeError(w, app.ErrNotFound)
		}
	}
}

func serveFile(w http.ResponseWriter, r *http.Request, root http.Dir, name string) bool {
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return false
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	return true
}
