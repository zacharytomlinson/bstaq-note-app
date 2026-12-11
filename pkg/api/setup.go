package api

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

	"github.com/zacharytomlinson/bstaq-note-app/pkg/db"
	"github.com/zacharytomlinson/bstaq-note-app/pkg/models"
)

type SetupInvite struct {
	hash models.Digest
	File string
}

// NewSetupInvite returns nil when setup is complete. Otherwise the caller
// receives the launch code and removes the fallback file when the server stops.
func NewSetupInvite(ctx context.Context, s *db.Store, dbPath string) (*SetupInvite, string, error) {
	_, complete, err := s.SetupStatus(ctx)
	if err != nil {
		return nil, "", err
	}
	if complete {
		return nil, "", nil
	}
	code := models.NewToken()
	f, err := os.CreateTemp(filepath.Dir(dbPath), "setup-code-*.txt")
	if err != nil {
		return nil, "", err
	}
	_, err = f.WriteString(code.Encode() + "\n")
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		os.Remove(f.Name())
		return nil, "", err
	}
	return &SetupInvite{code.Digest(), f.Name()}, code.Encode(), nil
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

func (a *handler) setup(w http.ResponseWriter, r *http.Request) error {
	if a.invite == nil || !localSetup(r) {
		return models.ErrMissing
	}
	domain, complete, err := a.s.SetupStatus(r.Context())
	if err != nil {
		return err
	}
	if complete {
		return models.ErrMissing
	}
	switch r.Method {
	case "GET":
		jsonResponse(w, 200, struct {
			Domain *string `json:"domain"`
		}{domain})
		return nil
	case "POST":
	default:
		w.Header().Set("Allow", "GET, POST")
		return errMethod
	}
	token, ok := models.DecodeToken(r.Header.Get("X-Setup-Code"))
	hash := token.Digest()
	if !ok || subtle.ConstantTimeCompare(a.invite.hash[:], hash[:]) != 1 {
		return models.ErrForbidden
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		return models.ErrInput
	}
	var in struct {
		Domain string `json:"domain"`
		Email  string `json:"email"`
	}
	if err := body(r, &in); err != nil {
		return err
	}
	credential, err := a.s.CompleteSetup(r.Context(), in.Domain, in.Email)
	if err != nil {
		return err
	}
	os.Remove(a.invite.File)
	return credentialResponse(w, 201, credential)
}
