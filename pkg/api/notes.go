package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/db"
	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

const maxRequestBytes = 128 << 10

func body(r *http.Request, v any) error {
	raw, err := io.ReadAll(r.Body)
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		return errSize
	}
	if err != nil || !utf8.Valid(raw) {
		return models.ErrInput
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return models.ErrInput
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return models.ErrInput
	}
	return nil
}

func noteText(r *http.Request) (models.Text, error) {
	var in struct {
		Title   *string `json:"title"`
		Content *string `json:"content"`
	}
	if err := body(r, &in); err != nil {
		return models.Text{}, err
	}
	if in.Title == nil || in.Content == nil {
		return models.Text{}, models.ErrInput
	}
	t := models.Text{Title: *in.Title, Content: *in.Content}
	if !t.Valid() {
		return models.Text{}, models.ErrInput
	}
	return t, nil
}

func noteID(r *http.Request) (models.NoteID, error) {
	id, err := models.ParsePositiveID(r.PathValue("id"))
	return models.NoteID(id), err
}

func (a *handler) create(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	t, err := noteText(r)
	if err != nil {
		return err
	}
	n, err := a.s.CreateNote(r.Context(), u.ID, t)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, n)
	return nil
}

func (a *handler) read(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	n, err := a.s.ReadNote(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, n)
	return nil
}

func parseList(raw string) (db.NoteListOptions, error) {
	opts := db.NoteListOptions{Limit: 50}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return opts, models.ErrInput
	}
	for key, values := range q {
		if len(values) != 1 {
			return opts, models.ErrInput
		}
		v := values[0]
		switch key {
		case "team_id":
			id, err := models.ParsePositiveID(v)
			if err != nil {
				return opts, models.ErrInput
			}
			team := models.TeamID(id)
			opts.Team = &team
		case "owned_only":
			switch v {
			case "true":
				opts.Owned = true
			case "false":
			default:
				return opts, models.ErrInput
			}
		case "sort":
			switch v {
			case "created_at":
				opts.Sort = db.ByCreated
			case "updated_at":
			default:
				return opts, models.ErrInput
			}
		case "order":
			switch v {
			case "asc":
				opts.Asc = true
			case "desc":
			default:
				return opts, models.ErrInput
			}
		case "limit", "offset":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return opts, models.ErrInput
			}
			if key == "limit" {
				if n < 1 || n > 100 {
					return opts, models.ErrInput
				}
				opts.Limit = int(n)
			} else {
				if n > 100000 {
					return opts, models.ErrInput
				}
				opts.Offset = int(n)
			}
		default:
			return opts, models.ErrInput
		}
	}
	return opts, nil
}

func (a *handler) list(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	o, err := parseList(r.URL.RawQuery)
	if err != nil {
		return err
	}
	notes, err := a.s.ListNotes(r.Context(), u.ID, o)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, notes)
	return nil
}

func (a *handler) shares(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	shares, err := a.s.Shares(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, shares)
	return nil
}

func (a *handler) changeShare(w http.ResponseWriter, r *http.Request, u models.Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	tid, err := models.ParsePositiveID(r.PathValue("team"))
	if err != nil {
		return err
	}
	var in struct {
		CanEdit *bool `json:"can_edit"`
	}
	if r.Method == "PUT" {
		if err := body(r, &in); err != nil {
			return err
		}
		if in.CanEdit == nil {
			return models.ErrInput
		}
	}
	if err := a.s.SetShare(r.Context(), u.ID, id, models.TeamID(tid), in.CanEdit); err != nil {
		return err
	}
	if in.CanEdit == nil {
		w.WriteHeader(204)
	} else {
		jsonResponse(w, 200, models.NoteShare{NoteID: id, TeamID: models.TeamID(tid), CanEdit: *in.CanEdit})
	}
	return nil
}
