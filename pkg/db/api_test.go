package db_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/api"
	"github.com/zacharytomlinson/bstaq-note-app/pkg/db"
)

const fixtureLease = 15 * time.Minute

type fixture struct {
	s    *db.Store
	api  http.Handler
	path string
	now  time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{path: filepath.Join(t.TempDir(), "notes.db"), now: time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)}
	f.open(t)
	t.Cleanup(func() { f.s.Close() })
	return f
}

func (f *fixture) open(t *testing.T) {
	t.Helper()
	s, err := db.Open(t.Context(), f.path, new("example.org"), fixtureLease)
	if err != nil {
		t.Fatal(err)
	}
	s.SetTestClock(func() time.Time { return f.now })
	f.s = s
	f.api = api.New(s, nil)
}

func (f *fixture) user(t *testing.T, local string) string {
	t.Helper()
	v, err := f.s.CreateUser(t.Context(), local+"@example.org", false)
	if err != nil {
		t.Fatal(err)
	}
	return v.Encode()
}

func (f *fixture) team(t *testing.T, name, member string) string {
	t.Helper()
	v, err := f.s.CreateTeam(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.SetMembership(t.Context(), member+"@example.org", v.ID, true); err != nil {
		t.Fatal(err)
	}
	return strconv.FormatInt(int64(v.ID), 10)
}

func (f *fixture) request(ctx context.Context, method, path, token, lease, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if lease != "" {
		r.Header.Set("X-Edit-Token", lease)
	}
	w := httptest.NewRecorder()
	f.api.ServeHTTP(w, r)
	return w
}

func (f *fixture) call(t *testing.T, want int, method, path, token, lease, body string) string {
	t.Helper()
	w := f.request(t.Context(), method, path, token, lease, body)
	if w.Code != want {
		t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body.String(), want)
	}
	if want != http.StatusNoContent && !json.Valid(w.Body.Bytes()) {
		t.Fatalf("invalid JSON from %s %s", method, path)
	}
	return w.Body.String()
}

const noteBody = `{"title":"First","content":"private"}`

func TestSharingAndIdentity(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "Alice+Work")
	bob := f.user(t, "bob")
	eve := f.user(t, "eve")
	team := f.team(t, "Design", "bob")
	f.call(t, 401, "GET", "/me", "", "", "")
	f.call(t, 401, "GET", "/me", "invalid", "", "")
	if response := f.call(t, 200, "GET", "/me", alice, "", ""); !strings.Contains(response, "alice+work@example.org") {
		t.Fatal(response)
	}
	f.call(t, 400, "POST", "/notes", alice, "", `{"owner_id":"eve","title":"x","content":""}`)
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 404, "GET", "/notes/1", bob, "", "")
	f.call(t, 200, "PUT", "/notes/1/shares/"+team, alice, "", `{"can_edit":false}`)
	f.call(t, 200, "GET", "/notes/1", bob, "", "")
	f.call(t, 403, "GET", "/notes/1/shares", bob, "", "")
	f.call(t, 403, "PUT", "/notes/1/shares/"+team, bob, "", `{"can_edit":true}`)
	if r := f.call(t, 200, "GET", "/notes?team_id="+team, eve, "", ""); strings.TrimSpace(r) != "[]" {
		t.Fatal(r)
	}
	f.call(t, 204, "DELETE", "/notes/1/shares/"+team, alice, "", "")
	f.call(t, 404, "GET", "/notes/1", bob, "", "")
}
