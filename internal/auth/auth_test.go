package auth

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brennanMKE/Visitors/internal/config"
)

func TestUnboundFailsClosed(t *testing.T) {
	a := New(&config.Config{BaseURL: "https://logs.sstools.co"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	reached := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })

	mux := http.NewServeMux()
	a.Routes(mux)
	mux.Handle("GET /page", a.Page(next))
	mux.Handle("GET /api", a.API(next))

	for _, c := range []struct{ method, path string }{
		{"GET", "/page"}, {"GET", "/api"}, {"GET", "/auth/login"}, {"GET", "/auth/callback"}, {"POST", "/auth/logout"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s = %d, want 503", c.method, c.path, w.Code)
		}
	}
	if reached {
		t.Fatal("a protected handler ran with no provider")
	}
}

func TestSameOrigin(t *testing.T) {
	h := SameOrigin("https://logs.sstools.co", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	for _, c := range []struct {
		origin, site string
		want         int
	}{
		{"https://logs.sstools.co", "", 200},
		{"", "same-origin", 200},
		{"", "", 200}, // a non-browser client; it has no cookie to abuse
		{"https://evil.example", "", 403},
		{"", "cross-site", 403},
		{"", "same-site", 403},
	} {
		r := httptest.NewRequest("POST", "/auth/logout", nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("origin=%q site=%q = %d, want %d", c.origin, c.site, w.Code, c.want)
		}
	}
}

func TestOwner(t *testing.T) {
	g := stub("alice")
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, c := range []struct {
		owner string
		want  int
	}{{"alice", 200}, {"bob", 403}, {"", 403}} {
		w := httptest.NewRecorder()
		Owner(g, c.owner, ok).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != c.want {
			t.Errorf("owner=%q = %d, want %d", c.owner, w.Code, c.want)
		}
	}
}

type stub string

func (s stub) Page(h http.Handler) http.Handler { return h }
func (s stub) API(h http.Handler) http.Handler  { return h }
func (s stub) Routes(*http.ServeMux)            {}
func (s stub) Identity(*http.Request) (Identity, bool) {
	return Identity{Subject: string(s)}, true
}
