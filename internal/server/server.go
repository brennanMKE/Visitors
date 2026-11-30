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
	Guard    auth.Guard
	OwnerSub string
	Reports  *reports.Store
	// Web is the built SPA (web/dist).
	Web fs.FS
	Log *slog.Logger
}

// Handler returns the full route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.Guard.Routes(mux)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "ok\n")
	})

	mux.Handle("GET /api/me", s.Guard.API(http.HandlerFunc(s.me)))
	mux.Handle("GET /api/sites", s.Guard.API(auth.Owner(s.Guard, s.OwnerSub, http.HandlerFunc(s.sites))))
	mux.Handle("GET /reports/{site}/{file}", s.Guard.Page(auth.Owner(s.Guard, s.OwnerSub, http.HandlerFunc(s.report))))
	mux.Handle("GET /api/", http.NotFoundHandler())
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

type meResponse struct {
	auth.Identity
	// Owner is whether this visitor may read reports.
	Owner bool `json:"owner"`
	// OwnerConfigured is false until OWNER_SUB is set; the SPA then shows the
	// visitor their subject so it can be copied into the config.
	OwnerConfigured bool `json:"ownerConfigured"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	id, _ := s.Guard.Identity(r)
	auth.WriteJSON(w, http.StatusOK, meResponse{
		Identity:        id,
		Owner:           s.OwnerSub != "" && id.Subject == s.OwnerSub,
		OwnerConfigured: s.OwnerSub != "",
	})
}

func (s *Server) sites(w http.ResponseWriter, _ *http.Request) {
	list, err := s.Reports.List()
	if err != nil {
		s.Log.Error("listing reports", "err", err)
		auth.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list reports"})
		return
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"sites": list})
}

// report serves <report>.html as a sandboxed page, or <report>.json, GoAccess's
// data export, as a download: the header's "Download JSON", which works in
// every browser, unlike the report's own data: URL export.
func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	site, file := r.PathValue("site"), r.PathValue("file")
	ext := path.Ext(file)
	name := strings.TrimSuffix(file, ext)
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
