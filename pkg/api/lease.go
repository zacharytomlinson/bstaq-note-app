package api

import (
	"net/http"
	"time"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func editToken(r *http.Request) *models.Digest {
	if len(r.Header.Values("X-Edit-Token")) != 1 {
		return nil
	}
	raw, ok := models.DecodeToken(r.Header.Get("X-Edit-Token"))
	if !ok {
		return nil
	}
	h := raw.Digest()
	return &h
}

type acquiredResponse struct {
	Note      models.Note `json:"note"`
	Token     string      `json:"token"`
	ExpiresAt time.Time   `json:"expires_at"`
}

func (a *handler) acquire(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	result, err := a.s.Acquire(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, acquiredResponse{result.Note, result.Token.Encode(), result.ExpiresAt})
	return nil
}

func (a *handler) renew(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	exp, err := a.s.Renew(r.Context(), u.ID, id, editToken(r))
	if err != nil {
		return err
	}
	jsonResponse(w, 200, struct {
		ExpiresAt time.Time `json:"expires_at"`
	}{exp})
	return nil
}

func (a *handler) release(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	if err = a.s.Release(r.Context(), u.ID, id, editToken(r)); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (a *handler) replace(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	t, err := noteText(r)
	if err != nil {
		return err
	}
	n, err := a.s.Replace(r.Context(), u.ID, id, editToken(r), t)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, n)
	return nil
}

func (a *handler) deleteNote(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	if err = a.s.DeleteNote(r.Context(), u.ID, id); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
