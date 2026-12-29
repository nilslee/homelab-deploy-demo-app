package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nilslee/homelab-deploy-demo-app/internal/store"
	"github.com/nilslee/homelab-deploy-demo-app/internal/web/views"
)

type fakeStore struct {
	mu     sync.Mutex
	nextID int64
	tasks  []store.Task
	err    error
}

func (f *fakeStore) List(context.Context) ([]store.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]store.Task(nil), f.tasks...), f.err
}

func (f *fakeStore) Create(_ context.Context, title string) (store.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return store.Task{}, f.err
	}
	f.nextID++
	t := store.Task{ID: f.nextID, Title: title, CreatedAt: time.Now()}
	f.tasks = append(f.tasks, t)
	return t, nil
}

func (f *fakeStore) SetDone(_ context.Context, id int64, done bool) (store.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.tasks {
		if f.tasks[i].ID == id {
			f.tasks[i].Done = done
			return f.tasks[i], nil
		}
	}
	return store.Task{}, store.ErrNotFound
}

func (f *fakeStore) Toggle(ctx context.Context, id int64) (store.Task, error) {
	f.mu.Lock()
	var done bool
	for _, t := range f.tasks {
		if t.ID == id {
			done = !t.Done
		}
	}
	f.mu.Unlock()
	return f.SetDone(ctx, id, done)
}

func (f *fakeStore) Delete(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, t := range f.tasks {
		if t.ID == id {
			f.tasks = append(f.tasks[:i], f.tasks[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestServer(t *testing.T, tasks *fakeStore, db Pinger, token string) *Server {
	t.Helper()
	return NewServer(Options{
		Tasks:    tasks,
		DB:       db,
		Info:     views.Info{Version: "1.2.3", Commit: "0123456789abcdef", Env: "staging", Schema: 2},
		APIToken: token,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func do(t *testing.T, h http.Handler, method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestProbes(t *testing.T) {
	s := newTestServer(t, &fakeStore{}, fakeDB{}, "")
	if rec := do(t, s, "GET", "/healthz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("healthz = %d", rec.Code)
	}
	if rec := do(t, s, "GET", "/readyz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("readyz = %d", rec.Code)
	}

	down := newTestServer(t, &fakeStore{}, fakeDB{err: errors.New("down")}, "")
	if rec := do(t, down, "GET", "/readyz", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz with db down = %d, want 503", rec.Code)
	}
	if rec := do(t, down, "GET", "/healthz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("healthz must not depend on the db, got %d", rec.Code)
	}
}

func TestIndexShowsTasksAndReleaseInfo(t *testing.T) {
	fs := &fakeStore{}
	_, _ = fs.Create(context.Background(), "write <b>docs</b>")
	s := newTestServer(t, fs, fakeDB{}, "")

	rec := do(t, s, "GET", "/", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"write &lt;b&gt;docs&lt;/b&gt;", "v1.2.3", "commit 0123456", "schema 2", "staging", "1 open"} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if strings.Contains(body, "<b>docs</b>") {
		t.Error("task title is not escaped")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}
}

func TestFormCreateToggleDelete(t *testing.T) {
	fs := &fakeStore{}
	s := newTestServer(t, fs, fakeDB{}, "")
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	rec := do(t, s, "POST", "/tasks", strings.NewReader(url.Values{"title": {"  ship it  "}}.Encode()), form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("create = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(fs.tasks) != 1 || fs.tasks[0].Title != "ship it" {
		t.Fatalf("tasks = %+v", fs.tasks)
	}

	if rec := do(t, s, "POST", "/tasks/1/toggle", nil, nil); rec.Code != http.StatusSeeOther || !fs.tasks[0].Done {
		t.Errorf("toggle = %d, done = %v", rec.Code, fs.tasks[0].Done)
	}
	if rec := do(t, s, "POST", "/tasks/99/toggle", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("toggle missing = %d", rec.Code)
	}
	if rec := do(t, s, "POST", "/tasks/abc/delete", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete bad id = %d", rec.Code)
	}
	if rec := do(t, s, "POST", "/tasks/1/delete", nil, nil); rec.Code != http.StatusSeeOther || len(fs.tasks) != 0 {
		t.Errorf("delete = %d, tasks = %d", rec.Code, len(fs.tasks))
	}
}

func TestFormRejectsEmptyTitle(t *testing.T) {
	fs := &fakeStore{}
	s := newTestServer(t, fs, fakeDB{}, "")
	rec := do(t, s, "POST", "/tasks", strings.NewReader("title=+++"),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("code = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `role="alert"`) || len(fs.tasks) != 0 {
		t.Error("expected an inline error and no task")
	}
}

func TestCrossSiteFormPostIsRefused(t *testing.T) {
	fs := &fakeStore{}
	s := newTestServer(t, fs, fakeDB{}, "")
	rec := do(t, s, "POST", "/tasks", strings.NewReader("title=evil"), map[string]string{
		"Content-Type":   "application/x-www-form-urlencoded",
		"Sec-Fetch-Site": "cross-site",
	})
	if rec.Code != http.StatusForbidden || len(fs.tasks) != 0 {
		t.Errorf("cross-site post = %d, tasks = %d", rec.Code, len(fs.tasks))
	}
}

func TestStoreErrorGives500(t *testing.T) {
	s := newTestServer(t, &fakeStore{err: errors.New("boom")}, fakeDB{}, "")
	if rec := do(t, s, "GET", "/", nil, nil); rec.Code != http.StatusInternalServerError {
		t.Errorf("code = %d", rec.Code)
	}
	if rec := do(t, s, "GET", "/api/tasks", nil, nil); rec.Code != http.StatusInternalServerError {
		t.Errorf("api code = %d", rec.Code)
	}
}

func TestNotFoundAndStatic(t *testing.T) {
	s := newTestServer(t, &fakeStore{}, fakeDB{}, "")
	if rec := do(t, s, "GET", "/nope", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown path = %d", rec.Code)
	}
	rec := do(t, s, "GET", "/static/app.css", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("static = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestAPIInfo(t *testing.T) {
	s := newTestServer(t, &fakeStore{}, fakeDB{}, "tok")
	rec := do(t, s, "GET", "/api/info", nil, nil)
	var got infoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != "1.2.3" || got.Env != "staging" || got.SchemaVersion != 2 || !got.APIWrites {
		t.Errorf("info = %+v", got)
	}
}

func TestAPIAuth(t *testing.T) {
	fs := &fakeStore{}
	s := newTestServer(t, fs, fakeDB{}, "s3cret")
	body := func() io.Reader { return strings.NewReader(`{"title":"from api"}`) }

	if rec := do(t, s, "POST", "/api/tasks", body(), nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := do(t, s, "POST", "/api/tasks", body(), map[string]string{"Authorization": "Bearer wrong"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token = %d", rec.Code)
	}
	rec := do(t, s, "POST", "/api/tasks", body(), map[string]string{"Authorization": "Bearer s3cret"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("good token = %d: %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Location") != "/api/tasks/1" {
		t.Errorf("location = %q", rec.Header().Get("Location"))
	}

	// Reads need no token.
	rec = do(t, s, "GET", "/api/tasks", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "from api") {
		t.Errorf("list = %d %s", rec.Code, rec.Body)
	}
}

func TestAPIWritesDisabledWithoutToken(t *testing.T) {
	s := newTestServer(t, &fakeStore{}, fakeDB{}, "")
	rec := do(t, s, "POST", "/api/tasks", strings.NewReader(`{"title":"x"}`),
		map[string]string{"Authorization": "Bearer "})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("code = %d, want 503", rec.Code)
	}
}

func TestAPIUpdateAndDelete(t *testing.T) {
	fs := &fakeStore{}
	_, _ = fs.Create(context.Background(), "t")
	s := newTestServer(t, fs, fakeDB{}, "k")
	auth := map[string]string{"Authorization": "Bearer k"}

	if rec := do(t, s, "PATCH", "/api/tasks/1", strings.NewReader(`{"done":true}`), auth); rec.Code != http.StatusOK || !fs.tasks[0].Done {
		t.Errorf("patch = %d", rec.Code)
	}
	if rec := do(t, s, "PATCH", "/api/tasks/1", strings.NewReader(`{}`), auth); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("patch without done = %d", rec.Code)
	}
	if rec := do(t, s, "PATCH", "/api/tasks/1", strings.NewReader(`{"done":true,"x":1}`), auth); rec.Code != http.StatusBadRequest {
		t.Errorf("patch unknown field = %d", rec.Code)
	}
	if rec := do(t, s, "DELETE", "/api/tasks/1", nil, auth); rec.Code != http.StatusNoContent {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, s, "DELETE", "/api/tasks/1", nil, auth); rec.Code != http.StatusNotFound {
		t.Errorf("delete again = %d", rec.Code)
	}
}
