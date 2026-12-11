package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	errConflict  = errors.New("identity or name already exists")
	errInput     = errors.New("invalid input")
	errAuth      = errors.New("invalid bearer credential")
	errForbidden = errors.New("insufficient permission")
	errMissing   = errors.New("resource not found")
	errLocked    = errors.New("active matching lease required or lease unavailable")
	errSize      = errors.New("request body too large")
	errMethod    = errors.New("unsupported method")
)

type secret [32]byte

func newSecret() secret         { var s secret; rand.Read(s[:]); return s }
func (s secret) digest() Digest { return sha256.Sum256(s[:]) }
func (s secret) encode() string { return base64.RawURLEncoding.EncodeToString(s[:]) }
func decodeSecret(s string) (secret, bool) {
	var value secret
	if len(s) != base64.RawURLEncoding.EncodedLen(len(value)) {
		return value, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(value[:], []byte(s))
	return value, err == nil && n == len(value)
}

var localPattern = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+/=?^_\x60{|}~-]+(\.[A-Za-z0-9!#$%&'*+/=?^_\x60{|}~-]+)*$`)

func identity(orgDomain, email string) (UserID, error) {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || len(email) > 254 || len(local) > 64 || !validDomain(domain) || !strings.EqualFold(domain, orgDomain) || !localPattern.MatchString(local) {
		return "", errInput
	}
	return UserID(strings.ToLower(local)), nil
}
func positiveID(s string) (int64, error) {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return 0, errInput
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, errInput
	}
	return n, nil
}
func validName(s string, limit int) bool {
	return utf8.ValidString(s) && len(s) <= limit && strings.TrimSpace(s) != ""
}

func (s *Store) createUser(ctx context.Context, email string, admin bool) (secret, error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return secret{}, err
	}
	token := newSecret()
	err = s.db.WithContext(ctx).Create(&User{ID: id, Email: strings.ToLower(email), Admin: admin, CredentialHash: token.digest()}).Error
	if errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY) || errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
		return secret{}, errConflict
	}
	if err != nil {
		return secret{}, err
	}
	return token, nil
}
func (s *Store) rotateCredential(ctx context.Context, email string) (secret, error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return secret{}, err
	}
	token := newSecret()
	result := s.db.WithContext(ctx).Model(&User{}).Where("id=?", id).UpdateColumn("credential_hash", token.digest())
	if result.Error != nil {
		return secret{}, result.Error
	}
	if result.RowsAffected != 1 {
		return secret{}, errMissing
	}
	return token, nil
}

type Identity struct {
	ID    UserID `json:"id"`
	Email string `json:"email"`
	Admin bool   `json:"admin"`
}

func (s *Store) authenticate(ctx context.Context, t secret) (Identity, error) {
	var user Identity
	err := s.db.WithContext(ctx).Model(&User{}).Select("id", "email", "admin").Where("credential_hash = ?", t.digest()).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Identity{}, errAuth
	}
	return user, err
}

func (s *Store) createTeam(ctx context.Context, name string) (Team, error) {
	if !validName(name, 128) {
		return Team{}, errInput
	}
	t := Team{Name: name}
	err := s.db.WithContext(ctx).Create(&t).Error
	if errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
		return Team{}, errConflict
	}
	return t, err
}
func (s *Store) membership(ctx context.Context, email string, team TeamID, add bool) error {
	id, err := s.userID(ctx, email)
	if err != nil {
		return err
	}
	m := TeamMembership{UserID: id, TeamID: team}
	db := s.db.WithContext(ctx)
	if add {
		err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error
		if errors.Is(err, sqlite3.CONSTRAINT_FOREIGNKEY) {
			return errMissing
		}
		return err
	}
	return db.Delete(&m).Error
}
func (s *Store) teams(ctx context.Context, member *UserID) ([]Team, error) {
	teams := []Team{}
	query := s.db.WithContext(ctx).Model(&Team{}).Order("teams.id")
	if member != nil {
		query = query.Joins("JOIN team_memberships m ON m.team_id = teams.id AND m.user_id = ?", *member)
	}
	err := query.Find(&teams).Error
	return teams, err
}

func (s *Store) userID(ctx context.Context, email string) (UserID, error) {
	org, err := organization(s.db.WithContext(ctx))
	if err != nil {
		return "", err
	}
	if org == nil {
		return "", errInput
	}
	return identity(org.Domain, email)
}
