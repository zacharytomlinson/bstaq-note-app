package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

type Store struct {
	db    *gorm.DB
	pool  *sql.DB
	now   func() time.Time
	lease time.Duration
}

// Open initializes or reopens the database. The caller owns the returned store.
func Open(ctx context.Context, path string, domain *string, lease time.Duration) (*Store, error) {
	if domain != nil && !models.ValidDomain(*domain) {
		return nil, models.ConfigError("provide a valid ASCII organization domain")
	}
	if lease <= 0 {
		return nil, models.ConfigError("lease duration must be positive")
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
			if err := tx.AutoMigrate(&organization{}, &user{}, &models.Team{}, &teamMembership{}, &storedNote{}, &noteShare{}); err != nil {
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
			return models.ConfigError(fmt.Sprintf("unsupported database schema version %d", version))
		}
		if version < 2 {
			if err := tx.Exec("PRAGMA user_version=2").Error; err != nil {
				return err
			}
		}
		if domain == nil {
			return nil
		}
		org, err := readOrganization(tx)
		if err != nil {
			return err
		}
		if org == nil {
			return tx.Create(&organization{ID: 1, Domain: strings.ToLower(*domain)}).Error
		}
		if !strings.EqualFold(org.Domain, *domain) {
			return ErrDomainConflict
		}
		return nil
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

var ErrDomainConflict = errors.New("configured domain conflicts with the initialized database")

func readOrganization(db *gorm.DB) (*organization, error) {
	var org organization
	err := db.Take(&org, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &org, err
}

func (s *Store) Close() error                   { return s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.PingContext(ctx) }
