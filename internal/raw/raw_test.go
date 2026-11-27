package raw

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/store"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	// Files are made read-only; let TempDir's cleanup delete them.
	rawDir := filepath.Join(dir, "raw")
	t.Cleanup(func() {
		filepath.WalkDir(rawDir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				os.Chmod(p, 0o644)
			}
			return nil
		})
	})
	return &Store{Dir: rawDir, DB: db, Now: func() time.Time { return time.Unix(1_800_000_000, 0) }}
}

func TestSameBytesStoredOnceCorrectionBecomesV2(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	first, err := s.Save(ctx, "nse_bhavcopy", "2026-11-27", "https://example/bhav.csv", ".csv", []byte("SYMBOL,CLOSE\r\nTCS,3500\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || first.Duplicate {
		t.Fatalf("first save = %+v", first)
	}

	again, err := s.Save(ctx, "nse_bhavcopy", "2026-11-27", "", ".csv", []byte("SYMBOL,CLOSE\r\nTCS,3500\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !again.Duplicate || again.ID != first.ID {
		t.Fatalf("identical bytes saved again: %+v", again)
	}

	fixed, err := s.Save(ctx, "nse_bhavcopy", "2026-11-27", "", ".csv", []byte("SYMBOL,CLOSE\r\nTCS,3501\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Version != 2 || fixed.Duplicate {
		t.Fatalf("correction = %+v, want version 2", fixed)
	}
	// Both versions remain on disk, byte for byte (CRLF kept).
	for _, f := range []File{first, fixed} {
		b, err := os.ReadFile(filepath.Join(s.Dir, filepath.FromSlash(f.RelPath)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "\r\n") {
			t.Errorf("%s: line endings changed", f.RelPath)
		}
	}
}

func TestVerifyCatchesTamperingAndOrphans(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	f, err := s.Save(ctx, "nse_bhavcopy", "2026-11-27", "", ".csv", []byte("a,b\n1,2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if n, probs, err := s.Verify(ctx); err != nil || n != 1 || len(probs) != 0 {
		t.Fatalf("clean store: n=%d probs=%v err=%v", n, probs, err)
	}

	// Saved files are read-only.
	p := filepath.Join(s.Dir, filepath.FromSlash(f.RelPath))
	if err := os.WriteFile(p, []byte("edited"), 0o644); err == nil {
		t.Error("write to a saved raw file succeeded; it should be read-only")
	}

	// Force a change anyway, and drop an unregistered file next to it.
	os.Chmod(p, 0o644)
	if err := os.WriteFile(p, []byte("a,b\n1,3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "stray.csv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, probs, err := s.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var changed, orphan bool
	for _, pr := range probs {
		changed = changed || strings.Contains(pr.Issue, "content changed")
		orphan = orphan || strings.Contains(pr.Issue, "not registered")
	}
	if !changed || !orphan {
		t.Fatalf("problems = %+v; want a content change and an orphan", probs)
	}
}

func TestUnsafeNamesRejected(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	cases := []struct{ source, key, ext string }{
		{"NSE", "2026-11-27", ".csv"},      // uppercase source
		{"nse", "../../etc", ".csv"},       // path traversal
		{"nse", "2026/11/27", ".csv"},      // slashes
		{"nse", "2026-11-27", "csv"},       // no dot
		{"nse", "2026-11-27", ".csv/../x"}, // traversal in ext
	}
	for _, c := range cases {
		if _, err := s.Save(ctx, c.source, c.key, "", c.ext, []byte("x")); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}
