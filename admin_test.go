package main

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the trusted browser boundary, including legacy domain initialization.
func TestLocalAdministratorSetup(t *testing.T) {
	f := newFixture(t)
	existing := f.user(t, "existing")
	invite, code, err := invitation(t.Context(), f.s, f.path)
	if err != nil {
		t.Fatal(err)
	}
	f.api.invite = invite
	request := func(peer, origin, key, email string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1/setup", strings.NewReader(`{"domain":"example.org","email":"`+email+`@example.org"}`))
		r.RemoteAddr = peer
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Setup-Code", key)
		w := httptest.NewRecorder()
		f.api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("setup returned %d, want %d", w.Code, want)
		}
		return w.Body.String()
	}
	local := "127.0.0.1:4000"
	request("192.0.2.1:4000", "", code, "admin", 404)
	request(local, "https://elsewhere.test", code, "admin", 404)
	request(local, "", "wrong", "admin", 403)
	request(local, "", code, "existing", 409)
	admin := credentialFrom(t, request(local, "", code, "admin", 201))
	request(local, "", code, "new-admin", 404)
	f.s.pool.Close()
	f.open(t)
	if i, _, err := invitation(t.Context(), f.s, f.path); err != nil || i != nil {
		t.Fatal("setup reopened", err)
	}
	f.call(t, 403, "POST", "/admin/users", existing, "", `{"email":"other@example.org"}`)
	f.call(t, 201, "POST", "/notes", existing, "", noteBody)
	f.call(t, 404, "GET", "/notes/1", admin, "", "")
	old := credentialFrom(t, f.call(t, 201, "POST", "/admin/users", admin, "", `{"email":"other@example.org"}`))
	f.call(t, 403, "POST", "/admin/credentials/rotate", old, "", `{"email":"admin@example.org"}`)
	newToken := credentialFrom(t, f.call(t, 200, "POST", "/admin/credentials/rotate", admin, "", `{"email":"other@example.org"}`))
	f.call(t, 401, "GET", "/me", old, "", "")
	f.call(t, 200, "GET", "/me", newToken, "", "")
}
func credentialFrom(t *testing.T, raw string) string {
	t.Helper()
	var response struct{ Credential string }
	if err := json.Unmarshal([]byte(raw), &response); err != nil || response.Credential == "" {
		t.Fatal("missing credential")
	}
	return response.Credential
}
func TestMigrateVersionOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema, err := os.ReadFile("testdata/v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	user := newSecret()
	lock := newSecret()
	// The v1 writer persisted nine fractional digits, including trailing zeroes.
	const v1Time = "2006-01-02T15:04:05.000000000Z07:00"
	now := time.Date(2026, 4, 1, 12, 0, 0, 120000000, time.UTC)
	for _, q := range []string{"INSERT INTO organizations VALUES(1,'example.org')", "INSERT INTO teams(id,name) VALUES(2,'Editors')"} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("INSERT INTO users VALUES('ada','ada@example.org',?)", user.digest()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO notes VALUES(7,'ada','Legacy','body',?,?, 'ada',?,?)", now.Format(v1Time), now.Format(v1Time), lock.digest(), now.Add(time.Hour).Format(v1Time)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO note_shares VALUES(7,2,1); INSERT INTO team_memberships VALUES('ada',2)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := openStore(t.Context(), path, nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer s.pool.Close()
	s.now = func() time.Time { return now }
	f := fixture{s: s, api: newAPI(s)}
	if me := f.call(t, 200, "GET", "/me", user.encode(), "", ""); !strings.Contains(me, `"admin":false`) || !strings.Contains(me, "Editors") {
		t.Fatal("legacy capabilities changed")
	}
	if shares := f.call(t, 200, "GET", "/notes/7/shares", user.encode(), "", ""); !strings.Contains(shares, `"team_id":2`) {
		t.Fatal("lost grant")
	}
	if note := f.call(t, 200, "GET", "/notes/7", user.encode(), "", ""); !strings.Contains(note, "Legacy") {
		t.Fatal("lost note")
	}
	f.call(t, 200, "PUT", "/notes/7/lock", user.encode(), lock.encode(), "")
}
