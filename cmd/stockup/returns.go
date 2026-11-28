package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/AnkitSinha0/stockup/internal/returns"
)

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
	fmt.Printf("adjustments: %d ex-dates (%d with a dividend amount, %d dividends of unknown amount, %d 'dividends' too big to be rupees)\n",
		s.Adjustments, s.Dividends, s.DividendUnknown, s.DividendTooBig)
	fmt.Printf("  share-count actions: %d — confirmed by price %d, mismatch (not applied) %d, too small to check %d, no price nearby %d\n",
		s.ShareFactor, s.Confirmed, s.Mismatch, s.Ambiguous, s.NoPrice)
	fmt.Printf("  with rights or schemes not adjusted for: %d\n", s.Unadjusted)
	fmt.Printf("returns: %d over %d securities; %d after a long gap, %d unexplained big moves\n", s.Returns, s.Securities, s.Gaps, s.Jumps)
	return nil
}
