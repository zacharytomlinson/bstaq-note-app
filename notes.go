package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxTitleBytes = 200
const maxContentBytes = 64 << 10

type Text struct {
	Title   string
	Content string
}

func (t Text) valid() bool {
	return validName(t.Title, maxTitleBytes) && len(t.Content) <= maxContentBytes
}

func (s *Store) createNote(ctx context.Context, u UserID, t Text) (Note, error) {
	if !t.valid() {
		return Note{}, errInput
	}
	now := s.now().UTC()
	n := Note{OwnerID: u, Title: t.Title, Content: t.Content, CreatedAt: now, UpdatedAt: now}
	err := s.db.WithContext(ctx).Create(&n).Error
	return n, err
}

const accessible = `(notes.owner_id = ? OR EXISTS (
	SELECT 1 FROM note_shares s JOIN team_memberships m ON m.team_id = s.team_id
	WHERE s.note_id = notes.id AND m.user_id = ?))`

func (s *Store) read(ctx context.Context, u UserID, id NoteID) (Note, error) {
	var n Note
	err := s.db.WithContext(ctx).Select(noteFields).Where(accessible, u, u).Where("notes.id = ?", id).Take(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return n, errMissing
	}
	return n, err
}

type sortBy uint8

const (
	byUpdated sortBy = iota
	byCreated
)

type listOptions struct {
	Team          *TeamID
	Owned         bool
	Sort          sortBy
	Asc           bool
	Limit, Offset int
}

func (s *Store) list(ctx context.Context, u UserID, o listOptions) ([]Note, error) {
	db := s.db.WithContext(ctx).Select(noteFields).Where(accessible, u, u)
	if o.Owned {
		db = db.Where("owner_id = ?", u)
	}
	if o.Team != nil {
		db = db.Where("EXISTS (SELECT 1 FROM note_shares f WHERE f.note_id=notes.id AND f.team_id=?)", *o.Team)
	}
	column := "updated_at"
	if o.Sort == byCreated {
		column = "created_at"
	}
	db = db.Order(clause.OrderByColumn{Column: clause.Column{Name: column}, Desc: !o.Asc}).Order("id ASC")
	notes := []Note{}
	err := db.Limit(o.Limit).Offset(o.Offset).Find(&notes).Error
	return notes, err
}

type permission uint8

const (
	hidden permission = iota
	reader
	editor
	owner
)

func (p permission) require(minimum permission) error {
	if p == hidden {
		return errMissing
	}
	if p < minimum {
		return errForbidden
	}
	return nil
}

const grantSQL = `CASE WHEN owner_id = ? THEN 3 ELSE COALESCE((
	SELECT 1 + MAX(s.can_edit) FROM note_shares s JOIN team_memberships m ON m.team_id=s.team_id
	WHERE s.note_id=notes.id AND m.user_id=?
),0) END`

// Call inside the same transaction as the action being authorized.
func grant(tx *gorm.DB, u UserID, id NoteID) (permission, error) {
	var p permission
	row := tx.Raw("SELECT "+grantSQL+" FROM notes WHERE id=?", u, u, id).Row()
	err := row.Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return hidden, errMissing
	}
	return p, err
}
func (s *Store) shares(ctx context.Context, u UserID, id NoteID) ([]NoteShare, error) {
	shares := []NoteShare{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(owner); err != nil {
			return err
		}
		return tx.Where("note_id=?", id).Order("team_id").Find(&shares).Error
	}, &sql.TxOptions{ReadOnly: true})
	return shares, err
}
func (s *Store) share(ctx context.Context, u UserID, id NoteID, team TeamID, edit *bool) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(owner); err != nil {
			return err
		}
		if edit == nil {
			return tx.Where("note_id=? AND team_id=?", id, team).Delete(&NoteShare{}).Error
		}
		row := NoteShare{NoteID: id, TeamID: team, CanEdit: *edit}
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "note_id"}, {Name: "team_id"}}, DoUpdates: clause.AssignmentColumns([]string{"can_edit"})}).Create(&row).Error
		if errors.Is(err, sqlite3.CONSTRAINT_FOREIGNKEY) {
			return errMissing
		}
		return err
	})
}
