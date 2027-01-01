package httpapi

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"net/http"
	"net/http/httptest"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/arrowwhi/planer_bot/backend/internal/app"
)

// TestRoutesMatchContract сверяет список ручек с docs/openapi.yaml в обе стороны.
func TestRoutesMatchContract(t *testing.T) {
	f, err := os.Open("../../../docs/openapi.yaml")
	if err != nil {
		t.Skip("контракт недоступен: ", err)
	}
	defer func() { _ = f.Close() }()
	rePath := regexp.MustCompile(`^  (/\S*):$`)
	reMethod := regexp.MustCompile(`^    (get|post|patch|put|delete):$`)
	var want []string
	current := ""
	for sc := bufio.NewScanner(f); sc.Scan(); {
		line := sc.Text()
		if strings.HasPrefix(line, "components:") {
			break
		}
		if m := rePath.FindStringSubmatch(line); m != nil {
			current = m[1]
		} else if m := reMethod.FindStringSubmatch(line); m != nil {
			want = append(want, strings.ToUpper(m[1])+" "+current)
		}
	}
	got := []string{"GET /healthz"}
	for _, r := range (&server{svc: &app.Service{}}).routes() {
		got = append(got, r.method+" "+r.path)
	}
	slices.Sort(want)
	slices.Sort(got)
	if len(want) < 30 || !slices.Equal(want, got) {
		t.Errorf("контракт:\n%s\nсервис:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

func TestStatic(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/app.js": "js"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := New(Options{Service: &app.Service{}, StaticDir: dir})
	for _, c := range []struct {
		method, path string
		status       int
		body, cache  string
	}{
		{"GET", "/", 200, "app", "no-cache"},
		{"GET", "/index.html", 200, "app", "no-cache"},
		{"GET", "/journal/2026", 200, "app", "no-cache"},
		{"GET", "/assets/app.js", 200, "js", ""},
		{"GET", "/assets/", 200, "app", "no-cache"},
		{"GET", "/%2e%2e/secret.txt", 200, "app", "no-cache"},
		{"POST", "/", 404, "not_found", "no-store"},
		{"GET", "/api/v1/unknown", 404, "not_found", "no-store"},
		{"GET", "/telegram/x", 404, "not_found", "no-store"},
		{"GET", "/api/v1/healthz", 200, `{"status":"ok"}`, "no-store"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, http.NoBody))
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) || w.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s %s: %d %q %q", c.method, c.path, w.Code, w.Body, w.Header().Get("Cache-Control"))
		}
	}
}

func TestPostgresDataErrorsAreValidation(t *testing.T) {
	for code, want := range map[string]int{"22003": 422, "22007": 422, "22P02": 422, "22021": 422, "40001": 500} {
		w := httptest.NewRecorder()
		writeError(w, fmt.Errorf("запрос: %w", &pgconn.PgError{Code: code}))
		if w.Code != want {
			t.Errorf("%s: %d вместо %d", code, w.Code, want)
		}
	}
}
