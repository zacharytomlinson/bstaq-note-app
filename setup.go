package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/ncruces/go-sqlite3"
	"gorm.io/gorm"
)

type setupInvite struct {
	hash Digest
	file string
}

// The launch URL fragment is local to the browser. A private file provides
// the same one-time code if the desktop cannot start a browser.
func invitation(ctx context.Context, s *Store, dbPath string) (*setupInvite, string, error) {
	org, err := organization(s.db.WithContext(ctx))
	if err != nil {
		return nil, "", err
	}
	if org != nil && org.SetupComplete {
		return nil, "", nil
	}
	code := newSecret()
	f, err := os.CreateTemp(filepath.Dir(dbPath), "setup-code-*.txt")
	if err != nil {
		return nil, "", err
	}
	_, err = f.WriteString(code.encode() + "\n")
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		os.Remove(f.Name())
		return nil, "", err
	}
	return &setupInvite{code.digest(), f.Name()}, code.encode(), nil
}

func localSetup(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().Unmap().IsLoopback() {
		return false
	}
	name, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		name = strings.Trim(r.Host, "[]")
	}
	ip, _ := netip.ParseAddr(name)
	if !strings.EqualFold(name, "localhost") && !ip.Unmap().IsLoopback() {
		return false
	}
	origin := r.Header.Get("Origin")
	return (origin == "" || origin == "http://"+r.Host) && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
func (a *API) setup(w http.ResponseWriter, r *http.Request) error {
	if a.invite == nil || !localSetup(r) {
		return errMissing
	}
	org, err := organization(a.s.db.WithContext(r.Context()))
	if err != nil {
		return err
	}
	if org != nil && org.SetupComplete {
		return errMissing
	}
	switch r.Method {
	case "GET":
		var domain *string
		if org != nil {
			domain = &org.Domain
		}
		jsonResponse(w, 200, struct {
			Domain *string `json:"domain"`
		}{domain})
		return nil
	case "POST":
	default:
		w.Header().Set("Allow", "GET, POST")
		return errMethod
	}
	token, ok := decodeSecret(r.Header.Get("X-Setup-Code"))
	hash := token.digest()
	if !ok || subtle.ConstantTimeCompare(a.invite.hash[:], hash[:]) != 1 {
		return errForbidden
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		return errInput
	}
	var in struct {
		Domain string `json:"domain"`
		Email  string `json:"email"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	if !validDomain(in.Domain) {
		return errInput
	}
	domain := strings.ToLower(in.Domain)
	id, err := identity(domain, in.Email)
	if err != nil {
		return err
	}
	credential := newSecret()
	err = a.s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		org, err := organization(tx)
		if err != nil {
			return err
		}
		switch {
		case org == nil:
			if err := tx.Create(&Organization{ID: 1, Domain: domain, SetupComplete: true}).Error; err != nil {
				return err
			}
		case org.SetupComplete:
			return errMissing
		case org.Domain != domain:
			return errInput
		default:
			if err := tx.Model(org).UpdateColumn("setup_complete", true).Error; err != nil {
				return err
			}
		}
		err = tx.Create(&User{ID: id, Email: strings.ToLower(in.Email), Admin: true, CredentialHash: credential.digest()}).Error
		if errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY) || errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
			return errConflict
		}
		return err
	})
	if err != nil {
		return err
	}
	os.Remove(a.invite.file)
	return credentialResponse(w, 201, credential)
}
