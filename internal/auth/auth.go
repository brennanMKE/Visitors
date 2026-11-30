// Package auth signs the owner in through Portiko (accounts.sstools.co) and
// decides who may read reports.
//
// Two rules shape it:
//
//  1. Fail closed. Until the provider has been reached, every protected route
//     answers 503; nothing is ever served to an unauthenticated visitor because
//     sign-in happens to be unavailable.
//  2. Signed in is not authorized. Portiko says who someone is; only OWNER_SUB
//     says whose reports these are. Any other account gets 403.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/Kolonnade/Portiko/rp"
	"github.com/Kolonnade/Portiko/rp/session"

	"github.com/brennanMKE/Visitors/internal/config"
)

// Identity is what the app knows about the signed-in visitor: no tokens,
// nothing that could be written into a response by accident.
type Identity struct {
	Subject string `json:"sub"`
	Email   string `json:"email,omitempty"`
	Name    string `json:"name,omitempty"`
}

// Guard is the seam between the HTTP server and the relying party. *Auth is
// the production implementation; tests use a stub.
type Guard interface {
	// Page runs next for a signed-in visitor and redirects anyone else to sign in.
	Page(next http.Handler) http.Handler
	// API runs next for a signed-in visitor and answers anyone else 401 JSON.
	API(next http.Handler) http.Handler
	// Identity returns the visitor Page or API attached to the request.
	Identity(r *http.Request) (Identity, bool)
	// Routes mounts sign-in, callback and sign-out.
	Routes(mux *http.ServeMux)
}

// Auth binds to the provider in the background, so the process starts and
// answers health checks while the provider is unreachable.
type Auth struct {
	cfg    *config.Config
	log    *slog.Logger
	client atomic.Pointer[rp.Client]
	// HTTPClient reaches the provider; nil uses one with a timeout.
	HTTPClient *http.Client
}

var _ Guard = (*Auth)(nil)

// New returns an unbound Auth.
func New(cfg *config.Config, log *slog.Logger) *Auth { return &Auth{cfg: cfg, log: log} }

// Ready reports whether the provider has been reached.
func (a *Auth) Ready() bool { return a.client.Load() != nil }

// Start binds to the provider, retrying with backoff until ctx ends.
func (a *Auth) Start(ctx context.Context) {
	go func() {
		wait := time.Second
		for {
			err := a.bind(ctx)
			if err == nil {
				a.log.Info("sign-in ready", "issuer", a.cfg.Issuer, "client_id", a.cfg.ClientID)
				return
			}
			a.log.Warn("sign-in unavailable; retrying", "issuer", a.cfg.Issuer, "in", wait, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, time.Minute)
		}
	}()
}

// bind discovers the provider.
//
// Sessions are in memory: Visitors is one process with no database and one
// reader, so the cost is signing in again after a deploy.
func (a *Auth) bind(ctx context.Context) error {
	hc := a.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	client, err := rp.New(ctx, rp.Config{
		Issuer:       a.cfg.Issuer,
		ClientID:     a.cfg.ClientID,
		ClientSecret: a.cfg.ClientSecret,
		RedirectURL:  a.cfg.BaseURL + "/auth/callback",
		Sessions:     session.NewMemoryStore(),
		Scopes:       []string{"profile", "email"},
		HTTPClient:   hc,
		Insecure:     a.cfg.Insecure,
		CookieKey:    deriveKey(a.cfg.CookieKey, "rp cookies"),
	})
	if err != nil {
		return err
	}
	a.client.Store(client)
	return nil
}

// deriveKey gives each use of PORTIKO_CRYPTO_KEY its own 32-byte key.
func deriveKey(root []byte, purpose string) []byte {
	h := sha256.New()
	h.Write([]byte("visitors " + purpose + "\x00"))
	h.Write(root)
	return h.Sum(nil)
}

// bound runs h with the client, or answers 503 while the provider is unreachable.
func (a *Auth) bound(h func(*rp.Client) http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := a.client.Load()
		if c == nil {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Sign-in is unavailable right now. Try again in a minute.", http.StatusServiceUnavailable)
			return
		}
		h(c).ServeHTTP(w, r)
	})
}

func (a *Auth) Page(next http.Handler) http.Handler {
	return a.bound(func(c *rp.Client) http.Handler { return c.RequireUser(next) })
}

func (a *Auth) API(next http.Handler) http.Handler {
	return a.bound(func(c *rp.Client) http.Handler { return c.RequireUserAPI(next) })
}

func (a *Auth) Identity(r *http.Request) (Identity, bool) {
	s, ok := rp.SessionFrom(r.Context())
	if !ok {
		return Identity{}, false
	}
	return Identity{Subject: s.Subject, Email: s.Email, Name: s.Name}, true
}

// Routes mounts the relying-party endpoints. /auth/login is fixed by
// rp.RequireUser, which redirects there.
func (a *Auth) Routes(mux *http.ServeMux) {
	mux.Handle("GET /auth/login", a.bound(func(c *rp.Client) http.Handler { return c.LoginHandler() }))
	mux.Handle("GET /auth/callback", a.bound(func(c *rp.Client) http.Handler { return c.CallbackHandler() }))
	mux.Handle("POST /auth/backchannel", a.bound(func(c *rp.Client) http.Handler { return c.BackchannelLogoutHandler() }))
	// POST only, from this origin: a GET sign-out could be triggered by an <img> anywhere.
	mux.Handle("POST /auth/logout", a.bound(func(c *rp.Client) http.Handler {
		return SameOrigin(a.cfg.BaseURL, c.EndSessionHandler("/"))
	}))
}

// SameOrigin refuses a state-changing request sent by another site's page.
func SameOrigin(baseURL string, next http.Handler) http.Handler {
	want := ""
	if u, err := url.Parse(baseURL); err == nil {
		want = u.Scheme + "://" + u.Host
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			if o != want {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		} else if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Owner runs next only for the configured owner. Unset OWNER_SUB admits nobody.
func Owner(g Guard, ownerSub string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := g.Identity(r)
		if !ok || ownerSub == "" || id.Subject != ownerSub {
			WriteJSON(w, http.StatusForbidden, map[string]string{"error": "not authorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WriteJSON writes v as an uncacheable JSON response.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
