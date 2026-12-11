package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type UserID string
type TeamID int64
type NoteID int64
type Digest [sha256.Size]byte

func (d Digest) Value() (driver.Value, error) { return d[:], nil }
func (d *Digest) Scan(src any) error {
	b, ok := src.([]byte)
	if !ok || len(b) != len(d) {
		return errors.New("invalid stored digest")
	}
	copy(d[:], b)
	return nil
}

type Organization struct {
	ID            uint8  `gorm:"primaryKey;autoIncrement:false;check:id = 1"`
	Domain        string `gorm:"not null"`
	SetupComplete bool   `gorm:"not null;default:false"`
}
type User struct {
	ID             UserID `gorm:"primaryKey;not null"`
	Email          string `gorm:"unique;not null"`
	Admin          bool   `gorm:"not null;default:false"`
	CredentialHash Digest `gorm:"type:blob;unique;not null;check:length(credential_hash) = 32"`
}
type Team struct {
	ID   TeamID `gorm:"primaryKey" json:"id"`
	Name string `gorm:"unique;not null" json:"name"`
}
type TeamMembership struct {
	UserID UserID `gorm:"primaryKey;not null"`
	TeamID TeamID `gorm:"primaryKey;autoIncrement:false;not null;index"`
	User   User
	Team   Team
}

// Note holds only fields that may be returned to an authorized reader.
type Note struct {
	ID        NoteID    `gorm:"primaryKey" json:"id"`
	OwnerID   UserID    `gorm:"not null;index" json:"owner_id"`
	Title     string    `gorm:"not null" json:"title"`
	Content   string    `gorm:"not null" json:"content"`
	CreatedAt time.Time `gorm:"not null;index;autoCreateTime:false" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null;index;autoUpdateTime:false" json:"updated_at"`
}
type storedNote struct {
	Note          `gorm:"embedded"`
	Owner         User `gorm:"foreignKey:OwnerID"`
	LockOwnerID   *UserID
	LockOwner     *User      `gorm:"foreignKey:LockOwnerID"`
	LockTokenHash *Digest    `gorm:"type:blob"`
	LockExpiresAt *time.Time `gorm:"check:lease_complete,(lock_owner_id IS NULL AND lock_token_hash IS NULL AND lock_expires_at IS NULL) OR (lock_owner_id IS NOT NULL AND lock_token_hash IS NOT NULL AND length(lock_token_hash) = 32 AND lock_expires_at IS NOT NULL)"`
}

func (storedNote) TableName() string { return "notes" }

type NoteShare struct {
	NoteID  NoteID     `gorm:"primaryKey;autoIncrement:false;not null" json:"-"`
	TeamID  TeamID     `gorm:"primaryKey;autoIncrement:false;not null;index" json:"team_id"`
	CanEdit bool       `gorm:"not null" json:"can_edit"`
	Note    storedNote `gorm:"foreignKey:NoteID;constraint:OnDelete:CASCADE" json:"-"`
	Team    Team       `json:"-"`
}

type Store struct {
	db    *gorm.DB
	pool  *sql.DB
	now   func() time.Time
	lease time.Duration
}

var domainPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func validDomain(s string) bool {
	if len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if !domainPattern.MatchString(label) {
			return false
		}
	}
	return true
}

func openStore(ctx context.Context, path string, domain *string, lease time.Duration) (*Store, error) {
	if domain != nil && !validDomain(*domain) {
		return nil, configError("provide a valid ASCII organization domain")
	}
	if lease <= 0 {
		return nil, configError("lease duration must be positive")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	// Keep Windows drive letters in the SQLite filename and escape URI delimiters.
	filename := url.URL{Path: filepath.ToSlash(path)}
	q := url.Values{"_pragma": {"busy_timeout(3000)", "foreign_keys(1)"}, "_txlock": {"immediate"},
		"_timefmt": {"2006-01-02T15:04:05.000000000Z07:00"}}
	dsn := "file:" + filename.EscapedPath() + "?" + q.Encode()
	db, err := gorm.Open(gormlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	s := &Store{db, pool, time.Now, lease}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var version int
		if err := tx.Raw("PRAGMA user_version").Scan(&version).Error; err != nil {
			return err
		}
		switch version {
		case 0:
			if err := tx.AutoMigrate(&Organization{}, &User{}, &Team{}, &TeamMembership{}, &storedNote{}, &NoteShare{}); err != nil {
				return err
			}
		case 1:
			// Additive migration keeps active leases, grants and identifier sequences.
			if err := tx.Exec("ALTER TABLE users ADD COLUMN admin numeric NOT NULL DEFAULT 0").Error; err != nil {
				return err
			}
			if err := tx.Exec("ALTER TABLE organizations ADD COLUMN setup_complete numeric NOT NULL DEFAULT 0").Error; err != nil {
				return err
			}
		case 2:
		default:
			return configError(fmt.Sprintf("unsupported database schema version %d", version))
		}
		if version < 2 {
			if err := tx.Exec("PRAGMA user_version=2").Error; err != nil {
				return err
			}
		}
		if domain == nil {
			return nil
		}
		org, err := organization(tx)
		if err != nil {
			return err
		}
		if org == nil {
			return tx.Create(&Organization{ID: 1, Domain: strings.ToLower(*domain)}).Error
		}
		if !strings.EqualFold(org.Domain, *domain) {
			return errDomainConflict
		}
		return nil
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

var errDomainConflict = errors.New("configured domain conflicts with the initialized database")

func organization(db *gorm.DB) (*Organization, error) {
	var org Organization
	err := db.Take(&org, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &org, err
}
