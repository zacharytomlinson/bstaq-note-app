package models

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type UserID string
type TeamID int64
type NoteID int64
type Identity struct {
	ID    UserID `json:"id"`
	Email string `json:"email"`
	Admin bool   `json:"admin"`
}

type Team struct {
	ID   TeamID `gorm:"primaryKey" json:"id"`
	Name string `gorm:"unique;not null" json:"name"`
}

var domainPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func ValidDomain(s string) bool {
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

var localPattern = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+/=?^_\x60{|}~-]+(\.[A-Za-z0-9!#$%&'*+/=?^_\x60{|}~-]+)*$`)

func ParseUserID(orgDomain, email string) (UserID, error) {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || len(email) > 254 || len(local) > 64 || !ValidDomain(domain) || !strings.EqualFold(domain, orgDomain) || !localPattern.MatchString(local) {
		return "", ErrInput
	}
	return UserID(strings.ToLower(local)), nil
}

func ParsePositiveID(s string) (int64, error) {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return 0, ErrInput
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, ErrInput
	}
	return n, nil
}

func ValidName(s string, limit int) bool {
	return utf8.ValidString(s) && len(s) <= limit && strings.TrimSpace(s) != ""
}
