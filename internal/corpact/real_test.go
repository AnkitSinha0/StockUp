package corpact

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/bundle"
	"github.com/AnkitSinha0/stockup/internal/pit"
)

// Opt-in survey: STOCKUP_BUNDLE_DIR=data/raw/nse_pr_bundle. Parses every distinct
// equity notice with an ex-date and lists what no rule understood.
func TestRealPurposes(t *testing.T) {
	dir := os.Getenv("STOCKUP_BUNDLE_DIR")
	if dir == "" {
		t.Skip("set STOCKUP_BUNDLE_DIR to the raw bundle folder")
	}
	keep := map[string]bool{"EQ": true, "BE": true, "BZ": true}
	seen := map[string]bool{}
	unparsed := map[string]int{}
	kinds := map[Kind]int{}
	var notices, unknownDiv, withUnparsed int
	zips, _ := filepath.Glob(filepath.Join(dir, "*", "*.zip"))
	for _, z := range zips {
		d, err := pit.ParseDate(filepath.Base(filepath.Dir(z)))
		if err != nil {
			continue
		}
		body, _ := os.ReadFile(z)
		b, err := bundle.Open(body, d)
		if err != nil {
			t.Fatal(err)
		}
		bc, _ := b.Read(bundle.CorporateActions)
		ns, _, _ := bundle.ParseBC(bc)
		for _, n := range ns {
			if !keep[n.Series] || n.ExOn.IsZero() {
				continue
			}
			k := n.Symbol + "|" + n.ExOn.String() + "|" + strings.ToUpper(strings.Join(strings.Fields(n.Purpose), " "))
			if seen[k] {
				continue
			}
			seen[k] = true
			notices++
			p := Parse(n.Purpose)
			for _, a := range p.Actions {
				kinds[a.Kind]++
				if a.Kind == Dividend && a.Amount == nil {
					unknownDiv++
				}
			}
			if len(p.Unparsed) > 0 {
				withUnparsed++
			}
			for _, u := range p.Unparsed {
				unparsed[u]++
			}
		}
	}
	t.Logf("%d distinct notices from %d bundles; actions %v; dividends without amount %d; notices with unparsed parts %d",
		notices, len(zips), kinds, unknownDiv, withUnparsed)
	var us []string
	for u, c := range unparsed {
		us = append(us, u+"  ×"+strconv.Itoa(c))
	}
	sort.Strings(us)
	for _, u := range us {
		t.Log("unparsed:", u)
	}
}
