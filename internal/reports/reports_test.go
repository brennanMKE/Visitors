package reports

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListSortsAndFilters(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "b.sstools.co", "2026-W47.html"))
	write(t, filepath.Join(dir, "b.sstools.co", "latest.html"))
	write(t, filepath.Join(dir, "b.sstools.co", "2026-W48.html"))
	write(t, filepath.Join(dir, "b.sstools.co", "notes.html"))    // not a report name
	write(t, filepath.Join(dir, "b.sstools.co", "2026-W49.json")) // JSON without a page: not listed
	write(t, filepath.Join(dir, "b.sstools.co", "2026-W48.json"))
	write(t, filepath.Join(dir, "b.sstools.co", "2026-W48-ai.html"))
	write(t, filepath.Join(dir, "b.sstools.co", "latest-ai.html"))
	write(t, filepath.Join(dir, "b.sstools.co", "latest-bots.html")) // not a report name
	write(t, filepath.Join(dir, "a.sstools.co", "latest.html"))
	write(t, filepath.Join(dir, "Not_A_Host", "latest.html"))
	if err := os.MkdirAll(filepath.Join(dir, "empty.sstools.co"), 0o755); err != nil {
		t.Fatal(err)
	}

	sites, err := New(dir).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 2 || sites[0].Name != "a.sstools.co" || sites[1].Name != "b.sstools.co" {
		t.Fatalf("sites = %+v", sites)
	}
	var got []string
	for _, r := range sites[1].Reports {
		got = append(got, r.Name)
	}
	want := []string{"latest", "2026-W48", "2026-W47", "latest-ai", "2026-W48-ai"}
	if len(got) != len(want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("reports = %v, want %v", got, want)
		}
	}
	if r := sites[1].Reports; r[0].JSON || !r[1].JSON || r[2].JSON {
		t.Fatalf("JSON flags = %+v", r)
	}
}

func TestListMissingDir(t *testing.T) {
	sites, err := New(filepath.Join(t.TempDir(), "nope")).List()
	if err != nil || len(sites) != 0 {
		t.Fatalf("sites=%v err=%v", sites, err)
	}
}

func TestOpenRejectsEscapes(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "reports")
	write(t, filepath.Join(dir, "a.sstools.co", "latest.html"))
	write(t, filepath.Join(parent, "secret.sstools.co", "latest.html"))
	// A symlinked site folder pointing outside the root must not be followed.
	if err := os.Symlink(filepath.Join(parent, "secret.sstools.co"), filepath.Join(dir, "link.sstools.co")); err != nil {
		t.Fatal(err)
	}

	s := New(dir)
	if f, _, err := s.Open("a.sstools.co", "latest", HTML); err != nil {
		t.Fatalf("valid open: %v", err)
	} else {
		f.Close()
	}
	for _, c := range [][2]string{
		{"..", "latest"},
		{"a.sstools.co", "../latest"},
		{"a.sstools.co/..", "latest"},
		{"link.sstools.co", "latest"},
		{"a.sstools.co", "2026-W99x"},
		{"a.sstools.co", "2026-W01"}, // well-formed but absent
	} {
		if f, _, err := s.Open(c[0], c[1], HTML); err == nil {
			f.Close()
			t.Errorf("Open(%q, %q) succeeded", c[0], c[1])
		}
	}
	for _, format := range []string{JSON, ".htm", "", "/../latest.html"} {
		if f, _, err := s.Open("a.sstools.co", "latest", format); err == nil {
			f.Close()
			t.Errorf("Open format %q succeeded", format)
		}
	}
}
