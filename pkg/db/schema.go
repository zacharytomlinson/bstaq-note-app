package db

import (
	"database/sql/driver"
	"errors"
	"time"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

// storedDigest maps the domain digest to SQLite's 32-byte BLOB representation.
type storedDigest models.Digest

func (d storedDigest) Value() (driver.Value, error) { return d[:], nil }
func (d *storedDigest) Scan(src any) error {
	b, ok := src.([]byte)
	if !ok || len(b) != len(d) {
		return errors.New("invalid stored digest")
	}
	copy(d[:], b)
	return nil
}

type organization struct {
	ID            uint8  `gorm:"primaryKey;autoIncrement:false;check:id = 1"`
	Domain        string `gorm:"not null"`
	SetupComplete bool   `gorm:"not null;default:false"`
}

type user struct {
	ID             models.UserID `gorm:"primaryKey;not null"`
	Email          string        `gorm:"unique;not null"`
	Admin          bool          `gorm:"not null;default:false"`
	CredentialHash storedDigest  `gorm:"type:blob;unique;not null;check:length(credential_hash) = 32"`
}

type teamMembership struct {
	UserID models.UserID `gorm:"primaryKey;not null"`
	TeamID models.TeamID `gorm:"primaryKey;autoIncrement:false;not null;index"`
	User   user
	Team   models.Team
}

type storedNote struct {
	models.Note   `gorm:"embedded"`
	Owner         user `gorm:"foreignKey:OwnerID"`
	LockOwnerID   *models.UserID
	LockOwner     *user         `gorm:"foreignKey:LockOwnerID"`
	LockTokenHash *storedDigest `gorm:"type:blob"`
	LockExpiresAt *time.Time    `gorm:"check:lease_complete,(lock_owner_id IS NULL AND lock_token_hash IS NULL AND lock_expires_at IS NULL) OR (lock_owner_id IS NOT NULL AND lock_token_hash IS NOT NULL AND length(lock_token_hash) = 32 AND lock_expires_at IS NOT NULL)"`
}

func (storedNote) TableName() string { return "notes" }

type noteShare struct {
	models.NoteShare `gorm:"embedded"`
	Note             storedNote  `gorm:"foreignKey:NoteID;constraint:OnDelete:CASCADE" json:"-"`
	Team             models.Team `json:"-"`
}
