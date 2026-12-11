package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func (s *Store) CreateNote(ctx context.Context, u models.UserID, t models.Text) (models.Note, error) {
	if !t.Valid() {
		return models.Note{}, models.ErrInput
	}
	now := s.now().UTC()
	n := models.Note{OwnerID: u, Title: t.Title, Content: t.Content, CreatedAt: now, UpdatedAt: now}
	err := s.db.WithContext(ctx).Create(&n).Error
	return n, err
}

const accessible = `(notes.owner_id = ? OR EXISTS (
	SELECT 1 FROM note_shares s JOIN team_memberships m ON m.team_id = s.team_id
	WHERE s.note_id = notes.id AND m.user_id = ?))`

func (s *Store) ReadNote(ctx context.Context, u models.UserID, id models.NoteID) (models.Note, error) {
	var n models.Note
	err := s.db.WithContext(ctx).Select(noteFields).Where(accessible, u, u).Where("notes.id = ?", id).Take(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return n, models.ErrMissing
	}
	return n, err
}

type NoteSort uint8

const (
	ByUpdated NoteSort = iota
	ByCreated
)

type NoteListOptions struct {
	Team          *models.TeamID
	Owned         bool
	Sort          NoteSort
	Asc           bool
	Limit, Offset int
}

func (s *Store) ListNotes(ctx context.Context, u models.UserID, o NoteListOptions) ([]models.Note, error) {
	db := s.db.WithContext(ctx).Select(noteFields).Where(accessible, u, u)
	if o.Owned {
		db = db.Where("owner_id = ?", u)
	}
	if o.Team != nil {
		db = db.Where("EXISTS (SELECT 1 FROM note_shares f WHERE f.note_id=notes.id AND f.team_id=?)", *o.Team)
	}
	column := "updated_at"
	if o.Sort == ByCreated {
		column = "created_at"
	}
	db = db.Order(clause.OrderByColumn{Column: clause.Column{Name: column}, Desc: !o.Asc}).Order("id ASC")
	notes := []models.Note{}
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
		return models.ErrMissing
	}
	if p < minimum {
		return models.ErrForbidden
	}
	return nil
}

const grantSQL = `CASE WHEN owner_id = ? THEN 3 ELSE COALESCE((
	SELECT 1 + MAX(s.can_edit) FROM note_shares s JOIN team_memberships m ON m.team_id=s.team_id
	WHERE s.note_id=notes.id AND m.user_id=?
),0) END`

// Call inside the same transaction as the action being authorized.
func grant(tx *gorm.DB, u models.UserID, id models.NoteID) (permission, error) {
	var p permission
	row := tx.Raw("SELECT "+grantSQL+" FROM notes WHERE id=?", u, u, id).Row()
	err := row.Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return hidden, models.ErrMissing
	}
	return p, err
}

func (s *Store) Shares(ctx context.Context, u models.UserID, id models.NoteID) ([]models.NoteShare, error) {
	shares := []models.NoteShare{}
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

func (s *Store) SetShare(ctx context.Context, u models.UserID, id models.NoteID, team models.TeamID, edit *bool) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(owner); err != nil {
			return err
		}
		if edit == nil {
			return tx.Where("note_id=? AND team_id=?", id, team).Delete(&models.NoteShare{}).Error
		}
		row := models.NoteShare{NoteID: id, TeamID: team, CanEdit: *edit}
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "note_id"}, {Name: "team_id"}}, DoUpdates: clause.AssignmentColumns([]string{"can_edit"})}).Create(&row).Error
		if errors.Is(err, sqlite3.CONSTRAINT_FOREIGNKEY) {
			return models.ErrMissing
		}
		return err
	})
}
