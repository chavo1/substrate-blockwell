// Package server exposes one game over HTTP and keeps it on disk.
//
// One process serves one player: the actor is the session.
package server

import (
	"crypto/rand"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chavo1/substrate-blockwell/internal/game"
)

//go:embed web
var webFS embed.FS

// Config is what the process learns from its flags.
type Config struct {
	DataDir       string // durable volume
	ActorNameFile string // projected by a SystemInfo volume; optional
}

// saved is the file format on the durable volume.
type saved struct {
	Rev  int        `json:"rev"`
	Best int        `json:"best"`
	Game *game.Game `json:"game"`
}

// Server holds the live game in memory.
type Server struct {
	cfg     Config
	started time.Time

	mu       sync.Mutex
	s        saved
	handled  int
	draining bool
}

// New loads the last save, if there is one.
func New(cfg Config) (*Server, error) {
	srv := &Server{cfg: cfg, started: time.Now()}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(srv.savePath())
	if errors.Is(err, fs.ErrNotExist) {
		return srv, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &srv.s); err == nil && srv.s.Game != nil {
		err = srv.s.Game.Restore()
		if err != nil {
			srv.s.Game = nil
			slog.Warn("ignoring the saved game", "error", err)
		}
	} else if err != nil {
		srv.s = saved{}
		slog.Warn("ignoring an unreadable save", "error", err)
	}
	return srv, nil
}

func (s *Server) savePath() string { return filepath.Join(s.cfg.DataDir, "save.json") }

// save writes atomically: a snapshot can be taken between any two instructions.
func (s *Server) save() {
	b, err := json.Marshal(s.s)
	if err == nil {
		tmp := s.savePath() + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, s.savePath())
		}
	}
	if err != nil {
		slog.Error("could not save the game", "error", err)
	}
}

// Drain records that the worker is going away. The process keeps running,
// because an exited process can no longer be suspended.
func (s *Server) Drain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.draining = true
	s.save()
	slog.Info("worker is going away, waiting to be suspended")
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	web, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err) // the embedded tree is fixed at build time
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /api/state", s.getState)
	mux.HandleFunc("POST /api/new", s.postNew)
	mux.HandleFunc("POST /api/action", s.postAction)
	mux.HandleFunc("GET /api/session", s.getSession)
	mux.HandleFunc("POST /api/session/resumed", s.postResumed)
	return harden(mux)
}

// harden sets security headers and only accepts JSON writes, which a
// cross-site form cannot send without a CORS preflight.
func harden(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		if r.Method == http.MethodPost {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				http.Error(w, "send application/json", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
		}
		next.ServeHTTP(w, r)
	})
}

type state struct {
	Rev     int         `json:"rev"`
	Best    int         `json:"best"`
	Playing bool        `json:"playing"`
	Over    bool        `json:"over"`
	Score   int         `json:"score"`
	Level   int         `json:"level"`
	Layers  int         `json:"layers"`
	TickMS  int         `json:"tickMs"`
	Drawn   int         `json:"drawn"`
	Kind    int         `json:"kind"`
	Next    int         `json:"next"`
	Cells   []game.Cell `json:"cells"`
	Piece   []game.Vec  `json:"piece"`
	Ghost   []game.Vec  `json:"ghost"`
	Shape   []game.Vec  `json:"nextShape"`
	Session session     `json:"session"`
}

type session struct {
	Actor    string    `json:"actor"`
	Started  time.Time `json:"started"`
	Handled  int       `json:"handled"`
	Draining bool      `json:"draining"`
}

func (s *Server) session() session {
	// Read the name on every call. A value cached at startup would be the
	// golden actor's name in every actor cloned from its snapshot.
	name := "local"
	if b, err := os.ReadFile(s.cfg.ActorNameFile); err == nil {
		name = strings.TrimSpace(string(b))
	}
	return session{Actor: name, Started: s.started, Handled: s.handled, Draining: s.draining}
}

func (s *Server) state() state {
	st := state{Rev: s.s.Rev, Best: s.s.Best, Session: s.session(), Cells: []game.Cell{}}
	g := s.s.Game
	if g == nil {
		return st
	}
	st.Playing, st.Over = !g.Over, g.Over
	st.Score, st.Level, st.Layers, st.TickMS = g.Score, g.Level(), g.Layers, g.TickMillis()
	st.Drawn, st.Kind, st.Next = g.Drawn, g.Current.Kind+1, g.Next+1
	st.Cells, st.Shape = g.Cells(), g.NextShape()
	if !g.Over {
		st.Piece, st.Ghost = g.Falling()
	}
	return st
}

func (s *Server) getState(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.state())
}

func (s *Server) getSession(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.session())
}

// postResumed clears the drain flag. The flag lives in memory, so it is part
// of the snapshot and would otherwise still be set on the new worker.
func (s *Server) postResumed(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.draining = false
	writeJSON(w, s.session())
}

func (s *Server) postNew(w http.ResponseWriter, _ *http.Request) {
	// Seed here, not at startup: a seed chosen at startup is captured in the
	// golden snapshot and every player would get the same pieces.
	var b [8]byte
	rand.Read(b[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	s.handled++
	s.s.Game = game.New(binary.LittleEndian.Uint64(b[:]))
	s.s.Rev++
	s.save()
	writeJSON(w, s.state())
}

// postAction applies an action if the client saw the latest revision. A retry
// after a lost response is therefore harmless: it no longer matches.
func (s *Server) postAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rev    int         `json:"rev"`
		Action game.Action `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.s.Game
	if g == nil || req.Rev != s.s.Rev {
		writeJSON(w, s.state())
		return
	}
	drawn := g.Drawn
	if err := g.Apply(req.Action); err != nil {
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	s.handled++
	s.s.Rev++
	s.s.Best = max(s.s.Best, g.Score)
	if g.Drawn != drawn { // a piece landed
		s.save()
	}
	writeJSON(w, s.state())
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("client went away", "error", err)
	}
}
