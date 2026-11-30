package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brennanMKE/Visitors/internal/auth"
	"github.com/brennanMKE/Visitors/internal/reports"
)

// stubGuard treats the X-Test-Sub header as the signed-in subject.
type stubGuard struct{}

func (stubGuard) Page(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Sub") == "" {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (stubGuard) API(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Sub") == "" {
			http.Error(w, `{"error":"not signed in"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (stubGuard) Identity(r *http.Request) (auth.Identity, bool) {
	s := r.Header.Get("X-Test-Sub")
	return auth.Identity{Subject: s}, s != ""
}

func (stubGuard) Routes(*http.ServeMux) {}

func newServer(t *testing.T, owner string) (http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	site := filepath.Join(dir, "logs.sstools.co")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "latest.html"), []byte("<p>report</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "latest.json"), []byte(`{"general":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Guard:    stubGuard{},
		OwnerSub: owner,
		Reports:  reports.New(dir),
		Web: fstest.MapFS{
			"index.html":    {Data: []byte("<!doctype html><div id=app></div>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return s.Handler(), dir
}

func get(h http.Handler, path, sub string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if sub != "" {
		r.Header.Set("X-Test-Sub", sub)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthorizationMatrix(t *testing.T) {
	h, _ := newServer(t, "owner")
	cases := []struct {
		path, sub string
		want      int
	}{
		{"/healthz", "", 200},
		{"/", "", 302},
		{"/assets/app.js", "", 302},
		{"/some/client/route", "", 302},
		{"/api/me", "", 401},
		{"/api/sites", "", 401},
		{"/reports/logs.sstools.co/latest.html", "", 302},

		{"/", "stranger", 200},
		{"/api/me", "stranger", 200},
		{"/api/sites", "stranger", 403},
		{"/reports/logs.sstools.co/latest.html", "stranger", 403},

		{"/api/sites", "owner", 200},
		{"/reports/logs.sstools.co/latest.html", "owner", 200},
		{"/reports/logs.sstools.co/2026-W01.html", "owner", 404},
		{"/reports/logs.sstools.co/latest", "owner", 404},
		{"/reports/..%2f..%2fetc/passwd", "owner", 404},
		{"/api/nope", "owner", 404},
	}
	for _, c := range cases {
		if got := get(h, c.path, c.sub).Code; got != c.want {
			t.Errorf("GET %s as %q = %d, want %d", c.path, c.sub, got, c.want)
		}
	}
}

func TestUnsetOwnerAdmitsNobody(t *testing.T) {
	h, _ := newServer(t, "")
	if got := get(h, "/api/sites", "anyone").Code; got != 403 {
		t.Fatalf("sites with no owner = %d, want 403", got)
	}
	w := get(h, "/api/me", "anyone")
	var me map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me["sub"] != "anyone" || me["owner"] != false || me["ownerConfigured"] != false {
		t.Fatalf("me = %v", me)
	}
}

func TestReportIsSandboxed(t *testing.T) {
	h, _ := newServer(t, "owner")
	w := get(h, "/reports/logs.sstools.co/latest.html", "owner")
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox allow-scripts allow-downloads;") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("report CSP = %q", csp)
	}
	// GoAccess's templates (Hogan) need eval; nothing may be fetched.
	if !strings.Contains(csp, "'unsafe-eval'") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("report CSP = %q", csp)
	}
	if !strings.Contains(w.Body.String(), "report") {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestSPAFallback(t *testing.T) {
	h, _ := newServer(t, "owner")
	w := get(h, "/site/logs.sstools.co", "owner")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "id=app") {
		t.Fatalf("fallback = %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Security-Policy") != appCSP {
		t.Fatal("SPA missing its CSP")
	}
}

func TestReportJSONIsADownload(t *testing.T) {
	h, _ := newServer(t, "owner")
	w := get(h, "/reports/logs.sstools.co/latest.json", "owner")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code=%d type=%q", w.Code, w.Header().Get("Content-Type"))
	}
	if got := w.Header().Get("Content-Disposition"); got != `attachment; filename="logs.sstools.co-latest.json"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	// Owner-only, like the page; other extensions are not served.
	if w := get(h, "/reports/logs.sstools.co/latest.json", "someone"); w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {
		t.Fatalf("non-owner code = %d", w.Code)
	}
	for _, p := range []string{"/reports/logs.sstools.co/latest", "/reports/logs.sstools.co/latest.csv", "/reports/logs.sstools.co/latest.json.html"} {
		if w := get(h, p, "owner"); w.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d", p, w.Code)
		}
	}
}
