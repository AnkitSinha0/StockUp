package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AnkitSinha0/stockup/internal/indexfile"
	"github.com/AnkitSinha0/stockup/internal/raw"
)

// indicesNames lists every index name in the bundles with the dates it was printed
// under, so the aliases in config can be checked against what NSE really wrote.
func indicesNames(args []string) error {
	ctx := context.Background()
	fs := flag.NewFlagSet("indices names", flag.ContinueOnError)
	match := fs.String("match", "", "only names containing this text (any case)")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	defer db.Close()
	alias := map[string]string{}
	for id, names := range c.Indices {
		for _, n := range names {
			alias[n] = id
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT name, MIN(trade_date), MAX(trade_date), count(*) FROM index_daily
		WHERE name LIKE '%' || ? || '%' GROUP BY name ORDER BY MIN(trade_date), name`, *match)
	if err != nil {
		return err
	}
	defer rows.Close()
	fmt.Printf("%-22s %-10s   %-10s %6s  %s\n", "name", "first", "last", "days", "alias")
	for rows.Next() {
		var name, first, last string
		var n int
		if err := rows.Scan(&name, &first, &last, &n); err != nil {
			return err
		}
		fmt.Printf("%-22s %s → %s %6d  %s\n", name, first, last, n, alias[name])
	}
	return rows.Err()
}

// indicesImport reads the index files downloaded by hand from niftyindices.com.
func indicesImport(args []string) error {
	ctx := context.Background()
	fs := flag.NewFlagSet("indices import", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder with the downloaded files (default: data/inbox/tri)")
	c, db, err := openDB(ctx, fs, args)
	if err != nil {
		return err
	}
	defer db.Close()
	if *dir == "" {
		*dir = filepath.Join(c.Paths.DataDir, "inbox", "tri")
	}
	rep, err := indexfile.Import(ctx, db, &raw.Store{Dir: c.Paths.RawDir(), DB: db}, *dir)
	fmt.Printf("%d new file(s) saved to the raw store (%d already there); %d file(s) read, %d index value(s) stored\n",
		rep.Saved, rep.AlreadySaved, rep.Files, rep.Rows)
	for _, b := range rep.Bad {
		fmt.Println("  unreadable:", b)
	}
	if err != nil {
		return err
	}
	for _, cv := range rep.Coverage {
		missing := "none"
		if len(cv.MissingYears) > 0 {
			var ys []string
			for _, y := range cv.MissingYears {
				ys = append(ys, fmt.Sprint(y))
			}
			missing = strings.Join(ys, ", ")
		}
		fmt.Printf("  %-12s %-17s %s → %s  %5d days; years missing: %s; trading days missing inside: %d\n",
			cv.Name, cv.Series, cv.First, cv.Last, cv.Days, missing, cv.MissingInside)
	}
	return nil
}

// indicesShow prints an alias's series, joined across NSE's renames, and checks it has
// no day with two names and no gap longer than a few days.
func indicesShow(args []string) error {
	ctx := context.Background()
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: stockup indices show ALIAS [-days N]")
	}
	id, rest := args[0], args[1:]
	fs := flag.NewFlagSet("indices show", flag.ContinueOnError)
	n := fs.Int("days", 10, "last N days to print")
	c, db, err := openDB(ctx, fs, rest)
	if err != nil {
		return err
	}
	defer db.Close()
	names, ok := c.Indices[id]
	if !ok {
		var ids []string
		for k := range c.Indices {
			ids = append(ids, k)
		}
		sort.Strings(ids)
		return fmt.Errorf("no index alias %q in config (have: %s)", id, strings.Join(ids, ", "))
	}
	ph := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")
	q := `SELECT trade_date, name, close FROM index_daily WHERE name IN (` + ph + `) ORDER BY trade_date, name`
	var qa []any
	for _, nm := range names {
		qa = append(qa, nm)
	}
	rows, err := db.QueryContext(ctx, q, qa...)
	if err != nil {
		return err
	}
	type day struct {
		date, name string
		close      float64
	}
	var days []day
	doubles := 0
	for rows.Next() {
		var d day
		if err := rows.Scan(&d.date, &d.name, &d.close); err != nil {
			rows.Close()
			return err
		}
		if len(days) > 0 && days[len(days)-1].date == d.date {
			doubles++
			continue
		}
		days = append(days, d)
	}
	rows.Close()
	if len(days) == 0 {
		return fmt.Errorf("no rows for %s (names %q)", id, names)
	}
	// Trading days with a bundle but no row for this index.
	var missing int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM bundle_files b WHERE b.trade_date BETWEEN ? AND ?
		AND NOT EXISTS (SELECT 1 FROM index_daily i WHERE i.trade_date = b.trade_date AND i.name IN (`+ph+`))`,
		append([]any{days[0].date, days[len(days)-1].date}, qa...)...).Scan(&missing); err != nil {
		return err
	}
	fmt.Printf("%s: %d days %s → %s; %d day(s) with two names, %d bundle day(s) missing it\n",
		id, len(days), days[0].date, days[len(days)-1].date, doubles, missing)
	var prev string
	for _, d := range days {
		if d.name != prev {
			fmt.Printf("  from %s printed as %q\n", d.date, d.name)
			prev = d.name
		}
	}
	start := len(days) - *n
	if start < 0 {
		start = 0
	}
	for _, d := range days[start:] {
		fmt.Printf("  %s %12.2f\n", d.date, d.close)
	}
	return nil
}
