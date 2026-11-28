package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/endings"
	"github.com/AnkitSinha0/stockup/internal/money"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/returns"
	"github.com/AnkitSinha0/stockup/internal/security"
)

// returnsShow prints a security's adjustments and its growth over a period, for spot
// checks against any site that shows adjusted prices.
func returnsShow(args []string) error {
	ctx := context.Background()
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("usage: stockup returns show SYMBOL [-from DATE] [-to DATE]")
	}
	sym, rest := strings.ToUpper(args[0]), args[1:]
	fs := flag.NewFlagSet("returns show", flag.ContinueOnError)
	fromF := fs.String("from", "", "first day (default: the security's first)")
	toF := fs.String("to", "", "last day (default: the newest stored day)")
	_, db, err := openDB(ctx, fs, rest)
	if err != nil {
		return err
	}
	defer db.Close()
	var newest string
	if err := db.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM price_files`).Scan(&newest); err != nil {
		return err
	}
	on := newest
	if *toF != "" {
		on = *toF
	}
	id, err := security.Resolve(ctx, db, security.NSESymbol, sym, pit.MustDate(on))
	if err != nil {
		return fmt.Errorf("%s on %s: %w", sym, on, err)
	}
	from, to := *fromF, on
	if from == "" {
		db.QueryRowContext(ctx, `SELECT MIN(trade_date) FROM prices_daily WHERE security_id = ?`, int64(id)).Scan(&from)
	}

	fmt.Printf("%s (security %d), %s → %s\n\nadjustments:\n", sym, id, from, to)
	rows, err := db.QueryContext(ctx, `SELECT ex_date, share_factor, dividend_paise, dividend_unknown, COALESCE(unadjusted, ''), source,
		check_status, observed_ratio, applied FROM adjustments WHERE security_id = ? AND ex_date BETWEEN ? AND ? ORDER BY ex_date`, int64(id), from, to)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ex, unadj, src, status string
		var f float64
		var div sql.NullInt64
		var unknown, applied int
		var obs sql.NullFloat64
		if err := rows.Scan(&ex, &f, &div, &unknown, &unadj, &src, &status, &obs, &applied); err != nil {
			rows.Close()
			return err
		}
		what := []string{}
		if f != 1 {
			what = append(what, fmt.Sprintf("shares ×%.4g", f))
		}
		if div.Valid {
			what = append(what, "dividend "+money.Paise(div.Int64).String())
		}
		if unknown == 1 {
			what = append(what, "dividend (amount unknown)")
		}
		if unadj != "" {
			what = append(what, "not adjusted: "+unadj)
		}
		check := status
		if obs.Valid {
			check += fmt.Sprintf(", open ÷ prev close %.3f", obs.Float64)
		}
		if applied == 0 {
			check += ", NOT APPLIED"
		}
		fmt.Printf("  %s  %-40s [%s; %s]\n", ex, strings.Join(what, ", "), src, check)
	}
	rows.Close()

	var price, total float64
	var n, flagged int
	var first, last sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT exp(SUM(ln(1 + price_return))), exp(SUM(ln(1 + total_return))), count(*),
		SUM(flags <> 0), MIN(prev_date), MAX(trade_date) FROM returns_daily WHERE security_id = ? AND trade_date > ? AND trade_date <= ?`,
		int64(id), from, to).Scan(&price, &total, &n, &flagged, &first, &last); err != nil {
		return fmt.Errorf("no returns built (run stockup returns build): %w", err)
	}
	years := float64(pit.MustDate(last.String).DaysSince(pit.MustDate(first.String))) / 365.25
	fmt.Printf("\n%d daily returns %s → %s (%d flagged)\n", n, first.String, last.String, flagged)
	fmt.Printf("  ₹100 became ₹%.2f with dividends reinvested (%.1f%% a year), ₹%.2f from price alone (%.1f%% a year)\n",
		100*total, 100*(math.Pow(total, 1/years)-1), 100*price, 100*(math.Pow(price, 1/years)-1))
	return nil
}

// endingsBuild decides how every security that stopped trading ended.
func endingsBuild(args []string) error {
	ctx := context.Background()
	c, db, err := openDB(ctx, flag.NewFlagSet("endings build", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := endings.Build(ctx, db, c.Endings)
	if err != nil {
		return err
	}
	fmt.Printf("%d securities with prices; %d stocks stopped trading (%d other securities that stopped, such as rights entitlements and funds, not judged):\n",
		s.Securities, s.Ended, s.Skipped)
	for _, k := range endings.AllKinds {
		fmt.Printf("  %-20s %5d   holder gets %.0f%% of the last price\n", k, s.ByKind[k], 100*c.Endings.Values[k])
	}
	return nil
}

// returnsBuild rebuilds adjustments and daily returns from prices and bundle contents.
func returnsBuild(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c, db, err := openDB(ctx, flag.NewFlagSet("returns build", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	defer db.Close()
	started := time.Now()
	s, err := returns.Build(ctx, db, c.Returns, func(format string, a ...any) { fmt.Printf(format+"\n", a...) })
	if err != nil {
		return err
	}
	fmt.Printf("built in %s\n", time.Since(started).Round(time.Second))
	fmt.Printf("adjustments: %d ex-dates (%d with a dividend amount, %d dividends of unknown amount, %d 'dividends' too big to be rupees, %d very large dividends confirmed by the open)\n",
		s.Adjustments, s.Dividends, s.DividendUnknown, s.DividendTooBig, s.DividendBigConfirmed)
	fmt.Printf("  share-count actions from notices: %d — confirmed by price %d, by NSE's ex-bonus flag %d, mismatch (not applied) %d, too small to check %d, no price nearby %d\n",
		s.ShareFactor, s.Confirmed, s.ExchangeFlag, s.Mismatch, s.Ambiguous, s.NoPrice)
	fmt.Printf("  notices dropped because NSE moved their ex-date: %d\n", s.Superseded)
	fmt.Printf("  demergers treated as value-neutral: %d; still not adjusted for (rights, other schemes): %d\n", s.SchemeValue, s.Unadjusted)
	fmt.Printf("  splits/bonuses inferred from prices: %d before %s, %d later on days no notice covered\n",
		s.Inferred-s.InferredAfter, c.Returns.InferBefore, s.InferredAfter)
	fmt.Printf("returns: %d over %d securities; %d after a long gap, %d unexplained big moves\n", s.Returns, s.Securities, s.Gaps, s.Jumps)
	return nil
}
