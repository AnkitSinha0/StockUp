package bundle

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Opt-in survey of real bundles: STOCKUP_BUNDLE_DIR=data/raw/nse_pr_bundle (one folder
// per trading day). Every bundle must open, and every bc and pd row must parse.
func TestRealBundles(t *testing.T) {
	dir := os.Getenv("STOCKUP_BUNDLE_DIR")
	if dir == "" {
		t.Skip("set STOCKUP_BUNDLE_DIR to the raw bundle folder")
	}
	days, _ := filepath.Glob(filepath.Join(dir, "*"))
	sort.Strings(days)
	flags := map[string]int{}
	names := map[string]string{} // index name → first day seen
	var files, notices, indexRows, badRows int
	for _, dd := range days {
		d, err := pit.ParseDate(filepath.Base(dd))
		if err != nil {
			continue
		}
		zips, _ := filepath.Glob(filepath.Join(dd, "*.zip"))
		for _, z := range zips {
			body, err := os.ReadFile(z)
			if err != nil {
				t.Fatal(err)
			}
			b, err := Open(body, d)
			if err != nil {
				t.Errorf("%s: %v", z, err)
				continue
			}
			files++
			bc, _ := b.Read(CorporateActions)
			ns, bad, err := ParseBC(bc)
			if err != nil {
				t.Errorf("%s bc: %v", d, err)
			}
			for _, x := range bad {
				if badRows++; badRows < 20 {
					t.Errorf("%s bc line %d: %s", d, x.Line, x.Reason)
				}
			}
			notices += len(ns)
			pd, _ := b.Read(PriceData)
			idx, fl, bad, err := ParsePD(pd)
			if err != nil {
				t.Errorf("%s pd: %v", d, err)
			}
			for _, x := range bad {
				if badRows++; badRows < 20 {
					t.Errorf("%s pd line %d: %s", d, x.Line, x.Reason)
				}
			}
			indexRows += len(idx)
			for _, r := range idx {
				if _, ok := names[r.Name]; !ok {
					names[r.Name] = d.String()
				}
			}
			for _, f := range fl {
				flags[f.Flag]++
			}
		}
	}
	t.Logf("%d bundles, %d notices, %d index rows, %d bad rows", files, notices, indexRows, badRows)
	t.Logf("flags: %v", flags)
	var ns []string
	for n, first := range names {
		ns = append(ns, first+" "+n)
	}
	sort.Strings(ns)
	for _, n := range ns {
		t.Log("index first seen", n)
	}
}
