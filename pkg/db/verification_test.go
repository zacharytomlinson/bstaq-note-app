package db_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/db"
	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func TestDomainRotationAndStorage(t *testing.T) {
	f := newFixture(t)
	for _, email := range []string{"outside@sub.example.org", "outside@example.org.evil", "foo@@example.org", "a..b@example.org", "é@example.org", "a@Ｅxample.org"} {
		if _, err := f.s.CreateUser(t.Context(), email, false); !errors.Is(err, models.ErrInput) {
			t.Fatalf("%q: %v", email, err)
		}
	}
	if other, err := db.Open(t.Context(), f.path, new("other.org"), time.Minute); err == nil {
		other.Close()
		t.Fatal("conflicting startup succeeded")
	}
	old := f.user(t, "A.b+TAG")
	now, err := f.s.RotateCredential(t.Context(), "a.B+tAg@EXAMPLE.ORG")
	if err != nil {
		t.Fatal(err)
	}
	f.call(t, 401, "GET", "/me", old, "", "")
	me := f.call(t, 200, "GET", "/me", now.Encode(), "", "")
	if !strings.Contains(me, "a.b+tag@example.org") {
		t.Fatal(me)
	}
	// Force subsequent operations to open fresh connections.
	f.s.TestPool().SetMaxIdleConns(0)
	f.call(t, 201, "POST", "/notes", now.Encode(), "", noteBody)
	lease := f.acquireNote(t, "1", now.Encode())
	var storedCred, storedLease []byte
	var credType, leaseType string
	err = f.s.TestPool().QueryRow("SELECT typeof(credential_hash),credential_hash,typeof(lock_token_hash),lock_token_hash FROM users JOIN notes ON owner_id=users.id").Scan(&credType, &storedCred, &leaseType, &storedLease)
	if err != nil {
		t.Fatal(err)
	}
	credentialHash := now.Digest()
	plain, _ := models.DecodeToken(lease.Token)
	leaseHash := plain.Digest()
	if credType != "blob" || leaseType != "blob" || !bytes.Equal(storedCred, credentialHash[:]) || !bytes.Equal(storedLease, leaseHash[:]) {
		t.Fatal("invalid persisted digest")
	}
	for _, path := range []string{"/me", "/teams", "/notes", "/notes/1", "/notes/1/shares"} {
		r := f.call(t, 200, "GET", path, now.Encode(), "", "")
		for _, sensitive := range []string{"hash", "token", "lock_", now.Encode(), lease.Token} {
			if strings.Contains(r, sensitive) {
				t.Fatalf("private field in %s", path)
			}
		}
	}
	if _, err := f.s.TestPool().Exec("UPDATE notes SET lock_owner_id=NULL"); !errors.Is(err, sqlite3.CONSTRAINT_CHECK) {
		t.Fatalf("partial lease: %v", err)
	}
	f.call(t, 204, "DELETE", "/notes/1/lock", now.Encode(), lease.Token, "")
	f.call(t, 404, "PUT", "/notes/1/shares/1000", now.Encode(), "", `{"can_edit":true}`)
	team := f.team(t, "Alpha", "A.b+TAG")
	f.call(t, 200, "PUT", "/notes/1/shares/"+team, now.Encode(), "", `{"can_edit":true}`)
	f.call(t, 204, "DELETE", "/notes/1", now.Encode(), "", "")
	var n int
	if err = f.s.TestPool().QueryRow("SELECT count(*) FROM note_shares").Scan(&n); err != nil || n != 0 {
		t.Fatalf("orphan shares %d, err %v", n, err)
	}
}

func TestAdditiveGrantsAndOrdering(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	bob := f.user(t, "bob")
	one := f.team(t, "Readers", "bob")
	two := f.team(t, "Editors", "bob")
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 201, "POST", "/notes", bob, "", noteBody)
	f.now = f.now.Add(time.Nanosecond)
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 200, "PUT", "/notes/1/shares/"+one, alice, "", `{"can_edit":false}`)
	f.call(t, 200, "PUT", "/notes/1/shares/"+two, alice, "", `{"can_edit":true}`)
	f.call(t, 200, "PUT", "/notes/3/shares/"+one, alice, "", `{"can_edit":false}`)
	assertList := func(query string, ids ...models.NoteID) {
		t.Helper()
		r := f.call(t, 200, "GET", "/notes"+query, bob, "", "")
		var notes []models.Note
		if err := json.Unmarshal([]byte(r), &notes); err != nil {
			t.Fatal(err)
		}
		var got []models.NoteID
		for _, n := range notes {
			got = append(got, n.ID)
		}
		if !slices.Equal(got, ids) {
			t.Fatalf("list %q got %v want %v", query, got, ids)
		}
	}
	assertList("", 3, 1, 2)
	assertList("?sort=created_at&order=asc", 1, 2, 3)
	assertList("?limit=1&offset=1", 1)
	assertList("?offset=100000")
	assertList("?team_id="+one, 3, 1)
	assertList("?owned_only=true", 2)
	assertList("?team_id=" + one + "&owned_only=true")
	lease := f.acquireNote(t, "1", bob)
	f.now = f.now.Add(time.Minute)
	f.call(t, 200, "PUT", "/notes/1", bob, lease.Token, noteBody)
	assertList("", 1, 3, 2)
	assertList("?sort=created_at&order=desc", 3, 1, 2)
	id, _ := models.ParsePositiveID(two)
	if err := f.s.SetMembership(t.Context(), "bob@example.org", models.TeamID(id), false); err != nil {
		t.Fatal(err)
	}
	f.call(t, 200, "GET", "/notes/1", bob, "", "")
	f.call(t, 403, "PUT", "/notes/1", bob, lease.Token, noteBody)
	f.call(t, 403, "PUT", "/notes/1/lock", bob, lease.Token, "")
	f.call(t, 204, "DELETE", "/notes/1/lock", bob, lease.Token, "")
	f.call(t, 403, "POST", "/notes/1/lock", bob, "", "")
}

func TestInvalidInputAndRollback(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	f.call(t, 200, "GET", "/health", "", "", "")
	f.call(t, 405, "PATCH", "/notes", alice, "", "")
	f.call(t, 404, "GET", "/unknown", alice, "", "")
	for _, id := range []string{"zero", "-1", "0", "01", "9223372036854775808"} {
		f.call(t, 400, "GET", "/notes/"+id, alice, "", "")
	}
	for _, q := range []string{"sort=title", "order=other", "team_id=-1", "owned_only=1", "limit=0", "limit=101", "offset=-1", "offset=100001", "limit=1&limit=2", "x=1", "limit=%FF"} {
		f.call(t, 400, "GET", "/notes?"+q, alice, "", "")
	}
	initial := f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 400, "POST", "/notes/1/lock", alice, "", `{"lock_owner_id":"someone"}`)
	f.call(t, 413, "POST", "/notes/1/lock", alice, "", strings.Repeat("x", (128<<10)+1))
	lease := f.acquireNote(t, "1", alice)
	for _, body := range []string{`{}`, `{"content":"x"}`, `null`, noteBody + " {}", `{"title":"x","content":null}`, `{"title":" ","content":""}`, `{"title":"x","content":"","updated_at":"x"}`,
		`{"title":"` + strings.Repeat("é", 101) + `","content":""}`, `{"title":"x","content":"` + strings.Repeat("a", (64<<10)+1) + `"}`} {
		f.call(t, 400, "PUT", "/notes/1", alice, lease.Token, body)
	}
	f.call(t, 413, "PUT", "/notes/1", alice, lease.Token, strings.Repeat(" ", (128<<10)+1))
	if r := f.call(t, 200, "GET", "/notes/1", alice, "", ""); r != initial {
		t.Fatal("invalid body altered note")
	}
	if _, err := f.s.TestPool().Exec("CREATE TRIGGER reject_note BEFORE UPDATE ON notes BEGIN SELECT RAISE(ABORT,'private diagnostic'); END"); err != nil {
		t.Fatal(err)
	}
	var diagnostic bytes.Buffer
	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	log.SetOutput(&diagnostic)
	if r := f.call(t, 500, "PUT", "/notes/1", alice, lease.Token, `{"title":"rejected","content":"change"}`); strings.Contains(r, "diagnostic") {
		t.Fatal("storage error leaked")
	}
	if !strings.Contains(diagnostic.String(), "HTTP 500: database error") || strings.Contains(diagnostic.String(), "private diagnostic") {
		t.Fatal("unexpected failure diagnostic")
	}
	if r := f.call(t, 200, "GET", "/notes/1", alice, "", ""); r != initial {
		t.Fatal("failed update altered note")
	}
}

func TestSimultaneousAcquisition(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	second, err := db.Open(t.Context(), f.path, new("example.org"), fixtureLease)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	second.SetTestClock(func() time.Time { return f.now })
	const count = 12
	start := make(chan struct{})
	results := make(chan error, count)
	var ready sync.WaitGroup
	ready.Add(count)
	for i := range count {
		store := []*db.Store{f.s, second}[i%2]
		go func() { ready.Done(); <-start; _, err := store.Acquire(t.Context(), "alice", 1); results <- err }()
	}
	ready.Wait()
	close(start)
	wins := 0
	for range count {
		switch err := <-results; {
		case err == nil:
			wins++
		case errors.Is(err, models.ErrLocked):
		default:
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d successful acquisitions", wins)
	}
	f.acquireNote(t, "2", alice)
	f.call(t, 200, "GET", "/notes/1", alice, "", "")
}

func TestClockAfterSerialization(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	first := f.acquireNote(t, "1", alice)
	var ns atomic.Int64
	ns.Store(f.now.UnixNano())
	f.s.SetTestClock(func() time.Time { return time.Unix(0, ns.Load()) })
	c, err := f.s.TestPool().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	waiters := f.s.TestPool().Stats().WaitCount
	token, _ := models.DecodeToken(first.Token)
	hash := token.Digest()
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		_, err := f.s.Replace(ctx, "alice", 1, &hash, models.Text{Title: "late", Content: "write"})
		done <- err
	}()
	for f.s.TestPool().Stats().WaitCount == waiters {
		if ctx.Err() != nil {
			t.Fatal("writer never queued")
		}
		runtime.Gosched()
	}
	ns.Store(first.ExpiresAt.UnixNano())
	c.Close()
	if err := <-done; !errors.Is(err, models.ErrLocked) {
		t.Fatalf("queued expired write: %v", err)
	}
}

func TestBusyDatabase(t *testing.T) {
	f := newFixture(t)
	alice := f.user(t, "alice")
	f.call(t, 201, "POST", "/notes", alice, "", noteBody)
	other, err := db.Open(t.Context(), f.path, new("example.org"), fixtureLease)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.TestPool().BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := f.s.TestPool().Exec("PRAGMA busy_timeout(1)"); err != nil {
		t.Fatal(err)
	}
	f.call(t, 503, "POST", "/notes/1/lock", alice, "", "")
}
