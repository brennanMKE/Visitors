// Package server is Visitors' HTTP surface. Everything except /healthz and
// the sign-in endpoints requires a signed-in visitor; reports and the report
// list additionally require the owner.
package server

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/brennanMKE/Visitors/internal/access"
	"github.com/brennanMKE/Visitors/internal/auth"
	"github.com/brennanMKE/Visitors/internal/reports"
)

// The SPA loads only its own files and frames only report pages. frame-src
// also allows data: because GoAccess's "Export as JSON" points its frame at a
// data: URL to download it (Safari checks that against frame-src). A data:
// document is opaque-origin and inherits the report frame's sandbox.
const appCSP = "default-src 'self'; frame-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'"

// GoAccess reports are self-contained pages with inline scripts and styles.
// `sandbox allow-scripts` runs them in an opaque origin, so script in a report
// cannot read this site's cookies or call its API even if a crafted log line
// ever got through GoAccess's escaping. Nothing may be fetched from anywhere.
//
// 'unsafe-eval' is required: GoAccess compiles its panel templates with Hogan,
// which uses new Function, and without it the report never leaves its loading
// screen ("No authentication provided."). The sandbox and default-src 'none'
// still contain it.
//
// allow-downloads lets the report's "Export as JSON" save a data: URL; a
// download can't read this site or reach the network either.
const reportCSP = "sandbox allow-scripts allow-downloads; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'self'"

// Server wires the routes.
type Server struct {
	Guard auth.Guard
	// OwnerSub is the admin: reads everything, manages readers and invites.
	OwnerSub string
	// Access holds readers and invites; nil means admin-only, invites off.
	Access  *access.Store
	BaseURL string
	// IssuerHost is the provider's host, shown to the admin: invitees need an account there.
	IssuerHost string
	Reports    *reports.Store
	// Web is the built SPA (web/dist).
	Web fs.FS
	Log *slog.Logger
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Handler returns the full route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.Guard.Routes(mux)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "ok\n")
	})

	api := func(h http.HandlerFunc) http.Handler { return s.Guard.API(h) }
	// Changes need sign-in, the admin, and a same-origin request.
	admin := func(h http.HandlerFunc) http.Handler { return s.Guard.API(s.adminOnly(h)) }
	change := func(h http.Handler) http.Handler { return auth.SameOrigin(s.BaseURL, h) }

	mux.Handle("GET /api/me", api(s.me))
	mux.Handle("GET /api/sites", api(s.sites))
	mux.Handle("GET /reports/{site}/{file}", s.Guard.Page(http.HandlerFunc(s.report)))

	mux.Handle("POST /api/invites/accept", change(api(s.acceptInvite)))
	mux.Handle("GET /api/admin/access", admin(s.adminAccess))
	mux.Handle("POST /api/admin/invites", change(admin(s.createInvite)))
	mux.Handle("DELETE /api/admin/invites/{id}", change(admin(s.revokeInvite)))
	mux.Handle("PUT /api/admin/readers/{sub}", change(admin(s.setReaderReports)))
	mux.Handle("DELETE /api/admin/readers/{sub}", change(admin(s.removeReader)))

	mux.Handle("GET /api/", http.NotFoundHandler())
	// Includes /invite/<token>: the SPA reads the token from the path.
	mux.Handle("GET /", s.Guard.Page(http.HandlerFunc(s.app)))

	return secureHeaders(mux)
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", appCSP)
		next.ServeHTTP(w, r)
	})
}

// Role is what a signed-in account may do.
type Role string

const (
	RoleAdmin  Role = "admin"  // OWNER_SUB: every report, manages access
	RoleReader Role = "reader" // accepted an invite: granted reports only
	RoleNone   Role = "none"   // signed in, nothing granted
)

func (s *Server) role(sub string) Role {
	switch {
	case sub == "":
		return RoleNone
	case s.OwnerSub != "" && sub == s.OwnerSub:
		return RoleAdmin
	case s.Access != nil:
		if _, ok := s.Access.Reader(sub); ok {
			return RoleReader
		}
	}
	return RoleNone
}

// canRead is the one authorization check for a report.
func (s *Server) canRead(sub, site, report string) bool {
	switch s.role(sub) {
	case RoleAdmin:
		return true
	case RoleReader:
		return s.Access.Can(sub, site, report)
	}
	return false
}

func (s *Server) subject(r *http.Request) string {
	id, _ := s.Guard.Identity(r)
	return id.Subject
}

func forbidden(w http.ResponseWriter) {
	auth.WriteJSON(w, http.StatusForbidden, map[string]string{"error": "not authorized"})
}

func (s *Server) adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.role(s.subject(r)) != RoleAdmin {
			forbidden(w)
			return
		}
		if s.Access == nil {
			auth.WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "invites are off: STATE_DIR is not set"})
			return
		}
		next(w, r)
	}
}

type meResponse struct {
	auth.Identity
	Role Role `json:"role"`
	// OwnerConfigured is false until OWNER_SUB is set; the SPA then shows the
	// visitor their subject so it can be copied into the config.
	OwnerConfigured bool `json:"ownerConfigured"`
	// Invites is whether reader invites are available (STATE_DIR set).
	Invites    bool   `json:"invites"`
	IssuerHost string `json:"issuerHost,omitempty"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	id, _ := s.Guard.Identity(r)
	auth.WriteJSON(w, http.StatusOK, meResponse{
		Identity:        id,
		Role:            s.role(id.Subject),
		OwnerConfigured: s.OwnerSub != "",
		Invites:         s.Access != nil,
		IssuerHost:      s.IssuerHost,
	})
}

// sites lists what the visitor may read: everything for the admin, granted
// reports for a reader (sites with none left out), 403 for anyone else.
func (s *Server) sites(w http.ResponseWriter, r *http.Request) {
	sub := s.subject(r)
	role := s.role(sub)
	if role == RoleNone {
		forbidden(w)
		return
	}
	list, err := s.Reports.List()
	if err != nil {
		s.Log.Error("listing reports", "err", err)
		auth.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list reports"})
		return
	}
	if role == RoleReader {
		list = s.filterSites(sub, list)
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"sites": list})
}

func (s *Server) filterSites(sub string, list []reports.Site) []reports.Site {
	out := []reports.Site{}
	for _, site := range list {
		var keep []reports.Report
		for _, rep := range site.Reports {
			if s.Access.Can(sub, site.Name, rep.Name) {
				keep = append(keep, rep)
			}
		}
		if len(keep) > 0 {
			out = append(out, reports.Site{Name: site.Name, Reports: keep})
		}
	}
	return out
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	site, file := r.PathValue("site"), r.PathValue("file")
	ext := path.Ext(file)
	name := strings.TrimSuffix(file, ext)
	if !s.canRead(s.subject(r), site, name) {
		// The same answer whether the report exists or not.
		http.Error(w, "not authorized", http.StatusForbidden)
		return
	}
	f, info, err := s.Reports.Open(site, name, ext)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	h := w.Header()
	h.Set("Content-Security-Policy", reportCSP)
	h.Set("Cache-Control", "private, no-cache")
	if ext == reports.JSON {
		h.Set("Content-Type", "application/json")
		// site and name are validated hostname / report shapes: no quotes to escape.
		h.Set("Content-Disposition", `attachment; filename="`+site+"-"+name+`.json"`)
	} else {
		h.Set("Content-Type", "text/html; charset=utf-8")
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// app serves the SPA: a real file when one matches, index.html otherwise so
// client-side routes survive a reload.
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p != "" && !strings.HasSuffix(p, "/") {
		if info, err := fs.Stat(s.Web, p); err == nil && !info.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				// Vite hashes these names, so they never change in place.
				w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.Web, p)
			return
		}
	}
	index, err := fs.ReadFile(s.Web, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "The web app has not been built. Run `make build`.", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(index)
}
