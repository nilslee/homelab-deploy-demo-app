// Package web holds the HTTP server: the HTML UI, the JSON API and the health checks.
package web

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/nilslee/homelab-deploy-demo-app/internal/store"
	"github.com/nilslee/homelab-deploy-demo-app/internal/web/views"
)

//go:embed static
var staticFiles embed.FS

// TaskStore is the part of store.Tasks that the handlers use.
type TaskStore interface {
	List(ctx context.Context) ([]store.Task, error)
	Create(ctx context.Context, title string) (store.Task, error)
	SetDone(ctx context.Context, id int64, done bool) (store.Task, error)
	Toggle(ctx context.Context, id int64) (store.Task, error)
	Delete(ctx context.Context, id int64) error
}

// Pinger checks the database connection. *pgxpool.Pool implements it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Options configures a Server.
type Options struct {
	Tasks    TaskStore
	DB       Pinger
	Info     views.Info
	APIToken string
	Logger   *slog.Logger
}

// Server is the HTTP handler of the app.
type Server struct {
	tasks    TaskStore
	db       Pinger
	info     views.Info
	apiToken string
	log      *slog.Logger
	handler  http.Handler
}

// NewServer builds the routes and the middleware.
func NewServer(o Options) *Server {
	s := &Server{
		tasks:    o.Tasks,
		db:       o.DB,
		info:     o.Info,
		apiToken: o.APIToken,
		log:      o.Logger,
	}
	if s.log == nil {
		s.log = slog.Default()
	}

	mux := http.NewServeMux()

	// Probes (score.yaml): liveness says the process runs, readiness says it can serve.
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)

	// HTML UI. Plain forms with POST, then redirect, then GET: no JavaScript needed.
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /tasks", s.handleCreate)
	mux.HandleFunc("POST /tasks/{id}/toggle", s.handleToggle)
	mux.HandleFunc("POST /tasks/{id}/delete", s.handleDelete)

	static, _ := fs.Sub(staticFiles, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))

	// JSON API. Reads are open, writes need "Authorization: Bearer $API_TOKEN".
	mux.HandleFunc("GET /api/info", s.handleAPIInfo)
	mux.HandleFunc("GET /api/tasks", s.handleAPIList)
	mux.Handle("POST /api/tasks", s.requireToken(http.HandlerFunc(s.handleAPICreate)))
	mux.Handle("PATCH /api/tasks/{id}", s.requireToken(http.HandlerFunc(s.handleAPIUpdate)))
	mux.Handle("DELETE /api/tasks/{id}", s.requireToken(http.HandlerFunc(s.handleAPIDelete)))

	mux.HandleFunc("/", s.handleNotFound)

	// CrossOriginProtection refuses cross-site form posts (CSRF) from browsers by the
	// Sec-Fetch-Site and Origin headers. Clients such as curl send neither and pass.
	csrf := http.NewCrossOriginProtection()

	s.handler = s.recoverPanics(s.logRequests(securityHeaders(csrf.Handler(mux))))
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if err := s.db.Ping(ctx); err != nil {
		s.log.Warn("readiness check failed", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("database unavailable\n"))
		return
	}
	_, _ = w.Write([]byte("ready\n"))
}

func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The layout adds ?v=<version> to each asset URL, so a release busts the cache.
		w.Header().Set("Cache-Control", "public, max-age=86400")
		next.ServeHTTP(w, r)
	})
}
