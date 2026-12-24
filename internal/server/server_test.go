package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newServer(t *testing.T, dir string) *Server {
	t.Helper()
	s, err := New(Config{DataDir: dir, ActorNameFile: filepath.Join(dir, "actor-name")})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func call(t *testing.T, s *Server, method, path, body string, want int) state {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	var st state
	if want == http.StatusOK && strings.HasPrefix(path, "/api") {
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func act(t *testing.T, s *Server, rev int, a string) state {
	t.Helper()
	return call(t, s, "POST", "/api/action", fmt.Sprintf(`{"rev":%d,"action":%q}`, rev, a), 200)
}

func TestRetriedActionAppliesOnce(t *testing.T) {
	s := newServer(t, t.TempDir())
	st := call(t, s, "POST", "/api/new", "{}", 200)
	first := act(t, s, st.Rev, "drop")
	again := act(t, s, st.Rev, "drop")
	if first.Rev != again.Rev || first.Score != again.Score || len(again.Cells) != 4 {
		t.Fatalf("retry changed the game: %+v then %+v", first, again)
	}
}

// Models a cold boot: the memory is gone and only the volume is left.
func TestColdBootContinuesFromVolume(t *testing.T) {
	dir := t.TempDir()
	s := newServer(t, dir)
	st := call(t, s, "POST", "/api/new", "{}", 200)
	for range 3 {
		st = act(t, s, st.Rev, "drop")
	}
	got := call(t, newServer(t, dir), "GET", "/api/state", "", 200)
	if got.Score != st.Score || got.Best != st.Best || got.Next != st.Next || len(got.Cells) != len(st.Cells) || !got.Playing {
		t.Fatalf("got %+v, want %+v", got, st)
	}
}

func TestCorruptSaveStillBoots(t *testing.T) {
	for _, body := range []string{"{", `{"game":{}}`, "null"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "save.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if st := call(t, newServer(t, dir), "GET", "/api/state", "", 200); st.Playing {
			t.Fatalf("%q produced a game", body)
		}
	}
}

func TestStartupHoldsNoIdentityOrSeed(t *testing.T) {
	dir := t.TempDir()
	s := newServer(t, dir)
	if st := call(t, s, "GET", "/api/state", "", 200); st.Playing || st.Session.Actor != "local" {
		t.Fatalf("startup state would be shared by every clone: %+v", st)
	}
	// The name file changes under a running process, as after a clone.
	if err := os.WriteFile(filepath.Join(dir, "actor-name"), []byte("player-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := call(t, s, "GET", "/api/state", "", 200); st.Session.Actor != "player-1" {
		t.Fatalf("actor = %q", st.Session.Actor)
	}
}

func TestDrainIsClearedAfterResume(t *testing.T) {
	s := newServer(t, t.TempDir())
	s.Drain()
	if !call(t, s, "GET", "/api/state", "", 200).Session.Draining {
		t.Fatal("not draining")
	}
	call(t, s, "POST", "/api/session/resumed", "{}", 200)
	if call(t, s, "GET", "/api/state", "", 200).Session.Draining {
		t.Fatal("still draining")
	}
}

func TestRejectsBadInput(t *testing.T) {
	s := newServer(t, t.TempDir())
	st := call(t, s, "POST", "/api/new", "{}", 200)
	call(t, s, "POST", "/api/action", "nope", 400)
	call(t, s, "POST", "/api/action", fmt.Sprintf(`{"rev":%d,"action":"fly"}`, st.Rev), 400)
	r := httptest.NewRequest("POST", "/api/new", strings.NewReader("a=b"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", w.Code)
	}
	call(t, s, "GET", "/readyz", "", 200)
}
