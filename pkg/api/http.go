package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/db"
	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

type handler struct {
	s      *db.Store
	mux    *http.ServeMux
	invite *SetupInvite
}

var errMethod = errors.New("unsupported method")
var errSize = errors.New("request body too large")

type endpoint func(http.ResponseWriter, *http.Request, models.Identity) error

// New serves the embedded client and the REST API using the caller-owned store.
func New(s *db.Store, invite *SetupInvite) http.Handler {
	a := &handler{s: s, invite: invite, mux: http.NewServeMux()}
	a.adminRoutes()
	a.route("/notes", map[string]endpoint{"POST": a.create, "GET": withoutBody(a.list)})
	a.route("/notes/{id}", map[string]endpoint{"GET": withoutBody(a.read), "PUT": a.replace, "DELETE": withoutBody(a.deleteNote)})
	a.route("/notes/{id}/lock", map[string]endpoint{"POST": withoutBody(a.acquire), "PUT": withoutBody(a.renew), "DELETE": withoutBody(a.release)})
	a.route("/notes/{id}/shares", map[string]endpoint{"GET": withoutBody(a.shares)})
	a.route("/notes/{id}/shares/{team}", map[string]endpoint{"PUT": a.changeShare, "DELETE": withoutBody(a.changeShare)})
	a.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, models.ErrMissing) })
	a.route("/me", map[string]endpoint{"GET": withoutBody(a.me)})
	a.route("/teams", map[string]endpoint{"GET": withoutBody(a.teams)})
	return a
}

func (a *handler) route(path string, methods map[string]endpoint) {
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
		user := r.Context().Value(identityKey{}).(models.Identity)
		if err := h(w, r, user); err != nil {
			writeError(w, err)
		}
	})
}

type identityKey struct{}

func (a *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		if err := a.s.Ping(r.Context()); err != nil {
			writeError(w, err)
			return
		}
		jsonResponse(w, 200, struct {
			Status string `json:"status"`
		}{"ok"})
		return
	}
	scheme, encoded, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	t, ok := models.DecodeToken(encoded)
	if !ok || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") {
		writeError(w, models.ErrAuth)
		return
	}
	user, err := a.s.Authenticate(r.Context(), t)
	if err != nil {
		writeError(w, err)
		return
	}
	a.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, user)))
}

func withoutBody(h endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u models.Identity) error {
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
		return models.ErrInput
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
	case errors.Is(err, models.ErrConflict):
		status, code = 409, "already_exists"
	case errors.Is(err, models.ErrInput):
		status, code = 400, "invalid_input"
	case errors.Is(err, models.ErrAuth):
		status, code = 401, "unauthorized"
		w.Header().Set("WWW-Authenticate", "Bearer")
	case errors.Is(err, models.ErrForbidden):
		status, code = 403, "forbidden"
	case errors.Is(err, models.ErrMissing):
		status, code = 404, "not_found"
	case errors.Is(err, errMethod):
		status, code = 405, "method_not_allowed"
	case errors.Is(err, errSize):
		status, code = 413, "body_too_large"
	case errors.Is(err, models.ErrLocked):
		status, code = 423, "lease_unavailable"
	case db.IsUnavailable(err):
		status, code = 503, "unavailable"
	}
	if status >= 500 {
		log.Printf("HTTP %d: %s", status, db.FailureDescription(err))
	}
	jsonResponse(w, status, struct {
		Error string `json:"error"`
	}{code})
}

func (a *handler) me(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	// The browser names its intended account before accepting this credential.
	if expected := r.Header.Values("X-Expected-Email"); len(expected) != 0 {
		if len(expected) != 1 {
			return models.ErrAuth
		}
		_, domain, _ := strings.Cut(u.Email, "@")
		id, err := models.ParseUserID(domain, expected[0])
		if err != nil || id != u.ID {
			return models.ErrAuth
		}
	}
	teams, err := a.s.Teams(r.Context(), &u.ID)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, struct {
		models.Identity
		Teams []models.Team `json:"teams"`
	}{u, teams})
	return nil
}

func (a *handler) teams(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	teams, err := a.s.Teams(r.Context(), nil)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, teams)
	return nil
}
