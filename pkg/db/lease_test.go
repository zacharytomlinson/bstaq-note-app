package db_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

type acquiredResponse struct {
	Note      models.Note
	Token     string
	ExpiresAt time.Time `json:"expires_at"`
}

func (f *fixture) acquireNote(t *testing.T, id, user string) acquiredResponse {
	t.Helper()
	raw := f.call(t, 201, "POST", "/notes/"+id+"/lock", user, "", "")
	var a acquiredResponse
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	if _, ok := models.DecodeToken(a.Token); !ok || a.ExpiresAt.IsZero() {
		t.Fatal("invalid acquisition response")
	}
	return a
}

func TestLeaseLifecycle(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	eve := f.user(t, "eve")
	team := f.team(t, "Review", "bob")
	path := "/notes/1"
	lock := path + "/lock"
	share := path + "/shares/" + team
	initial := f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 200, "PUT", share, alice, "", `{"can_edit":false}`)
	f.call(t, 403, "POST", lock, bob, "", "")
	f.call(t, 404, "POST", lock, eve, "", "")
	f.call(t, 200, "PUT", share, alice, "", `{"can_edit":true}`)
	f.call(t, 423, "PUT", path, bob, "", noteBody)
	first := f.acquireNote(t, "1", bob)
	f.call(t, 423, "POST", lock, bob, "", "")
	f.call(t, 423, "POST", lock, alice, "", "")
	f.call(t, 423, "DELETE", path, alice, "", "")
	f.call(t, 403, "DELETE", path, bob, "", "")
	f.call(t, 423, "PUT", path, alice, first.Token, noteBody)
	f.call(t, 423, "PUT", lock, bob, models.NewToken().Encode(), "")
	f.now = f.now.Add(time.Minute)
	r := f.call(t, 200, "PUT", lock, bob, first.Token, "")
	if strings.Contains(r, first.Token) {
		t.Fatal("renewal exposed token")
	}
	if got := f.call(t, 200, "GET", path, bob, "", ""); got != initial {
		t.Fatalf("lease or sharing altered retrieved note: %s", got)
	}
	f.now = first.ExpiresAt
	updated := f.call(t, 200, "PUT", path, bob, first.Token, `{"title":"Edited","content":""}`)
	if !strings.Contains(updated, "\"updated_at\":\""+f.now.Format(time.RFC3339)+"\"") {
		t.Fatal(updated)
	}
	f.call(t, 204, "DELETE", lock, bob, first.Token, "")
	second := f.acquireNote(t, "1", bob)
	if second.Note.Title != "Edited" || second.Note.Content != "" || second.Token == first.Token {
		t.Fatal("stale snapshot or repeated token")
	}
	f.call(t, 423, "PUT", path, bob, first.Token, noteBody)
	f.call(t, 423, "PUT", lock, bob, first.Token, "")
	f.call(t, 423, "DELETE", lock, bob, first.Token, "")
	f.s.Close()
	f.open(t)
	f.call(t, 423, "POST", lock, alice, "", "")
	f.call(t, 200, "PUT", lock, bob, second.Token, "")
	f.call(t, 204, "DELETE", share, alice, "", "")
	f.call(t, 404, "PUT", path, bob, second.Token, noteBody)
	f.call(t, 404, "PUT", lock, bob, second.Token, "")
	f.call(t, 404, "DELETE", lock, eve, second.Token, "")
	f.call(t, 204, "DELETE", lock, bob, second.Token, "")
	last := f.acquireNote(t, "1", alice)
	f.now = last.ExpiresAt
	f.call(t, 423, "PUT", path, alice, last.Token, noteBody)
	f.call(t, 423, "PUT", lock, alice, last.Token, "")
	f.call(t, 423, "DELETE", lock, alice, last.Token, "")
	final := f.acquireNote(t, "1", alice)
	if final.Token == last.Token {
		t.Fatal("reused expired token")
	}
	f.now = final.ExpiresAt
	f.call(t, 204, "DELETE", path, alice, "", "")
	f.call(t, 404, "GET", path, alice, "", "")
}
