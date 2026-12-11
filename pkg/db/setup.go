package db

import (
	"context"
	"errors"
	"strings"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func (s *Store) SetupStatus(ctx context.Context) (domain *string, complete bool, err error) {
	org, err := readOrganization(s.db.WithContext(ctx))
	if err != nil || org == nil {
		return nil, false, err
	}
	return &org.Domain, org.SetupComplete, nil
}

func (s *Store) CompleteSetup(ctx context.Context, requestedDomain, email string) (models.Token, error) {
	if !models.ValidDomain(requestedDomain) {
		return models.Token{}, models.ErrInput
	}
	domain := strings.ToLower(requestedDomain)
	id, err := models.ParseUserID(domain, email)
	if err != nil {
		return models.Token{}, err
	}
	credential := models.NewToken()
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		org, err := readOrganization(tx)
		if err != nil {
			return err
		}
		switch {
		case org == nil:
			if err := tx.Create(&organization{ID: 1, Domain: domain, SetupComplete: true}).Error; err != nil {
				return err
			}
		case org.SetupComplete:
			return models.ErrMissing
		case org.Domain != domain:
			return models.ErrInput
		default:
			if err := tx.Model(org).UpdateColumn("setup_complete", true).Error; err != nil {
				return err
			}
		}
		err = tx.Create(&user{ID: id, Email: strings.ToLower(email), Admin: true, CredentialHash: storedDigest(credential.Digest())}).Error
		if errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY) || errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
			return models.ErrConflict
		}
		return err
	})
	if err != nil {
		return models.Token{}, err
	}
	return credential, nil
}
