package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"
)

const availableLease = "(lock_owner_id IS NULL OR lock_expires_at <= ?)"
const noteFields = "id, owner_id, title, content, created_at, updated_at"

type acquisition struct {
	Note      Note
	Token     secret
	ExpiresAt time.Time
}

func (s *Store) acquire(ctx context.Context, u UserID, id NoteID) (acquisition, error) {
	var a acquisition
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := grant(tx, u, id)
		if err != nil {
			return err
		}
		if err = p.require(editor); err != nil {
			return err
		}
		now := s.now().UTC()
		a.Token = newSecret()
		a.ExpiresAt = now.Add(s.lease)
		res := tx.Raw("UPDATE notes SET lock_owner_id=?,lock_token_hash=?,lock_expires_at=? WHERE id=? AND "+availableLease+" RETURNING "+noteFields,
			u, a.Token.digest(), a.ExpiresAt, id, now).Scan(&a.Note)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errLocked
		}
		return nil
	})
	if err != nil {
		return acquisition{}, err
	}
	return a, nil
}

func (s *Store) deleteNote(ctx context.Context, u UserID, id NoteID) error {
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
			return errLocked
		}
		return nil
	})
}

// BEGIN IMMEDIATE has acquired the database write reservation before this
// callback runs. The permission, clock, token check and write share that boundary.
func (s *Store) withLease(ctx context.Context, u UserID, id NoteID, token *Digest, release bool, write func(*gorm.DB, time.Time) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p permission
		var holder *UserID
		var hash *Digest
		var expires *time.Time
		err := tx.Raw("SELECT "+grantSQL+", lock_owner_id, lock_token_hash, lock_expires_at FROM notes WHERE id=?", u, u, id).Row().Scan(&p, &holder, &hash, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return errMissing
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
				return errLocked
			}
		}
		return write(tx, now)
	})
}
func (s *Store) replace(ctx context.Context, u UserID, id NoteID, token *Digest, t Text) (Note, error) {
	var n Note
	if !t.valid() {
		return n, errInput
	}
	err := s.withLease(ctx, u, id, token, false, func(tx *gorm.DB, now time.Time) error {
		return tx.Raw("UPDATE notes SET title=?,content=?,updated_at=? WHERE id=? RETURNING "+noteFields, t.Title, t.Content, now, id).Scan(&n).Error
	})
	return n, err
}
func (s *Store) renew(ctx context.Context, u UserID, id NoteID, token *Digest) (time.Time, error) {
	var expires time.Time
	err := s.withLease(ctx, u, id, token, false, func(tx *gorm.DB, now time.Time) error {
		expires = now.Add(s.lease)
		return tx.Exec("UPDATE notes SET lock_expires_at=? WHERE id=?", expires, id).Error
	})
	return expires, err
}
func (s *Store) release(ctx context.Context, u UserID, id NoteID, token *Digest) error {
	return s.withLease(ctx, u, id, token, true, func(tx *gorm.DB, _ time.Time) error {
		return tx.Exec("UPDATE notes SET lock_owner_id=NULL,lock_token_hash=NULL,lock_expires_at=NULL WHERE id=?", id).Error
	})
}
