// Package reports reads the GoAccess output folder:
//
//	REPORTS_DIR/
//	  <site>/latest.html      all history, from the GoAccess persistent database
//	  <site>/2026-W48.html    one ISO week
//
// Only names matching that shape are listed or served. Everything is opened
// through an os.Root, so neither a crafted path nor a symlink can reach a file
// outside the folder.
package reports

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// LatestName is the all-history report each site carries.
const LatestName = "latest"

var (
	siteRE   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	reportRE = regexp.MustCompile(`^(latest|[0-9]{4}-W[0-9]{2})(-ai)?$`)
)

// ErrNotFound is returned for any name that is malformed or does not exist;
// callers answer 404 either way.
var ErrNotFound = errors.New("report not found")

// ValidSite reports whether s is a hostname-shaped folder name.
func ValidSite(s string) bool { return len(s) <= 253 && siteRE.MatchString(s) }

// AISuffix marks the AI-agent half of a report: "2026-W48-ai", "latest-ai".
// The plain name is the people half. See scripts/generate-reports.sh.
const AISuffix = "-ai"

// ValidReport reports whether s is "latest" or an ISO week like "2026-W48",
// optionally followed by AISuffix.
func ValidReport(s string) bool { return reportRE.MatchString(s) }

// Report is one HTML file.
type Report struct {
	Name     string    `json:"name"`
	Modified time.Time `json:"modified"`
	Size     int64     `json:"size"`
	// JSON is whether GoAccess also wrote <report>.json, its data export.
	JSON bool `json:"json"`
}

// Site is one folder and its reports: people reports (latest, then newest week
// first), then the same for AI agents.
type Site struct {
	Name    string   `json:"name"`
	Reports []Report `json:"reports"`
}

// Store reads one reports folder.
type Store struct {
	dir string
}

// New returns a Store for dir. The folder need not exist yet: before the first
// GoAccess run the list is simply empty.
func New(dir string) *Store { return &Store{dir: dir} }

func (s *Store) root() (*os.Root, error) { return os.OpenRoot(s.dir) }

// List returns every site that has at least one report, sorted by name.
func (s *Store) List() ([]Site, error) {
	root, err := s.root()
	if errors.Is(err, fs.ErrNotExist) {
		return []Site{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	sites := []Site{}
	for _, e := range entries {
		if !e.IsDir() || !ValidSite(e.Name()) {
			continue
		}
		reps, err := listSite(root, e.Name())
		if err != nil {
			return nil, err
		}
		if len(reps) > 0 {
			sites = append(sites, Site{Name: e.Name(), Reports: reps})
		}
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Name < sites[j].Name })
	return sites, nil
}

func listSite(root *os.Root, site string) ([]Report, error) {
	entries, err := fs.ReadDir(root.FS(), site)
	if err != nil {
		return nil, err
	}
	var reps []Report
	hasJSON := map[string]bool{}
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok && e.Type().IsRegular() {
			hasJSON[name] = true
		}
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".html")
		if !ok || !ValidReport(name) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed between ReadDir and Info
		}
		reps = append(reps, Report{Name: name, Modified: info.ModTime().UTC(), Size: info.Size()})
	}
	for i := range reps {
		reps[i].JSON = hasJSON[reps[i].Name]
	}
	// People before AI; within each, latest first, then newest week first.
	sort.Slice(reps, func(i, j int) bool {
		a, aAI := strings.CutSuffix(reps[i].Name, AISuffix)
		b, bAI := strings.CutSuffix(reps[j].Name, AISuffix)
		if aAI != bAI {
			return !aAI
		}
		if a == LatestName || b == LatestName {
			return a == LatestName && b != LatestName
		}
		return a > b // ISO weeks sort lexically
	})
	return reps, nil
}

// Formats a report can be opened in: the HTML page, or GoAccess's JSON export.
const (
	HTML = ".html"
	JSON = ".json"
)

// Open returns the named report in format (HTML or JSON). The caller closes it.
func (s *Store) Open(site, report, format string) (*os.File, fs.FileInfo, error) {
	if !ValidSite(site) || !ValidReport(report) || (format != HTML && format != JSON) {
		return nil, nil, ErrNotFound
	}
	root, err := s.root()
	if err != nil {
		return nil, nil, ErrNotFound
	}
	defer root.Close()

	f, err := root.Open(site + "/" + report + format)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, ErrNotFound
	}
	return f, info, nil
}
