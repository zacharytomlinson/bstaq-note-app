package main

import (
	"net/http"
	"time"
)

func editToken(r *http.Request) *Digest {
	if len(r.Header.Values("X-Edit-Token")) != 1 {
		return nil
	}
	raw, ok := decodeSecret(r.Header.Get("X-Edit-Token"))
	if !ok {
		return nil
	}
	h := raw.digest()
	return &h
}

type acquiredResponse struct {
	Note      Note      `json:"note"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (a *API) acquire(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	result, err := a.s.acquire(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, acquiredResponse{result.Note, result.Token.encode(), result.ExpiresAt})
	return nil
}
func (a *API) renew(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	exp, err := a.s.renew(r.Context(), u.ID, id, editToken(r))
	if err != nil {
		return err
	}
	jsonResponse(w, 200, struct {
		ExpiresAt time.Time `json:"expires_at"`
	}{exp})
	return nil
}
func (a *API) release(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	if err = a.s.release(r.Context(), u.ID, id, editToken(r)); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
func (a *API) replace(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	t, err := noteText(w, r)
	if err != nil {
		return err
	}
	n, err := a.s.replace(r.Context(), u.ID, id, editToken(r), t)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, n)
	return nil
}
func (a *API) deleteNote(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	if err = a.s.deleteNote(r.Context(), u.ID, id); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
