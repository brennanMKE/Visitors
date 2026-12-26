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

	"github.com/brennanMKE/Visitors/internal/access"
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
	other := filepath.Join(dir, "sstools.co")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"latest.html", "2026-W48.html"} {
		if err := os.WriteFile(filepath.Join(other, f), []byte("<p>report</p>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	acc, err := access.Open(filepath.Join(t.TempDir(), "access.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Guard:    stubGuard{},
		OwnerSub: owner,
		Access:   acc,
		BaseURL:  "https://logs.sstools.co",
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
	if me["sub"] != "anyone" || me["role"] != "none" || me["ownerConfigured"] != false {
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

// send makes a same-origin request with a JSON body as sub.
func send(h http.Handler, method, path, sub, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://logs.sstools.co")
	if sub != "" {
		r.Header.Set("X-Test-Sub", sub)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestInviteFlow(t *testing.T) {
	h, _ := newServer(t, "owner")

	// Only the admin creates invites, and only from this origin.
	body := `{"label":"Alice","reports":["sstools.co/2026-W48"]}`
	if w := send(h, "POST", "/api/admin/invites", "alice", body); w.Code != 403 {
		t.Fatalf("reader create = %d", w.Code)
	}
	cross := httptest.NewRequest("POST", "/api/admin/invites", strings.NewReader(body))
	cross.Header.Set("Origin", "https://evil.example")
	cross.Header.Set("X-Test-Sub", "owner")
	cw := httptest.NewRecorder()
	h.ServeHTTP(cw, cross)
	if cw.Code != 403 {
		t.Fatalf("cross-origin create = %d", cw.Code)
	}
	if w := send(h, "POST", "/api/admin/invites", "owner", `{"reports":["../etc/latest"]}`); w.Code != 400 {
		t.Fatalf("bad grant = %d", w.Code)
	}

	w := send(h, "POST", "/api/admin/invites", "owner", body)
	if w.Code != 201 {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	var created struct {
		URL    string `json:"url"`
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	token, ok := strings.CutPrefix(created.URL, "https://logs.sstools.co/invite/")
	if !ok || len(token) < 40 {
		t.Fatalf("url = %q", created.URL)
	}
	if strings.Contains(get(h, "/api/admin/access", "owner").Body.String(), token) {
		t.Fatal("token visible after creation")
	}

	// The admin can't use up the link.
	if w := send(h, "POST", "/api/invites/accept", "owner", `{"token":"`+token+`"}`); w.Code != 409 {
		t.Fatalf("admin accept = %d", w.Code)
	}
	// Before accepting, Alice reads nothing.
	if got := get(h, "/reports/sstools.co/2026-W48.html", "alice").Code; got != 403 {
		t.Fatalf("pre-accept report = %d", got)
	}
	if w := send(h, "POST", "/api/invites/accept", "alice", `{"token":"`+token+`"}`); w.Code != 200 {
		t.Fatalf("accept = %d %s", w.Code, w.Body)
	}
	if w := send(h, "POST", "/api/invites/accept", "bob", `{"token":"`+token+`"}`); w.Code != 410 {
		t.Fatalf("reuse = %d", w.Code)
	}

	var me map[string]any
	_ = json.Unmarshal(get(h, "/api/me", "alice").Body.Bytes(), &me)
	if me["role"] != "reader" {
		t.Fatalf("me = %v", me)
	}

	// Exactly the granted report: listed, served; nothing else.
	var sites struct {
		Sites []reports.Site `json:"sites"`
	}
	_ = json.Unmarshal(get(h, "/api/sites", "alice").Body.Bytes(), &sites)
	if len(sites.Sites) != 1 || sites.Sites[0].Name != "sstools.co" || len(sites.Sites[0].Reports) != 1 || sites.Sites[0].Reports[0].Name != "2026-W48" {
		t.Fatalf("reader sites = %+v", sites.Sites)
	}
	for path, want := range map[string]int{
		"/reports/sstools.co/2026-W48.html":    200,
		"/reports/sstools.co/latest.html":      403,
		"/reports/logs.sstools.co/latest.html": 403,
		"/reports/logs.sstools.co/latest.json": 403,
		"/api/admin/access":                    403,
	} {
		if got := get(h, path, "alice").Code; got != want {
			t.Errorf("alice GET %s = %d, want %d", path, got, want)
		}
	}

	// The admin edits and removes.
	if w := send(h, "PUT", "/api/admin/readers/alice", "owner", `{"reports":["logs.sstools.co/latest"]}`); w.Code != 200 {
		t.Fatalf("set = %d %s", w.Code, w.Body)
	}
	if get(h, "/reports/sstools.co/2026-W48.html", "alice").Code != 403 || get(h, "/reports/logs.sstools.co/latest.json", "alice").Code != 200 {
		t.Fatal("grants not replaced")
	}
	if w := send(h, "DELETE", "/api/admin/readers/alice", "owner", ""); w.Code != 204 {
		t.Fatalf("remove = %d", w.Code)
	}
	if get(h, "/api/sites", "alice").Code != 403 {
		t.Fatal("removed reader still lists sites")
	}
}

func TestRevokeInvite(t *testing.T) {
	h, _ := newServer(t, "owner")
	w := send(h, "POST", "/api/admin/invites", "owner", `{"label":"x","reports":[]}`)
	var created struct {
		URL    string `json:"url"`
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if w := send(h, "DELETE", "/api/admin/invites/"+created.Invite.ID, "owner", ""); w.Code != 204 {
		t.Fatalf("revoke = %d", w.Code)
	}
	token := strings.TrimPrefix(created.URL, "https://logs.sstools.co/invite/")
	if w := send(h, "POST", "/api/invites/accept", "x", `{"token":"`+token+`"}`); w.Code != 410 {
		t.Fatalf("accept revoked = %d", w.Code)
	}
}

func TestInviteLinkServesTheApp(t *testing.T) {
	h, _ := newServer(t, "owner")
	if w := get(h, "/invite/abc", ""); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "/auth/login") {
		t.Fatalf("signed out = %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := get(h, "/invite/abc", "someone"); w.Code != 200 || !strings.Contains(w.Body.String(), "id=app") {
		t.Fatalf("signed in = %d", w.Code)
	}
}
