package returns

import (
	"context"
	"database/sql"
	"math"
	"os"
	"testing"

	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/store"
)

// Opt-in validation of the price-only inference against real notices:
// STOCKUP_DB=path to a database with returns built, STOCKUP_INFER_FROM/TO the period
// (inside the bundle archive, where notices exist). Reports how many real share-count
// actions the inference finds (recall) and how many of its finds are real (precision).
func TestInferenceAgainstNotices(t *testing.T) {
	path := os.Getenv("STOCKUP_DB")
	from, to := os.Getenv("STOCKUP_INFER_FROM"), os.Getenv("STOCKUP_INFER_TO")
	if path == "" || from == "" || to == "" {
		t.Skip("set STOCKUP_DB, STOCKUP_INFER_FROM and STOCKUP_INFER_TO")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := Rules{InferBefore: to, InferFactors: []float64{2, 2.5, 3, 4, 5, 10, 20}, InferMaxOpen: 0.75, InferTolerance: 0.08, InferCloseRange: 0.25,
		InferMinPrice: 2, OpenMinute: 555}

	// Listed dividends, which come off the previous close before the price test.
	divs := map[int64]map[string]float64{}
	drows, err := db.Query(`SELECT security_id, ex_date, dividend_paise FROM adjustments
		WHERE source = 'notice' AND dividend_paise IS NOT NULL AND ex_date BETWEEN ? AND ?`, from, to)
	if err != nil {
		t.Fatal(err)
	}
	for drows.Next() {
		var id, paise int64
		var d string
		drows.Scan(&id, &d, &paise)
		if divs[id] == nil {
			divs[id] = map[string]float64{}
		}
		divs[id][d] = float64(paise) / 100
	}
	drows.Close()

	// Real actions: applied notice adjustments with a share factor big enough to see.
	real := map[int64][]adjustment{}
	rows, err := db.Query(`SELECT security_id, ex_date, share_factor FROM adjustments
		WHERE source = 'notice' AND applied = 1 AND share_factor >= 1.45 AND ex_date BETWEEN ? AND ?`, from, to)
	if err != nil {
		t.Fatal(err)
	}
	nReal := 0
	for rows.Next() {
		var id int64
		var a adjustment
		rows.Scan(&id, &a.exDate, &a.shareFactor)
		real[id] = append(real[id], a)
		nReal++
	}
	rows.Close()

	prices, err := db.Query(`SELECT security_id, trade_date, open, close FROM prices_daily WHERE trade_date BETWEEN ? AND ? ORDER BY security_id, trade_date`,
		pit.MustDate(from).AddDays(-10).String(), to)
	if err != nil {
		t.Fatal(err)
	}
	bySec := map[int64][]priceRow{}
	for prices.Next() {
		var id int64
		var p priceRow
		prices.Scan(&id, &p.date, &p.open, &p.close)
		bySec[id] = append(bySec[id], p)
	}
	prices.Close()

	found, falsePos, wrongFactor := 0, 0, 0
	matched := map[int64]map[string]bool{}
	for id, ps := range bySec {
		for _, a := range inferred(ps, divs[id], r) {
			if a.exDate < from {
				continue
			}
			hit := false
			for _, n := range real[id] {
				if abs(pit.MustDate(n.exDate).DaysSince(pit.MustDate(a.exDate))) <= 5 {
					hit = true
					if math.Abs(math.Log(n.shareFactor/a.shareFactor)) > 0.05 {
						wrongFactor++
						t.Logf("wrong factor: security %d %s inferred ×%v, notice ×%v", id, a.exDate, a.shareFactor, n.shareFactor)
					}
					if matched[id] == nil {
						matched[id] = map[string]bool{}
					}
					matched[id][n.exDate] = true
				}
			}
			if hit {
				found++
			} else {
				falsePos++
				t.Logf("no notice: security %d %s ×%v (open/prev %.3f)", id, a.exDate, a.shareFactor, a.observed.Float64)
			}
		}
	}
	recalled := 0
	for _, m := range matched {
		recalled += len(m)
	}
	t.Logf("%s..%s: %d real share-count actions (factor ≥ 1.45); inference found %d of them; %d inferred with no notice; %d with the wrong factor",
		from, to, nReal, recalled, falsePos, wrongFactor)
	_ = sql.ErrNoRows
}
