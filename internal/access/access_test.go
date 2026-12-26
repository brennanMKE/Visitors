package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "access.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestInviteAcceptGrantsReports(t *testing.T) {
	s, path := open(t)
	inv, token, err := s.CreateInvite(" Alice ", []string{"b.sstools.co/latest", "a.sstools.co/2026-W48", "b.sstools.co/latest"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Label != "Alice" || !slices.Equal(inv.Reports, []string{"a.sstools.co/2026-W48", "b.sstools.co/latest"}) {
		t.Fatalf("invite = %+v", inv)
	}
	if inv.TokenHash == token || inv.TokenHash != hashToken(token) {
		t.Fatal("token must be stored only as its hash")
	}

	if s.Can("alice", "a.sstools.co", "2026-W48") {
		t.Fatal("access before accepting")
	}
	r, err := s.Accept(token, "alice", "alice@example.com", "Alice A", t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if r.Label != "Alice" || r.Email != "alice@example.com" || len(r.Reports) != 2 {
		t.Fatalf("reader = %+v", r)
	}
	if !s.Can("alice", "a.sstools.co", "2026-W48") || !s.Can("alice", "b.sstools.co", "latest") {
		t.Fatal("granted reports not readable")
	}
	if s.Can("alice", "a.sstools.co", "latest") || s.Can("bob", "b.sstools.co", "latest") {
		t.Fatal("access beyond the grants")
	}
	if len(s.Invites()) != 0 {
		t.Fatal("accepted invite still pending")
	}

	// Single use.
	if _, err := s.Accept(token, "bob", "", "", t0.Add(time.Hour)); !errors.Is(err, ErrInvite) {
		t.Fatalf("second accept err = %v", err)
	}

	// Persisted.
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Can("alice", "b.sstools.co", "latest") {
		t.Fatal("grants not persisted")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %v, err = %v", info.Mode(), err)
	}
}

func TestSecondInviteAddsToExistingReader(t *testing.T) {
	s, _ := open(t)
	_, t1, _ := s.CreateInvite("Alice", []string{"a.sstools.co/latest"}, t0)
	_, t2, _ := s.CreateInvite("Alice again", []string{"b.sstools.co/latest"}, t0)
	if _, err := s.Accept(t1, "alice", "", "", t0); err != nil {
		t.Fatal(err)
	}
	r, err := s.Accept(t2, "alice", "", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Label != "Alice" || !slices.Equal(r.Reports, []string{"a.sstools.co/latest", "b.sstools.co/latest"}) {
		t.Fatalf("reader = %+v", r)
	}
	if len(s.Readers()) != 1 {
		t.Fatal("duplicate reader")
	}
}

func TestInviteExpiresAndRevokes(t *testing.T) {
	s, _ := open(t)
	_, token, _ := s.CreateInvite("x", []string{"a.sstools.co/latest"}, t0)
	if _, err := s.Accept(token, "x", "", "", t0.Add(InviteTTL)); !errors.Is(err, ErrInvite) {
		t.Fatalf("expired accept err = %v", err)
	}

	inv, token, _ := s.CreateInvite("y", nil, t0)
	if err := s.RevokeInvite(inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(token, "y", "", "", t0); !errors.Is(err, ErrInvite) {
		t.Fatalf("revoked accept err = %v", err)
	}
	if err := s.RevokeInvite(inv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double revoke err = %v", err)
	}
	for _, bad := range []string{"", "nope"} {
		if _, err := s.Accept(bad, "z", "", "", t0); !errors.Is(err, ErrInvite) {
			t.Fatalf("Accept(%q) err = %v", bad, err)
		}
	}
}

func TestGrantsAreValidated(t *testing.T) {
	s, _ := open(t)
	for _, g := range []string{"a.sstools.co", "a.sstools.co/../x", "../latest", "a.sstools.co/latest.html", "A_B/latest", "a.sstools.co/2026-W48/x"} {
		if _, _, err := s.CreateInvite("x", []string{g}, t0); !errors.Is(err, ErrInvalidGrant) {
			t.Errorf("grant %q err = %v", g, err)
		}
	}
}

func TestSetReportsAndRemove(t *testing.T) {
	s, _ := open(t)
	_, token, _ := s.CreateInvite("x", []string{"a.sstools.co/latest"}, t0)
	if _, err := s.Accept(token, "x", "", "", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetReports("x", nil); err != nil {
		t.Fatal(err)
	}
	if s.Can("x", "a.sstools.co", "latest") {
		t.Fatal("cleared grant still readable")
	}
	if _, ok := s.Reader("x"); !ok {
		t.Fatal("reader with no reports should remain")
	}
	if _, err := s.SetReports("x", []string{"b.sstools.co/2026-W01"}); err != nil || !s.Can("x", "b.sstools.co", "2026-W01") {
		t.Fatalf("set err = %v", err)
	}
	if err := s.RemoveReader("x"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Reader("x"); ok || s.Can("x", "b.sstools.co", "2026-W01") {
		t.Fatal("removed reader still present")
	}
	if _, err := s.SetReports("x", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set on removed err = %v", err)
	}
}

func TestOpenFailsOnUnwritableFolder(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing", "access.json")); err == nil {
		t.Fatal("expected an error for a missing folder")
	}
}
