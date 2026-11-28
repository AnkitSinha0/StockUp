package indexfile

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/raw"
)

// Source is the raw-store name for the downloaded index files.
const Source = "niftyindices"

// Report says what an import found.
type Report struct {
	Saved, AlreadySaved int      // inbox files copied into the raw store now / earlier
	Files               int      // raw files read
	Rows                int      // index values stored
	Bad                 []string // unreadable rows, "file line N: reason"
	Coverage            []Coverage
}

// Coverage is one index series' span and the years with no value.
type Coverage struct {
	Name, Series  string
	First, Last   string
	Days          int
	MissingYears  []int // calendar years between First and Last with no row at all
	MissingInside int   // trading days (from the price files) inside the span with no value
}

var keyUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Import copies every .csv in inbox into the raw store (unchanged; identical bytes are
// stored once), then rebuilds index_history from all saved index files. Two files that
// give different values for the same index, series and day are an error.
func Import(ctx context.Context, db *sql.DB, rs *raw.Store, inbox string) (Report, error) {
	var rep Report
	names, _ := filepath.Glob(filepath.Join(inbox, "*.csv"))
	sort.Strings(names)
	for _, p := range names {
		body, err := os.ReadFile(p)
		if err != nil {
			return rep, err
		}
		if _, _, err := Parse(body); err != nil {
			return rep, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		key := strings.Trim(keyUnsafe.ReplaceAllString(filepath.Base(p), "_"), "_.")
		f, err := rs.Save(ctx, Source, key, "file:"+filepath.Base(p), ".csv", body)
		if err != nil {
			return rep, err
		}
		if f.Duplicate {
			rep.AlreadySaved++
		} else {
			rep.Saved++
		}
	}

	keys, err := savedKeys(ctx, db)
	if err != nil {
		return rep, err
	}
	type cell struct {
		r    Row
		file string
		id   int64
	}
	all := map[string]cell{}
	for _, k := range keys {
		f, body, ok, err := rs.Latest(ctx, Source, k)
		if err != nil || !ok {
			return rep, fmt.Errorf("raw file %s: %v", k, err)
		}
		rep.Files++
		rows, bad, err := Parse(body)
		if err != nil {
			return rep, fmt.Errorf("%s: %w", k, err)
		}
		for _, b := range bad {
			rep.Bad = append(rep.Bad, fmt.Sprintf("%s line %d: %s", k, b.Line, b.Reason))
		}
		for _, r := range rows {
			id := r.Name + "|" + r.Series + "|" + r.Date.String()
			if prev, ok := all[id]; ok {
				if math.Abs(prev.r.Close-r.Close) > 0.005 {
					return rep, fmt.Errorf("%s %s on %s: %s says %.2f, %s says %.2f", r.Name, r.Series, r.Date, prev.file, prev.r.Close, k, r.Close)
				}
				continue
			}
			all[id] = cell{r, k, f.ID}
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM index_history`); err != nil {
		return rep, err
	}
	for _, c := range all {
		var o, h, l any
		if c.r.Series == Price {
			o, h, l = c.r.Open, c.r.High, c.r.Low
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO index_history(name, series, trade_date, open, high, low, close, raw_file_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.r.Name, c.r.Series, c.r.Date.String(), o, h, l, c.r.Close, c.id); err != nil {
			return rep, err
		}
		rep.Rows++
	}
	if err := tx.Commit(); err != nil {
		return rep, err
	}
	rep.Coverage, err = coverage(ctx, db)
	return rep, err
}

func savedKeys(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT logical_key FROM raw_files WHERE source = ? ORDER BY logical_key`, Source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// coverage reports each series' span, years with nothing, and trading days missing.
func coverage(ctx context.Context, db *sql.DB) ([]Coverage, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, series, MIN(trade_date), MAX(trade_date), count(*),
		group_concat(DISTINCT substr(trade_date, 1, 4)) FROM index_history GROUP BY name, series ORDER BY name, series`)
	if err != nil {
		return nil, err
	}
	var out []Coverage
	years := map[int]map[string]bool{}
	for rows.Next() {
		var c Coverage
		var ys string
		if err := rows.Scan(&c.Name, &c.Series, &c.First, &c.Last, &c.Days, &ys); err != nil {
			rows.Close()
			return nil, err
		}
		have := map[string]bool{}
		for _, y := range strings.Split(ys, ",") {
			have[y] = true
		}
		years[len(out)] = have
		out = append(out, c)
	}
	rows.Close()
	for i := range out {
		c := &out[i]
		var y0, y1 int
		fmt.Sscan(c.First[:4], &y0)
		fmt.Sscan(c.Last[:4], &y1)
		for y := y0; y <= y1; y++ {
			if !years[i][fmt.Sprint(y)] {
				c.MissingYears = append(c.MissingYears, y)
			}
		}
		// Trading days per NSE's price files, inside the span, without a value.
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM bhavcopy_days b WHERE b.status = 'ok' AND b.trade_date BETWEEN ? AND ?
			AND NOT EXISTS (SELECT 1 FROM index_history h WHERE h.name = ? AND h.series = ? AND h.trade_date = b.trade_date)`,
			c.First, c.Last, c.Name, c.Series).Scan(&c.MissingInside); err != nil {
			return nil, err
		}
	}
	return out, nil
}
