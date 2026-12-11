package api

import (
	"net/http"
	"net/url"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func adminOnly(h endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u models.Identity) error {
		if !u.Admin {
			return models.ErrForbidden
		}
		return h(w, r, u)
	}
}

func credentialResponse(w http.ResponseWriter, status int, t models.Token) error {
	jsonResponse(w, status, struct {
		Credential string `json:"credential"`
	}{t.Encode()})
	return nil
}

func (a *handler) adminRoutes() {
	a.route("/admin/users", map[string]endpoint{"POST": adminOnly(a.addUser), "GET": adminOnly(withoutBody(a.users))})
	a.route("/admin/credentials/rotate", map[string]endpoint{"POST": adminOnly(a.rotate)})
	a.route("/admin/teams", map[string]endpoint{"POST": adminOnly(a.addTeam)})
	a.route("/admin/teams/{team}/members", map[string]endpoint{"PUT": adminOnly(a.member), "DELETE": adminOnly(a.member)})
	a.route("/admin/memberships", map[string]endpoint{"GET": adminOnly(withoutBody(a.memberships))})
}

func (a *handler) users(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return models.ErrInput
	}
	for key := range q {
		if key != "limit" && key != "offset" && key != "team_id" {
			return models.ErrInput
		}
	}
	page, err := parseList(r.URL.RawQuery)
	if err != nil {
		return err
	}
	users, err := a.s.Users(r.Context(), page.Team, page.Limit, page.Offset)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, users)
	return nil
}

func (a *handler) addUser(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	var in struct {
		Email string `json:"email"`
		Admin bool   `json:"admin"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.CreateUser(r.Context(), in.Email, in.Admin)
	if err != nil {
		return err
	}
	return credentialResponse(w, 201, t)
}

type emailInput struct {
	Email string `json:"email"`
}

func (a *handler) rotate(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	var in emailInput
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.RotateCredential(r.Context(), in.Email)
	if err != nil {
		return err
	}
	return credentialResponse(w, 200, t)
}

func (a *handler) addTeam(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.CreateTeam(r.Context(), in.Name)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, t)
	return nil
}

func (a *handler) member(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	id, err := models.ParsePositiveID(r.PathValue("team"))
	if err != nil {
		return err
	}
	var in emailInput
	if err := body(r, &in); err != nil {
		return err
	}
	if err := a.s.SetMembership(r.Context(), in.Email, models.TeamID(id), r.Method == "PUT"); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *handler) memberships(w http.ResponseWriter, r *http.Request, _ models.Identity) error {
	teams, err := a.s.Memberships(r.Context(), r.URL.Query().Get("email"))
	if err != nil {
		return err
	}
	jsonResponse(w, 200, teams)
	return nil
}
