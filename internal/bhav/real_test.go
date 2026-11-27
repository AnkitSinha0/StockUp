package bhav

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// TestRealFiles parses real NSE zips from a local folder, which are never committed:
//
//	STOCKUP_BHAV_SAMPLES=path/to/zips go test ./internal/bhav -run Real -v
//
// File names must contain the trading day as YYYYMMDD and say "legacy" or "udiff".
func TestRealFiles(t *testing.T) {
	dir := os.Getenv("STOCKUP_BHAV_SAMPLES")
	if dir == "" {
		t.Skip("set STOCKUP_BHAV_SAMPLES to a folder of real bhavcopy zips")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.zip"))
	re := regexp.MustCompile(`(legacy|udiff)_(\d{8})`)
	for _, p := range paths {
		m := re.FindStringSubmatch(filepath.Base(p))
		if m == nil {
			continue
		}
		d := pit.MustDate(m[2][0:4] + "-" + m[2][4:6] + "-" + m[2][6:8])
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(body, d, Format(m[1]))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
			continue
		}
		withISIN := 0
		for _, r := range f.Rows {
			if r.ISIN != "" {
				withISIN++
			}
		}
		lag := f.FileTime.Sub(d.At(15*60 + 30)) // after the 15:30 close
		t.Logf("%s: %d rows, %d bad, %d with ISIN, file written %s (%.1f h after close)",
			filepath.Base(p), len(f.Rows), len(f.Bad), withISIN, pit.FormatIST(f.FileTime), lag.Hours())
		for i, b := range f.Bad {
			if i == 5 {
				t.Logf("  ... %d more bad rows", len(f.Bad)-5)
				break
			}
			t.Logf("  bad line %d %s/%s: %s", b.Line, b.Symbol, b.Series, b.Reason)
		}
		if lag < 0 || lag > 5*24*time.Hour {
			t.Errorf("%s: file time %s is outside close..close+5 days", filepath.Base(p), pit.FormatIST(f.FileTime))
		}
	}
}
