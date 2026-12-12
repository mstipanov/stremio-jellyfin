package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
	"github.com/mstipanov/stremio-jellyfin/internal/importer"
	"github.com/mstipanov/stremio-jellyfin/internal/jellyfin"
	"github.com/mstipanov/stremio-jellyfin/internal/realdebrid"
	"github.com/mstipanov/stremio-jellyfin/internal/resolver"
	"github.com/mstipanov/stremio-jellyfin/internal/subtitles"
)

//go:embed web/*
var webFS embed.FS

var imdbRE = regexp.MustCompile(`^tt[0-9]{5,12}$`)

type Status struct {
	Configured    bool   `json:"configured"`
	Running       bool   `json:"running"`
	Kind          string `json:"kind,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
	LastSync      string `json:"last_sync,omitempty"`
	LastSummary   string `json:"last_summary,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	Movies        int    `json:"movies"`
	Shows         int    `json:"shows"`
	Episodes      int    `json:"episodes"`
	SyncTime      string `json:"sync_time"`
	BridgeBaseURL string `json:"bridge_base_url"`
}

type Server struct {
	cfgPath string
	log     *slog.Logger

	mu     sync.RWMutex
	cfg    *config.Config
	imp    *importer.Importer
	res    *resolver.Resolver
	jf     *jellyfin.Client
	status Status
	wake   chan struct{}
}

func New(cfgPath string, cfg *config.Config, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{
		cfgPath: cfgPath,
		log:     log,
		wake:    make(chan struct{}, 1),
	}
	s.applyConfig(cfg)
	return s
}

func (s *Server) applyConfig(cfg *config.Config) {
	cfg.Normalize()
	s.mu.Lock()
	s.cfg = cfg
	s.imp = importer.New(cfg)
	s.res = resolver.New(cfg)
	if cfg.JellyfinURL != "" {
		s.jf = jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)
	} else {
		s.jf = nil
	}
	s.status.Configured = cfg.RealDebridToken != "" && cfg.BridgeBaseURL != ""
	s.status.SyncTime = cfg.SyncTime
	s.status.BridgeBaseURL = cfg.BridgeBaseURL
	if s.imp != nil {
		m, sh, ep := s.imp.Counts()
		s.status.Movies, s.status.Shows, s.status.Episodes = m, sh, ep
	}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Server) Config() *config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Server) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

func (s *Server) refreshCounts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imp != nil {
		m, sh, ep := s.imp.Counts()
		s.status.Movies, s.status.Shows, s.status.Episodes = m, sh, ep
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /play/movie/{imdb}", s.handleMovie)
	mux.HandleFunc("GET /play/series/{imdb}/{season}/{episode}", s.handleEpisode)

	mux.HandleFunc("GET /api/status", s.protected(s.handleStatus))
	mux.HandleFunc("GET /api/config", s.protected(s.handleGetConfig))
	mux.HandleFunc("POST /api/config", s.protected(s.handleSaveConfig))
	mux.HandleFunc("POST /api/test/rd", s.protected(s.handleTestRD))
	mux.HandleFunc("POST /api/test/jellyfin", s.protected(s.handleTestJellyfin))
	mux.HandleFunc("POST /api/sync", s.protected(s.handleSync))

	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", s.protected(http.FileServer(http.FS(sub)).ServeHTTP))
	return mux
}

func (s *Server) protected(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.Config()
		if cfg.AdminPassword != "" {
			_, pass, ok := r.BasicAuth()
			if !ok || pass != cfg.AdminPassword {
				w.Header().Set("WWW-Authenticate", `Basic realm="stremio-jellyfin"`)
				http.Error(w, "authentication required", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": config.Version,
		"status":  s.Status(),
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Status())
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Config().Redacted())
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var in config.Config
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	old := s.Config()
	if in.RealDebridToken == "********" || in.RealDebridToken == "" {
		in.RealDebridToken = old.RealDebridToken
	}
	if in.JellyfinAPIKey == "********" || in.JellyfinAPIKey == "" {
		in.JellyfinAPIKey = old.JellyfinAPIKey
	}
	if in.AdminPassword == "********" {
		in.AdminPassword = old.AdminPassword
	}
	in.Normalize()
	if err := in.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := in.EnsureDirs(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := in.Save(s.cfgPath); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.applyConfig(&in)
	s.log.Info("config saved", "path", s.cfgPath)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestRD(w http.ResponseWriter, r *http.Request) {
	cfg := s.Config()
	if cfg.RealDebridToken == "" {
		http.Error(w, "Real-Debrid token is not configured", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	u, err := realdebrid.New(cfg.RealDebridToken).User(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "username": u.Username, "type": u.Type, "premium": u.Premium, "expiration": u.Expiration})
}

func (s *Server) handleTestJellyfin(w http.ResponseWriter, r *http.Request) {
	cfg := s.Config()
	if cfg.JellyfinURL == "" || cfg.JellyfinAPIKey == "" {
		http.Error(w, "Jellyfin URL and API key are not configured", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey).Test(ctx); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	if body.Kind == "" {
		body.Kind = "all"
	}
	if err := s.StartSync(body.Kind); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "kind": body.Kind})
}

func (s *Server) StartSync(kind string) error {
	s.mu.Lock()
	if s.status.Running {
		s.mu.Unlock()
		return errors.New("sync already running")
	}
	cfg := s.cfg
	imp := s.imp
	jf := s.jf
	if cfg == nil || imp == nil {
		s.mu.Unlock()
		return errors.New("server is not configured")
	}
	if cfg.RealDebridToken == "" {
		s.mu.Unlock()
		return errors.New("Real-Debrid token is not configured")
	}
	s.status.Running = true
	s.status.Kind = kind
	s.status.StartedAt = time.Now().Format(time.RFC3339)
	s.status.LastError = ""
	s.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		var summaries []string
		var errs []string
		if kind == "all" || kind == "movies" {
			if sum, err := imp.Movies(ctx); err != nil {
				errs = append(errs, "movies: "+err.Error())
			} else {
				summaries = append(summaries, sum.String())
			}
		}
		if kind == "all" || kind == "series" {
			if sum, err := imp.Series(ctx); err != nil {
				errs = append(errs, "series: "+err.Error())
			} else {
				summaries = append(summaries, sum.String())
			}
		}
		if cfg.Subtitles {
			if sum, err := subtitles.Run(ctx, cfg, cfg.SubtitleLimit); err != nil {
				errs = append(errs, "subtitles: "+err.Error())
			} else {
				summaries = append(summaries, fmt.Sprintf("subtitles: files=%d with=%d skipped=%d failed=%d", sum.Files, sum.With, sum.Skipped, sum.Failed))
			}
		}
		if jf != nil {
			if err := jf.Refresh(ctx); err != nil {
				errs = append(errs, "jellyfin: "+err.Error())
			}
		}
		s.mu.Lock()
		s.status.Running = false
		s.status.LastSync = time.Now().Format(time.RFC3339)
		s.status.LastSummary = strings.Join(summaries, " | ")
		if len(errs) > 0 {
			s.status.LastError = strings.Join(errs, "; ")
		}
		if s.imp != nil {
			m, sh, ep := s.imp.Counts()
			s.status.Movies, s.status.Shows, s.status.Episodes = m, sh, ep
		}
		s.mu.Unlock()
		s.log.Info("sync finished", "kind", kind, "summary", s.Status().LastSummary, "error", s.Status().LastError)
	}()
	return nil
}

func (s *Server) handleMovie(w http.ResponseWriter, r *http.Request) {
	imdb := r.PathValue("imdb")
	if !imdbRE.MatchString(imdb) {
		http.Error(w, "invalid IMDb id", http.StatusBadRequest)
		return
	}
	s.redirectStream(w, r, "movie", imdb)
}

func (s *Server) handleEpisode(w http.ResponseWriter, r *http.Request) {
	imdb := r.PathValue("imdb")
	if !imdbRE.MatchString(imdb) {
		http.Error(w, "invalid IMDb id", http.StatusBadRequest)
		return
	}
	season, err1 := strconv.Atoi(r.PathValue("season"))
	episode, err2 := strconv.Atoi(r.PathValue("episode"))
	if err1 != nil || err2 != nil || season < 0 || season > 100 || episode <= 0 || episode > 500 {
		http.Error(w, "invalid season/episode", http.StatusBadRequest)
		return
	}
	s.redirectStream(w, r, "series", fmt.Sprintf("%s:%d:%d", imdb, season, episode))
}

func (s *Server) redirectStream(w http.ResponseWriter, r *http.Request, typ, id string) {
	s.mu.RLock()
	res := s.res
	cfg := s.cfg
	s.mu.RUnlock()
	if res == nil || cfg == nil || cfg.RealDebridToken == "" {
		http.Error(w, "bridge is not configured", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	u, err := res.Resolve(ctx, typ, id)
	if err != nil {
		s.log.Warn("resolve failed", "type", typ, "id", id, "error", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u, http.StatusFound)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) StartScheduler(ctx context.Context) {
	s.mu.RLock()
	syncOnStart := s.cfg != nil && s.cfg.SyncOnStart
	s.mu.RUnlock()
	if syncOnStart {
		go func() {
			if err := s.StartSync("all"); err != nil {
				s.log.Warn("startup sync not started", "error", err)
			}
		}()
	}
	go func() {
		for {
			delay := s.nextSyncDelay()
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-s.wake:
				timer.Stop()
				continue
			case <-timer.C:
				if err := s.StartSync("all"); err != nil {
					s.log.Warn("scheduled sync not started", "error", err)
				}
			}
		}
	}()
}

func (s *Server) nextSyncDelay() time.Duration {
	cfg := s.Config()
	hh, mm := 4, 15
	if t, err := time.Parse("15:04", cfg.SyncTime); err == nil {
		hh, mm = t.Hour(), t.Minute()
	}
	now := time.Now()
	next := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (s *Server) Serve(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.StartScheduler(ctx)
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("listening", "addr", addr, "version", config.Version)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (s *Server) ConfigPath() string { return s.cfgPath }

func (s *Server) EnsureConfigDir() error {
	return os.MkdirAll(filepath.Dir(s.cfgPath), 0700)
}
