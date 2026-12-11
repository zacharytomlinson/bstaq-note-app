package db

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

const availableLease = "(lock_owner_id IS NULL OR lock_expires_at <= ?)"
const noteFields = "id, owner_id, title, content, created_at, updated_at"

type Acquisition struct {
	Note      models.Note
	Token     models.Token
	ExpiresAt time.Time
}

func (s *Store) Acquire(ctx context.Context, u models.UserID, id models.NoteID) (Acquisition, error) {
	var a Acquisition
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(editor); err != nil {
			return err
		}
		now := s.now().UTC()
		a.Token = models.NewToken()
		a.ExpiresAt = now.Add(s.lease)
		res := tx.Raw("UPDATE notes SET lock_owner_id=?,lock_token_hash=?,lock_expires_at=? WHERE id=? AND "+availableLease+" RETURNING "+noteFields,
			u, storedDigest(a.Token.Digest()), a.ExpiresAt, id, now).Scan(&a.Note)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return models.ErrLocked
		}
		return nil
	})
	if err != nil {
		return Acquisition{}, err
	}
	return a, nil
}

func (s *Store) DeleteNote(ctx context.Context, u models.UserID, id models.NoteID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(owner); err != nil {
			return err
		}
		result := tx.Exec("DELETE FROM notes WHERE id=? AND "+availableLease, id, s.now().UTC())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return models.ErrLocked
		}
		return nil
	})
}

// BEGIN IMMEDIATE has acquired the database write reservation before this
// callback runs. The permission, clock, token check and write share that boundary.
func (s *Store) withLease(ctx context.Context, u models.UserID, id models.NoteID, token *models.Digest, release bool, write func(*gorm.DB, time.Time) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p permission
		var holder *models.UserID
		var hash *storedDigest
		var expires *time.Time
		err := tx.Raw("SELECT "+grantSQL+", lock_owner_id, lock_token_hash, lock_expires_at FROM notes WHERE id=?", u, u, id).Row().Scan(&p, &holder, &hash, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return models.ErrMissing
		}
		if err != nil {
			return err
		}
		now := s.now().UTC()
		matches := holder != nil && *holder == u && token != nil && hash != nil && subtle.ConstantTimeCompare(hash[:], token[:]) == 1 && expires != nil && expires.After(now)
		if !(release && matches) {
			if err = p.require(editor); err != nil {
				return err
			}
			if !matches {
				return models.ErrLocked
			}
		}
		return write(tx, now)
	})
}

func (s *Store) Replace(ctx context.Context, u models.UserID, id models.NoteID, token *models.Digest, t models.Text) (models.Note, error) {
	var n models.Note
	if !t.Valid() {
		return n, models.ErrInput
	}
	err := s.withLease(ctx, u, id, token, false, func(tx *gorm.DB, now time.Time) error {
		return tx.Raw("UPDATE notes SET title=?,content=?,updated_at=? WHERE id=? RETURNING "+noteFields, t.Title, t.Content, now, id).Scan(&n).Error
	})
	return n, err
}

func (s *Store) Renew(ctx context.Context, u models.UserID, id models.NoteID, token *models.Digest) (time.Time, error) {
	var expires time.Time
	err := s.withLease(ctx, u, id, token, false, func(tx *gorm.DB, now time.Time) error {
		expires = now.Add(s.lease)
		return tx.Exec("UPDATE notes SET lock_expires_at=? WHERE id=?", expires, id).Error
	})
	return expires, err
}

func (s *Store) Release(ctx context.Context, u models.UserID, id models.NoteID, token *models.Digest) error {
	return s.withLease(ctx, u, id, token, true, func(tx *gorm.DB, _ time.Time) error {
		return tx.Exec("UPDATE notes SET lock_owner_id=NULL,lock_token_hash=NULL,lock_expires_at=NULL WHERE id=?", id).Error
	})
}
