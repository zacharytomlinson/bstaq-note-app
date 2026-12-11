package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"
)

const maxRequestBytes = 128 << 10

func body(w http.ResponseWriter, r *http.Request, v any) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		return errSize
	}
	if err != nil || !utf8.Valid(raw) {
		return errInput
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errInput
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errInput
	}
	return nil
}
func noteText(w http.ResponseWriter, r *http.Request) (Text, error) {
	var in struct {
		Title   *string `json:"title"`
		Content *string `json:"content"`
	}
	if err := body(w, r, &in); err != nil {
		return Text{}, err
	}
	if in.Title == nil || in.Content == nil {
		return Text{}, errInput
	}
	t := Text{*in.Title, *in.Content}
	if !t.valid() {
		return Text{}, errInput
	}
	return t, nil
}
func noteID(r *http.Request) (NoteID, error) {
	id, err := positiveID(r.PathValue("id"))
	return NoteID(id), err
}

func (a *API) create(w http.ResponseWriter, r *http.Request, u Identity) error {
	t, err := noteText(w, r)
	if err != nil {
		return err
	}
	n, err := a.s.createNote(r.Context(), u.ID, t)
	if err != nil {
		return err
	}
	jsonResponse(w, 201, n)
	return nil
}
func (a *API) read(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	n, err := a.s.read(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, n)
	return nil
}

func parseList(raw string) (listOptions, error) {
	opts := listOptions{Limit: 50}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return opts, errInput
	}
	for key, values := range q {
		if len(values) != 1 {
			return opts, errInput
		}
		v := values[0]
		switch key {
		case "team_id":
			id, err := positiveID(v)
			if err != nil {
				return opts, errInput
			}
			team := TeamID(id)
			opts.Team = &team
		case "owned_only":
			switch v {
			case "true":
				opts.Owned = true
			case "false":
			default:
				return opts, errInput
			}
		case "sort":
			switch v {
			case "created_at":
				opts.Sort = byCreated
			case "updated_at":
			default:
				return opts, errInput
			}
		case "order":
			switch v {
			case "asc":
				opts.Asc = true
			case "desc":
			default:
				return opts, errInput
			}
		case "limit", "offset":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return opts, errInput
			}
			if key == "limit" {
				if n < 1 || n > 100 {
					return opts, errInput
				}
				opts.Limit = int(n)
			} else {
				if n > 100000 {
					return opts, errInput
				}
				opts.Offset = int(n)
			}
		default:
			return opts, errInput
		}
	}
	return opts, nil
}
func (a *API) list(w http.ResponseWriter, r *http.Request, u Identity) error {
	o, err := parseList(r.URL.RawQuery)
	if err != nil {
		return err
	}
	notes, err := a.s.list(r.Context(), u.ID, o)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, notes)
	return nil
}
func (a *API) shares(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	shares, err := a.s.shares(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	jsonResponse(w, 200, shares)
	return nil
}
func (a *API) changeShare(w http.ResponseWriter, r *http.Request, u Identity) error {
	id, err := noteID(r)
	if err != nil {
		return err
	}
	tid, err := positiveID(r.PathValue("team"))
	if err != nil {
		return err
	}
	var in struct {
		CanEdit *bool `json:"can_edit"`
	}
	if r.Method == "PUT" {
		if err := body(w, r, &in); err != nil {
			return err
		}
		if in.CanEdit == nil {
			return errInput
		}
	}
	if err := a.s.share(r.Context(), u.ID, id, TeamID(tid), in.CanEdit); err != nil {
		return err
	}
	if in.CanEdit == nil {
		w.WriteHeader(204)
	} else {
		jsonResponse(w, 200, NoteShare{NoteID: id, TeamID: TeamID(tid), CanEdit: *in.CanEdit})
	}
	return nil
}
