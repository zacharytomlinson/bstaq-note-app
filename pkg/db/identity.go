package db

import (
	"context"
	"errors"
	"strings"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

func (s *Store) CreateUser(ctx context.Context, email string, admin bool) (models.Token, error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return models.Token{}, err
	}
	token := models.NewToken()
	err = s.db.WithContext(ctx).Create(&user{ID: id, Email: strings.ToLower(email), Admin: admin, CredentialHash: storedDigest(token.Digest())}).Error
	if errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY) || errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
		return models.Token{}, models.ErrConflict
	}
	if err != nil {
		return models.Token{}, err
	}
	return token, nil
}

func (s *Store) RotateCredential(ctx context.Context, email string) (models.Token, error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return models.Token{}, err
	}
	token := models.NewToken()
	result := s.db.WithContext(ctx).Model(&user{}).Where("id=?", id).UpdateColumn("credential_hash", storedDigest(token.Digest()))
	if result.Error != nil {
		return models.Token{}, result.Error
	}
	if result.RowsAffected != 1 {
		return models.Token{}, models.ErrMissing
	}
	return token, nil
}

func (s *Store) Authenticate(ctx context.Context, t models.Token) (models.Identity, error) {
	var identityRow models.Identity
	err := s.db.WithContext(ctx).Model(&user{}).Select("id", "email", "admin").Where("credential_hash = ?", storedDigest(t.Digest())).Take(&identityRow).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Identity{}, models.ErrAuth
	}
	return identityRow, err
}

func (s *Store) CreateTeam(ctx context.Context, name string) (models.Team, error) {
	if !models.ValidName(name, 128) {
		return models.Team{}, models.ErrInput
	}
	t := models.Team{Name: name}
	err := s.db.WithContext(ctx).Create(&t).Error
	if errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
		return models.Team{}, models.ErrConflict
	}
	return t, err
}

func (s *Store) SetMembership(ctx context.Context, email string, team models.TeamID, add bool) error {
	id, err := s.userID(ctx, email)
	if err != nil {
		return err
	}
	m := teamMembership{UserID: id, TeamID: team}
	db := s.db.WithContext(ctx)
	if add {
		err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error
		if errors.Is(err, sqlite3.CONSTRAINT_FOREIGNKEY) {
			return models.ErrMissing
		}
		return err
	}
	return db.Delete(&m).Error
}

func (s *Store) Teams(ctx context.Context, member *models.UserID) ([]models.Team, error) {
	teams := []models.Team{}
	query := s.db.WithContext(ctx).Model(&models.Team{}).Order("teams.id")
	if member != nil {
		query = query.Joins("JOIN team_memberships m ON m.team_id = teams.id AND m.user_id = ?", *member)
	}
	err := query.Find(&teams).Error
	return teams, err
}

func (s *Store) userID(ctx context.Context, email string) (models.UserID, error) {
	org, err := readOrganization(s.db.WithContext(ctx))
	if err != nil {
		return "", err
	}
	if org == nil {
		return "", models.ErrInput
	}
	return models.ParseUserID(org.Domain, email)
}

func (s *Store) Users(ctx context.Context, team *models.TeamID, limit, offset int) ([]models.Identity, error) {
	users := []models.Identity{}
	query := s.db.WithContext(ctx).Model(&user{}).Select("users.id", "users.email", "users.admin")
	if team != nil {
		query = query.Joins("JOIN team_memberships m ON m.user_id = users.id AND m.team_id = ?", *team)
	}
	err := query.Order("users.id").Limit(limit).Offset(offset).Find(&users).Error
	return users, err
}

func (s *Store) Memberships(ctx context.Context, email string) ([]models.Team, error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return nil, err
	}
	return s.Teams(ctx, &id)
}
