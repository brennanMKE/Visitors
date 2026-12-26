// Package access records who besides the admin may read which reports, and
// the invitations that grant it.
//
// The admin (OWNER_SUB) reads everything and is not stored here. Everyone else
// is a reader with zero or more grants, each naming one report: "<site>/<report>",
// e.g. "sstools.co/latest" or "sstools.co/2026-W48". A reader joins by opening
// an invite link while signed in; the invite's grants become theirs.
//
// State is one JSON file, rewritten atomically on every change. Visitors is a
// single process with a handful of readers, so a database would be overkill.
// Invite tokens are stored only as SHA-256 hashes: the link is shown once, when
// the invite is made.
package access

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brennanMKE/Visitors/internal/reports"
)

// InviteTTL is how long an invite link works.
const InviteTTL = 14 * 24 * time.Hour

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidGrant = errors.New("invalid report")
	// ErrInvite covers unknown, used, revoked and expired invites alike, so a
	// guessed token learns nothing.
	ErrInvite = errors.New("this invite link is not valid; it may have expired or already been used")
)

// Reader is a non-admin account and the reports it may read.
type Reader struct {
	Sub   string `json:"sub"`
	Email string `json:"email,omitempty"`
	Name  string `json:"name,omitempty"`
	// Label is what the admin called the invite this reader accepted first.
	Label   string    `json:"label,omitempty"`
	Reports []string  `json:"reports"`
	AddedAt time.Time `json:"addedAt"`
}

// Invite is an unaccepted invitation.
type Invite struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Reports   []string  `json:"reports"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	TokenHash string    `json:"tokenHash"`
}

type state struct {
	Readers []Reader `json:"readers"`
	Invites []Invite `json:"invites"`
}

// Store is the access file. Its methods are safe for concurrent use.
type Store struct {
	path string
	mu   sync.Mutex
	st   state
}

// Open loads path, or starts empty if it doesn't exist yet. Its folder must
// exist and be writable.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.st); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	// Fail at startup, not at the first invite, if the folder isn't writable.
	if err := s.save(); err != nil {
		return nil, err
	}
	return s, nil
}

// save writes the state atomically: a temp file in the same folder, synced,
// then renamed over the old one. The caller holds mu (or owns s exclusively).
func (s *Store) save() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".access-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Grant is the key for one report.
func Grant(site, report string) string { return site + "/" + report }

// normalize validates grants and returns them sorted without duplicates.
func normalize(grants []string) ([]string, error) {
	out := make([]string, 0, len(grants))
	for _, g := range grants {
		site, report, ok := strings.Cut(g, "/")
		if !ok || !reports.ValidSite(site) || !reports.ValidReport(report) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidGrant, g)
		}
		out = append(out, g)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func clone[T any](v []T) []T { return append([]T(nil), v...) }

// Readers returns every reader, in the order they joined.
func (s *Store) Readers() []Reader {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := clone(s.st.Readers)
	for i := range out {
		out[i].Reports = clone(out[i].Reports)
	}
	return out
}

// Invites returns every unaccepted invite, newest first, including expired ones.
func (s *Store) Invites() []Invite {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := clone(s.st.Invites)
	for i := range out {
		out[i].Reports = clone(out[i].Reports)
	}
	slices.Reverse(out)
	return out
}

// Reader returns the reader with sub.
func (s *Store) Reader(sub string) (Reader, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.readerIndex(sub)
	if i < 0 {
		return Reader{}, false
	}
	r := s.st.Readers[i]
	r.Reports = clone(r.Reports)
	return r, true
}

func (s *Store) readerIndex(sub string) int {
	return slices.IndexFunc(s.st.Readers, func(r Reader) bool { return r.Sub == sub })
}

// Can reports whether sub has been granted site/report.
func (s *Store) Can(sub, site, report string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.readerIndex(sub)
	if i < 0 {
		return false
	}
	_, found := slices.BinarySearch(s.st.Readers[i].Reports, Grant(site, report))
	return found
}

// CreateInvite records an invite and returns it with its token. The token is
// not stored and can't be recovered later.
func (s *Store) CreateInvite(label string, grants []string, now time.Time) (Invite, string, error) {
	grants, err := normalize(grants)
	if err != nil {
		return Invite{}, "", err
	}
	token, err := randomString(32)
	if err != nil {
		return Invite{}, "", err
	}
	id, err := randomString(9)
	if err != nil {
		return Invite{}, "", err
	}
	inv := Invite{
		ID:        id,
		Label:     strings.TrimSpace(label),
		Reports:   grants,
		CreatedAt: now.UTC(),
		ExpiresAt: now.UTC().Add(InviteTTL),
		TokenHash: hashToken(token),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.st.Invites
	s.st.Invites = append(clone(prev), inv)
	if err := s.save(); err != nil {
		s.st.Invites = prev
		return Invite{}, "", err
	}
	return inv, token, nil
}

// RevokeInvite deletes an unaccepted invite.
func (s *Store) RevokeInvite(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.st.Invites, func(v Invite) bool { return v.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	prev := s.st.Invites
	s.st.Invites = slices.Delete(clone(prev), i, i+1)
	if err := s.save(); err != nil {
		s.st.Invites = prev
		return err
	}
	return nil
}

// Accept redeems token for the signed-in account: its grants are added to the
// reader (created if new) and the invite is used up.
func (s *Store) Accept(token, sub, email, name string, now time.Time) (Reader, error) {
	if token == "" || sub == "" {
		return Reader{}, ErrInvite
	}
	hash := hashToken(token)

	s.mu.Lock()
	defer s.mu.Unlock()
	ii := slices.IndexFunc(s.st.Invites, func(v Invite) bool { return v.TokenHash == hash })
	if ii < 0 || !now.Before(s.st.Invites[ii].ExpiresAt) {
		return Reader{}, ErrInvite
	}
	inv := s.st.Invites[ii]

	prev := s.st
	readers := clone(s.st.Readers)
	ri := s.readerIndex(sub)
	if ri < 0 {
		readers = append(readers, Reader{Sub: sub, Label: inv.Label, AddedAt: now.UTC()})
		ri = len(readers) - 1
	}
	r := readers[ri]
	r.Email, r.Name = email, name
	r.Reports, _ = normalize(append(clone(r.Reports), inv.Reports...)) // both already valid
	readers[ri] = r

	s.st = state{Readers: readers, Invites: slices.Delete(clone(s.st.Invites), ii, ii+1)}
	if err := s.save(); err != nil {
		s.st = prev
		return Reader{}, err
	}
	r.Reports = clone(r.Reports)
	return r, nil
}

// SetReports replaces a reader's grants. An empty list keeps the reader with
// no access, so they can be given reports again without a new invite.
func (s *Store) SetReports(sub string, grants []string) (Reader, error) {
	grants, err := normalize(grants)
	if err != nil {
		return Reader{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.readerIndex(sub)
	if i < 0 {
		return Reader{}, ErrNotFound
	}
	prev := s.st.Readers
	s.st.Readers = clone(prev)
	s.st.Readers[i].Reports = grants
	if err := s.save(); err != nil {
		s.st.Readers = prev
		return Reader{}, err
	}
	r := s.st.Readers[i]
	r.Reports = clone(r.Reports)
	return r, nil
}

// RemoveReader deletes a reader and all their grants.
func (s *Store) RemoveReader(sub string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.readerIndex(sub)
	if i < 0 {
		return ErrNotFound
	}
	prev := s.st.Readers
	s.st.Readers = slices.Delete(clone(prev), i, i+1)
	if err := s.save(); err != nil {
		s.st.Readers = prev
		return err
	}
	return nil
}
