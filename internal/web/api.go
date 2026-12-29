package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/nilslee/homelab-deploy-demo-app/internal/store"
)

type apiError struct {
	Error string `json:"error"`
}

type infoResponse struct {
	App           string `json:"app"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	Env           string `json:"env"`
	PublicBaseURL string `json:"public_base_url,omitempty"`
	SchemaVersion int    `json:"schema_version"`
	APIWrites     bool   `json:"api_writes_enabled"`
}

func (s *Server) handleAPIInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, infoResponse{
		App:           "demo-app",
		Version:       s.info.Version,
		Commit:        s.info.Commit,
		Env:           s.info.Env,
		PublicBaseURL: s.info.BaseURL,
		SchemaVersion: s.info.Schema,
		APIWrites:     s.apiToken != "",
	})
}

func (s *Server) handleAPIList(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.tasks.List(r.Context())
	if err != nil {
		s.apiServerError(w, r, err)
		return
	}
	if tasks == nil {
		tasks = []store.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type createRequest struct {
	Title string `json:"title"`
}

func (s *Server) handleAPICreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	title, err := store.NormalizeTitle(req.Title)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, apiError{err.Error()})
		return
	}
	t, err := s.tasks.Create(r.Context(), title)
	if err != nil {
		s.apiServerError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/tasks/"+strconv.FormatInt(t.ID, 10))
	writeJSON(w, http.StatusCreated, t)
}

type updateRequest struct {
	Done *bool `json:"done"`
}

func (s *Server) handleAPIUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeJSON(w, http.StatusNotFound, apiError{store.ErrNotFound.Error()})
		return
	}
	var req updateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Done == nil {
		writeJSON(w, http.StatusUnprocessableEntity, apiError{`field "done" is required`})
		return
	}
	t, err := s.tasks.SetDone(r.Context(), id, *req.Done)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, apiError{err.Error()})
		return
	}
	if err != nil {
		s.apiServerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleAPIDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeJSON(w, http.StatusNotFound, apiError{store.ErrNotFound.Error()})
		return
	}
	err = s.tasks.Delete(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, apiError{err.Error()})
		return
	}
	if err != nil {
		s.apiServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireToken accepts a request only with "Authorization: Bearer <API_TOKEN>".
// API_TOKEN comes from the AppSecret "api-token". If it is empty, writes are off.
func (s *Server) requireToken(next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(s.apiToken))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.apiToken == "" {
			writeJSON(w, http.StatusServiceUnavailable, apiError{"API writes are disabled: API_TOKEN is not set"})
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		// Compare hashes so that the comparison time does not depend on the token length.
		got := sha256.Sum256([]byte(strings.TrimSpace(token)))
		if !ok || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="demo-app"`)
			writeJSON(w, http.StatusUnauthorized, apiError{"missing or invalid bearer token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) apiServerError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("api request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, apiError{"internal error"})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{"invalid JSON body: " + err.Error()})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
