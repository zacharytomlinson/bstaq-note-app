package main

import (
	"net/http"
	"net/url"
)

func adminOnly(h endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u Identity) error {
		if !u.Admin {
			return errForbidden
		}
		return h(w, r, u)
	}
}
func credentialResponse(w http.ResponseWriter, status int, t secret) error {
	jsonResponse(w, status, struct {
		Credential string `json:"credential"`
	}{t.encode()})
	return nil
}
func (a *API) adminRoutes() {
	a.route("/admin/users", map[string]endpoint{"POST": adminOnly(a.addUser), "GET": adminOnly(withoutBody(a.users))})
	a.route("/admin/credentials/rotate", map[string]endpoint{"POST": adminOnly(a.rotate)})
	a.route("/admin/teams", map[string]endpoint{"POST": adminOnly(a.addTeam)})
	a.route("/admin/teams/{team}/members", map[string]endpoint{"PUT": adminOnly(a.member), "DELETE": adminOnly(a.member)})
	a.route("/admin/memberships", map[string]endpoint{"GET": adminOnly(withoutBody(a.memberships))})
}
func (a *API) users(w http.ResponseWriter, r *http.Request, _ Identity) error {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return errInput
	}
	for key := range q {
		if key != "limit" && key != "offset" && key != "team_id" {
			return errInput
		}
	}
	page, err := parseList(r.URL.RawQuery)
	if err != nil {
		return err
	}
	users := []Identity{}
	query := a.s.db.WithContext(r.Context()).Model(&User{}).Select("users.id", "users.email", "users.admin")
	if page.Team != nil {
		query = query.Joins("JOIN team_memberships m ON m.user_id = users.id AND m.team_id = ?", *page.Team)
	}
	err = query.Order("users.id").Limit(page.Limit).Offset(page.Offset).Find(&users).Error
	if err != nil {
		return err
	}
	jsonResponse(w, 200, users)
	return nil
}
func (a *API) addUser(w http.ResponseWriter, r *http.Request, _ Identity) error {
	var in struct {
		Email string `json:"email"`
		Admin bool   `json:"admin"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.createUser(r.Context(), in.Email, in.Admin)
	if err != nil {
		return err
	}
	return credentialResponse(w, 201, t)
}

type emailInput struct {
	Email string `json:"email"`
}

func (a *API) rotate(w http.ResponseWriter, r *http.Request, _ Identity) error {
	var in emailInput
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.rotateCredential(r.Context(), in.Email)
	if err != nil {
		return err
	}
	return credentialResponse(w, 200, t)
}
func (a *API) addTeam(w http.ResponseWriter, r *http.Request, _ Identity) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	t, err := a.s.createTeam(r.Context(), in.Name)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, t)
	return nil
}
func (a *API) member(w http.ResponseWriter, r *http.Request, _ Identity) error {
	id, err := positiveID(r.PathValue("team"))
	if err != nil {
		return err
	}
	var in emailInput
	if err := body(r, &in); err != nil {
		return err
	}
	if err := a.s.membership(r.Context(), in.Email, TeamID(id), r.Method == "PUT"); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *API) memberships(w http.ResponseWriter, r *http.Request, _ Identity) error {
	id, err := a.s.userID(r.Context(), r.URL.Query().Get("email"))
	if err != nil {
		return err
	}
	teams, err := a.s.teams(r.Context(), &id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, teams)
	return nil
}
