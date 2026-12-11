package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/ncruces/go-sqlite3"
)

type API struct {
	s      *Store
	mux    *http.ServeMux
	invite *setupInvite
}
type endpoint func(http.ResponseWriter, *http.Request, Identity) error

func newAPI(s *Store) *API {
	a := &API{s: s, mux: http.NewServeMux()}
	a.adminRoutes()
	a.route("/notes", map[string]endpoint{"POST": a.create, "GET": withoutBody(a.list)})
	a.route("/notes/{id}", map[string]endpoint{"GET": withoutBody(a.read), "PUT": a.replace, "DELETE": withoutBody(a.deleteNote)})
	a.route("/notes/{id}/lock", map[string]endpoint{"POST": withoutBody(a.acquire), "PUT": withoutBody(a.renew), "DELETE": withoutBody(a.release)})
	a.route("/notes/{id}/shares", map[string]endpoint{"GET": withoutBody(a.shares)})
	a.route("/notes/{id}/shares/{team}", map[string]endpoint{"PUT": a.changeShare, "DELETE": withoutBody(a.changeShare)})
	a.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, errMissing) })
	a.route("/me", map[string]endpoint{"GET": withoutBody(a.me)})
	a.route("/teams", map[string]endpoint{"GET": withoutBody(a.teams)})
	return a
}

func (a *API) route(path string, methods map[string]endpoint) {
	a.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		h, ok := methods[r.Method]
		if !ok {
			for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
				if methods[m] != nil {
					w.Header().Add("Allow", m)
				}
			}
			writeError(w, errMethod)
			return
		}
		user := r.Context().Value(identityKey{}).(Identity)
		if err := h(w, r, user); err != nil {
			writeError(w, err)
		}
	})
}

type identityKey struct{}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if serveAsset(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	if r.URL.Path == "/setup" {
		if err := a.setup(w, r); err != nil {
			writeError(w, err)
		}
		return
	}
	if r.URL.Path == "/health" {
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			writeError(w, errMethod)
			return
		}
		if err := emptyBody(r); err != nil {
			writeError(w, err)
			return
		}
		if err := a.s.pool.PingContext(r.Context()); err != nil {
			writeError(w, err)
			return
		}
		jsonResponse(w, 200, struct {
			Status string `json:"status"`
		}{"ok"})
		return
	}
	scheme, encoded, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	t, ok := decodeSecret(encoded)
	if !ok || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") {
		writeError(w, errAuth)
		return
	}
	user, err := a.s.authenticate(r.Context(), t)
	if err != nil {
		writeError(w, err)
		return
	}
	a.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, user)))
}
func withoutBody(h endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u Identity) error {
		if err := emptyBody(r); err != nil {
			return err
		}
		return h(w, r, u)
	}
}

func emptyBody(r *http.Request) error {
	n, err := io.Copy(io.Discard, r.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errSize
	}
	if n != 0 || err != nil {
		return errInput
	}
	return nil
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status, code := 500, "internal_error"
	switch {
	case errors.Is(err, errConflict):
		status, code = 409, "already_exists"
	case errors.Is(err, errInput):
		status, code = 400, "invalid_input"
	case errors.Is(err, errAuth):
		status, code = 401, "unauthorized"
		w.Header().Set("WWW-Authenticate", "Bearer")
	case errors.Is(err, errForbidden):
		status, code = 403, "forbidden"
	case errors.Is(err, errMissing):
		status, code = 404, "not_found"
	case errors.Is(err, errMethod):
		status, code = 405, "method_not_allowed"
	case errors.Is(err, errSize):
		status, code = 413, "body_too_large"
	case errors.Is(err, errLocked):
		status, code = 423, "lease_unavailable"
	case errors.Is(err, sqlite3.BUSY), errors.Is(err, sqlite3.LOCKED), errors.Is(err, driver.ErrBadConn), errors.Is(err, context.DeadlineExceeded):
		status, code = 503, "unavailable"
	}
	if status >= 500 {
		log.Printf("HTTP %d: %s", status, failureDescription(err))
	}
	jsonResponse(w, status, struct {
		Error string `json:"error"`
	}{code})
}

func (a *API) me(w http.ResponseWriter, r *http.Request, u Identity) error {
	// The browser names its intended account before accepting this credential.
	if expected := r.Header.Values("X-Expected-Email"); len(expected) != 0 {
		if len(expected) != 1 {
			return errAuth
		}
		_, domain, _ := strings.Cut(u.Email, "@")
		id, err := identity(domain, expected[0])
		if err != nil || id != u.ID {
			return errAuth
		}
	}
	teams, err := a.s.teams(r.Context(), &u.ID)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, struct {
		Identity
		Teams []Team `json:"teams"`
	}{u, teams})
	return nil
}
func (a *API) teams(w http.ResponseWriter, r *http.Request, _ Identity) error {
	teams, err := a.s.teams(r.Context(), nil)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, teams)
	return nil
}

func failureDescription(err error) string {
	var dbErr *sqlite3.Error
	if errors.As(err, &dbErr) {
		return fmt.Sprintf("database error %d", dbErr.ExtendedCode())
	}
	return fmt.Sprintf("operation failed (%T)", err)
}
