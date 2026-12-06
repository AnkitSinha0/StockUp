// Command stockup is a long-term stock-selection engine for NSE stocks.
// It advises; a human decides and places every order by hand. Not investment advice.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/AnkitSinha0/stockup/internal/config"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/raw"
	"github.com/AnkitSinha0/stockup/internal/store"
)

const usage = `stockup — long-term NSE stock selection (advice only; you place orders by hand)

Usage:
  stockup config check [-config path]   validate config, print the rules hash
  stockup migrate      [-config path]   create or upgrade the database
  stockup raw verify   [-config path]   re-hash every saved raw file, list orphans
  stockup fetch prices [-to DATE] [-limit N]
                                        download and store every missing daily price
                                        file (NSE bhavcopy) up to DATE (default today);
                                        safe to stop with Ctrl-C and run again
  stockup fetch bundles [-limit N]      download NSE's daily PR bundle (corporate actions,
                                        index closes) for every stored trading day
                                        since 2010, then ingest them; run after
                                        fetch prices
  stockup bundles ingest                ingest downloaded bundles (no downloads)
  stockup fetch lists [-offline]        download NSE's symbol-change, name-change,
                                        delisted and listed-company lists and import
                                        them (-offline: import the saved copies)
  stockup rebuild prices -out NEW.db    rebuild securities, prices and bundle contents
                                        into a new database from the raw store only
                                        (no downloads), e.g. after identity rules change
  stockup returns build                 rebuild adjustments (splits, bonuses, dividends,
                                        checked against prices) and daily total returns
  stockup returns show SYMBOL [-from DATE] [-to DATE]
                                        a stock's adjustments and its growth with and
                                        without dividends (for spot checks)
  stockup endings build                 decide how each security that stopped trading
                                        ended (delisted, merged, suspended...) and what
                                        a holder got
  stockup indices names [-match TEXT]   every index name in the bundles, with dates
  stockup indices show ALIAS [-days N]  an index series joined across NSE's renames
  stockup indices import [-dir PATH]    import index files (price index, TRI) downloaded
                                        by hand from niftyindices.com into data/inbox/tri
  stockup fetch filings [-for 7h] [-limit N] [-lists-only] [-symbols TCS,ITC]
                                        download NSE's monthly lists of company results
                                        and every XBRL results file they point at, then
                                        parse each file's headline numbers; resumable
  stockup filings ingest                rebuild the filings tables from the raw store
  stockup filings status                lists, files and parses stored
  stockup filings show SYMBOL [-period YYYY-MM-DD] [-view consolidated|standalone]
                                        a company's results filings; with -period, their
                                        headline numbers (for checks against published results)
  stockup prices status                 what's stored: days, securities, rows
  stockup prices show SYMBOL [-on DATE] [-days N]
                                        last N days of raw prices for a symbol

The default config is config/config.yaml under the current folder; every command takes
-config path.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return errors.New("no command")
	}
	cmd, rest := args[0], args[1:]
	if (cmd == "config" || cmd == "raw" || cmd == "fetch" || cmd == "prices" || cmd == "rebuild" || cmd == "bundles" || cmd == "returns" || cmd == "endings" || cmd == "indices" || cmd == "filings") && len(rest) > 0 {
		cmd, rest = cmd+" "+rest[0], rest[1:]
	}
	switch cmd {
	case "config check":
		return configCheck(rest)
	case "migrate":
		return migrate(rest)
	case "raw verify":
		return rawVerify(rest)
	case "fetch prices":
		return fetchPrices(rest)
	case "fetch bundles":
		return fetchBundles(rest)
	case "fetch lists":
		return fetchLists(rest)
	case "rebuild prices":
		return rebuildPrices(rest)
	case "bundles ingest":
		return bundlesIngest(rest)
	case "returns build":
		return returnsBuild(rest)
	case "endings build":
		return endingsBuild(rest)
	case "returns show":
		return returnsShow(rest)
	case "indices names":
		return indicesNames(rest)
	case "indices show":
		return indicesShow(rest)
	case "indices import":
		return indicesImport(rest)
	case "fetch filings":
		return fetchFilings(rest)
	case "filings ingest":
		return filingsIngest(rest)
	case "filings status":
		return filingsStatus(rest)
	case "filings show":
		return filingsShow(rest)
	case "prices status":
		return pricesStatus(rest)
	case "prices show":
		return pricesShow(rest)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	fmt.Print(usage)
	return fmt.Errorf("unknown command %q", cmd)
}

func loadConfig(name string, args []string) (*config.Config, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	path := fs.String("config", "config/config.yaml", "path to config.yaml")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("%s: unexpected arguments %v", name, fs.Args())
	}
	return config.Load(*path)
}

func configCheck(args []string) error {
	c, err := loadConfig("config check", args)
	if err != nil {
		return err
	}
	hash, canonical := c.RulesHash()
	fmt.Printf("config OK: %s\n", c.File)
	fmt.Printf("  data dir:    %s\n", c.Paths.DataDir)
	fmt.Printf("  database:    %s\n", c.Paths.DBFile)
	fmt.Printf("  fetch gap:   %s\n", c.Fetch.MinGap)
	fmt.Printf("  market open: %02d:%02d IST, close %02d:%02d IST\n",
		c.Market.OpenMinute/60, c.Market.OpenMinute%60, c.Market.CloseMinute/60, c.Market.CloseMinute%60)
	fmt.Printf("  rules hash:  %s\n", hash)
	fmt.Printf("  hashed text: %s\n", canonical)
	return nil
}

func migrate(args []string) error {
	c, err := loadConfig("migrate", args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := store.Open(ctx, c.Paths.DBFile)
	if err != nil {
		return err
	}
	defer db.Close()
	done, err := store.Migrate(ctx, db)
	for _, m := range done {
		fmt.Printf("applied %04d_%s\n", m.Version, m.Name)
	}
	if err != nil {
		return err
	}
	if len(done) == 0 {
		fmt.Println("database already up to date")
	}
	hash, canonical := c.RulesHash()
	if err := store.RecordRules(ctx, db, hash, canonical, time.Now()); err != nil {
		return err
	}
	fmt.Printf("database: %s\nrules hash recorded: %s\n", c.Paths.DBFile, hash)
	return nil
}

func rawVerify(args []string) error {
	c, err := loadConfig("raw verify", args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := store.Open(ctx, c.Paths.DBFile)
	if err != nil {
		return err
	}
	defer db.Close()
	s := &raw.Store{Dir: c.Paths.RawDir(), DB: db}
	n, problems, err := s.Verify(ctx)
	if err != nil {
		return err
	}
	for _, p := range problems {
		fmt.Printf("PROBLEM %s: %s\n", p.RelPath, p.Issue)
	}
	fmt.Printf("checked %d raw file(s) at %s, %d problem(s)\n", n, pit.FormatIST(time.Now()), len(problems))
	if len(problems) > 0 {
		return errors.New("raw store is not clean")
	}
	return nil
}
