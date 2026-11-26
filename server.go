package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type Server struct {
	cfg    Config
	sealer *Sealer
	td     *Tududi
	now    func() time.Time
	tmpl   *template.Template
	log    *slog.Logger
}

func NewServer(cfg Config, sealer *Sealer, td *Tududi, log *slog.Logger) (*Server, error) {
	tmpl, err := template.ParseFS(webFS, "web/index.html")
	if err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, sealer: sealer, td: td, now: time.Now, tmpl: tmpl, log: log}, nil
}

func (s *Server) Handler() http.Handler {
	base := s.cfg.BasePath
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web/static")

	mux.HandleFunc("GET "+base+"/{$}", s.index)
	if base != "" {
		mux.Handle("GET "+base, http.RedirectHandler(base+"/", http.StatusMovedPermanently))
		mux.HandleFunc("GET "+base+"/healthz", healthz)
	}
	mux.Handle("GET "+base+"/static/", http.StripPrefix(base+"/static/", http.FileServerFS(static)))
	mux.HandleFunc("POST "+base+"/api/link", s.link)
	mux.HandleFunc("GET "+base+"/cal/{file}", s.feed)
	mux.HandleFunc("GET /healthz", healthz)
	return s.logRequests(securityHeaders(mux))
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.Write([]byte("ok\n"))
}

// ---------------------------------------------------------------------------
// UI

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	err := s.tmpl.Execute(w, map[string]any{
		"BasePath":     s.cfg.BasePath,
		"PublicURL":    s.cfg.PublicURL,
		"TududiURL":    s.cfg.TududiPublicURL,
		"DefaultWeeks": s.cfg.DefaultWeeks,
		"MaxWeeks":     s.cfg.MaxWeeks,
	})
	if err != nil {
		s.log.Error("render index", "err", err)
	}
}

type linkRequest struct {
	APIKey string `json:"apiKey"`
}

type linkResponse struct {
	Token    string `json:"token,omitempty"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Error    string `json:"error,omitempty"`
}

// link validates the API key against tududi and returns it sealed as a feed token.
func (s *Server) link(w http.ResponseWriter, r *http.Request) {
	var req linkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, linkResponse{Error: "invalid request"})
		return
	}
	key := strings.TrimSpace(req.APIKey)
	if !strings.HasPrefix(key, "tt_") || len(key) > 256 {
		writeJSON(w, http.StatusBadRequest, linkResponse{Error: "a tududi API key starts with tt_"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.RequestTimeout)
	defer cancel()
	p, err := s.td.Profile(ctx, key)
	if errors.Is(err, errUnauthorized) {
		writeJSON(w, http.StatusUnauthorized, linkResponse{Error: "tududi rejected this API key"})
		return
	}
	if err != nil {
		s.log.Warn("profile lookup failed", "err", err)
		writeJSON(w, http.StatusBadGateway, linkResponse{Error: "could not reach tududi"})
		return
	}
	token, err := s.sealer.Seal(key)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, linkResponse{Error: "could not create link"})
		return
	}
	writeJSON(w, http.StatusOK, linkResponse{Token: token, Email: p.Email, Name: p.Name, Timezone: p.Timezone})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// ---------------------------------------------------------------------------
// Feed

func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(r.PathValue("file"), ".ics")
	key, err := s.sealer.Open(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	opt := s.feedOptions(r)

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.RequestTimeout)
	defer cancel()
	var (
		wg      sync.WaitGroup
		profile Profile
		tasks   []Task
		pErr    error
		tErr    error
	)
	wg.Add(2)
	go func() { defer wg.Done(); profile, pErr = s.td.Profile(ctx, key) }()
	go func() { defer wg.Done(); tasks, tErr = s.td.Tasks(ctx, key) }()
	wg.Wait()

	if errors.Is(pErr, errUnauthorized) || errors.Is(tErr, errUnauthorized) {
		http.Error(w, "the tududi API key behind this link was revoked or expired", http.StatusForbidden)
		return
	}
	if err := errors.Join(pErr, tErr); err != nil {
		s.log.Warn("tududi request failed", "err", err)
		http.Error(w, "could not reach tududi", http.StatusBadGateway)
		return
	}

	loc := s.location(profile.Timezone)
	events := BuildEvents(tasks, loc, s.now(), opt, s.cfg.EventMinutes, s.taskURL)

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="tududi.ics"`)
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(int(s.cfg.CacheTTL.Seconds())))
	if r.Method == http.MethodHead {
		return
	}
	if err := WriteICS(w, opt.Name, events, s.cfg.CacheTTL); err != nil {
		s.log.Warn("write feed", "err", err)
	}
}

func (s *Server) feedOptions(r *http.Request) FeedOptions {
	q := r.URL.Query()
	opt := FeedOptions{Weeks: s.cfg.DefaultWeeks, Overdue: "today", Name: "tududi"}
	if n, err := strconv.Atoi(q.Get("weeks")); err == nil {
		opt.Weeks = clamp(n, 1, s.cfg.MaxWeeks)
	}
	if q.Get("overdue") == "hide" {
		opt.Overdue = "hide"
	}
	if name := strings.TrimSpace(q.Get("name")); name != "" {
		if len(name) > 100 {
			name = name[:100]
		}
		opt.Name = name
	}
	return opt
}

func (s *Server) location(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	loc, _ := time.LoadLocation(s.cfg.DefaultTZ)
	return loc
}

func (s *Server) taskURL(uid string) string {
	return s.cfg.TududiPublicURL + "/task/" + uid
}

// ---------------------------------------------------------------------------
// Middleware

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer") // feed URLs are secrets
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; "+
				"base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

var tokenInPath = regexp.MustCompile(`/cal/[^/?]+`)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logRequests logs every request with the feed token redacted.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/healthz" || strings.HasSuffix(r.URL.Path, "/healthz") {
			return
		}
		s.log.Info("request",
			"method", r.Method,
			"path", tokenInPath.ReplaceAllString(r.URL.Path, "/cal/***"),
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
