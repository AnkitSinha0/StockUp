// Package config loads config/config.yaml strictly and computes the rules hash.
//
// Strict means: unknown keys, missing keys, a second YAML document and out-of-range
// values all stop the program, and every problem is reported in one run. A lenient
// load would turn a typo into a silently disabled rule.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AnkitSinha0/stockup/internal/endings"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/returns"
	"gopkg.in/yaml.v3"
)

// MinFetchGapSeconds is the politeness floor from SPEC §2.5. It is a boundary, not a
// tuning knob, so a config asking for less is rejected rather than obeyed.
const MinFetchGapSeconds = 3

// Config is the validated configuration. Paths are absolute.
type Config struct {
	Paths      Paths
	Fetch      Fetch
	Market     Market
	Disclosure Disclosure
	Prices     Prices
	Bundle     Bundle
	Returns    returns.Rules
	Endings    endings.Rules
	Indices    map[string][]string // index id → names NSE printed it under over the years
	Filings    Filings
	File       string // absolute path of the file this was loaded from
}

// Filings configures company results filings (Phase 3, stockup fetch filings).
type Filings struct {
	HomeURL            string   // visited once per run first, like a browser, to receive cookies
	Referer            string   // the NSE page that normally calls the list APIs
	ResultsListURL     string   // template with {PERIOD} {FROM} {TO}
	IntegratedListURL  string   // template with {FROM} {TO} {SIZE}
	XBRLHosts          []string // an XBRL link is downloaded only from these hosts
	ResultsFrom        string   // first month (YYYY-MM) of the results API lists
	ResultsPeriods     []string // Quarterly, Annual, Half-Yearly
	IntegratedFrom     string   // first month (YYYY-MM) of the integrated API lists
	IntegratedPageSize int      // one request per month must return every row
	RelistDays         int      // a month's list is fetched again until this many days after it ends
}

// Prices controls the daily price files (NSE bhavcopies).
type Prices struct {
	StartDate          pit.Date // first trading day to download
	UDiFFFrom          pit.Date // first day read in the new UDiFF format; earlier days use the legacy file
	Series             []string `json:"series"` // trading series kept (EQ, BE, BZ); decision-relevant, so hashed
	PublishAfterMinute int      // today's file is requested only after this IST minute of the day
	PendingDays        int      // a missing file newer than this is "not published yet", not a holiday
	MissedSessionShare float64  // share of stocks whose previous close disagrees before a skipped weekend is fetched
	RenameWindowDays   int      // NSE's symbol-change list joins two symbols only within this many days
}

// Bundle controls NSE's daily "PR" bundle: the zip with that day's corporate actions
// (bc file), index closes and per-stock flags (pd file) and market caps. Operational.
type Bundle struct {
	StartDate pit.Date // first trading day NSE's archive has a bundle for
}

// Paths: where data lives. Operational, not part of the rules hash.
type Paths struct {
	DataDir string
	DBFile  string
}

// RawDir is where downloaded files are kept, never modified.
func (p Paths) RawDir() string { return filepath.Join(p.DataDir, "raw") }

// Fetch: how we talk to exchange websites. Operational, not part of the rules hash.
type Fetch struct {
	MinGap        time.Duration
	UserAgent     string
	Referer       string
	MaxRetries    int
	Timeout       time.Duration
	LegacyBhavURL string // template with {DD} {MON} {YYYY}
	UDiFFBhavURL  string // template with {YYYYMMDD}
	BundleURL     string // template with {DD} {MM} {YY}
	ListURL       string // template with {NAME}, the reference list's file name
}

// Market holds NSE trading hours as minutes after midnight, India time.
type Market struct {
	OpenMinute  int `json:"open_minute"`
	CloseMinute int `json:"close_minute"`
}

// Disclosure holds the legal publication deadlines, used when a publish time is unknown.
type Disclosure struct {
	QuarterlyDays int `json:"quarterly_days"`
	AnnualDays    int `json:"annual_days"`
}

// file* structs mirror the YAML. Pointers tell "missing" apart from "zero".
type fileConfig struct {
	Paths      *filePaths      `yaml:"paths"`
	Fetch      *fileFetch      `yaml:"fetch"`
	Market     *fileMarket     `yaml:"market"`
	Disclosure *fileDisclosure `yaml:"disclosure_deadlines"`
	Prices     *filePrices     `yaml:"prices"`
	Bundle     *fileBundle     `yaml:"pr_bundle"`
	Returns    *fileReturns    `yaml:"returns"`
	Endings    *fileEndings    `yaml:"endings"`
	Indices    *fileIndices    `yaml:"indices"`
	Filings    *fileFilings    `yaml:"filings"`
}
type fileFilings struct {
	HomeURL            *string  `yaml:"home_url"`
	Referer            *string  `yaml:"referer"`
	ResultsListURL     *string  `yaml:"results_list_url"`
	IntegratedListURL  *string  `yaml:"integrated_list_url"`
	XBRLHosts          []string `yaml:"xbrl_hosts"`
	ResultsFrom        *string  `yaml:"results_from"`
	ResultsPeriods     []string `yaml:"results_periods"`
	IntegratedFrom     *string  `yaml:"integrated_from"`
	IntegratedPageSize *int     `yaml:"integrated_page_size"`
	RelistDays         *int     `yaml:"relist_days"`
}
type fileEndings struct {
	ActiveDays          *int               `yaml:"active_days"`
	DelistingBeforeDays *int               `yaml:"delisting_before_days"`
	DelistingAfterDays  *int               `yaml:"delisting_after_days"`
	SchemeWindowDays    *int               `yaml:"scheme_window_days"`
	SecurityKinds       []string           `yaml:"security_kinds"`
	ReissueWindowDays   *int               `yaml:"reissue_window_days"`
	ReissuePriceDays    *int               `yaml:"reissue_price_only_days"`
	Values              map[string]float64 `yaml:"values"`
}
type fileReturns struct {
	CheckTolerance     *float64  `yaml:"check_tolerance"`
	MinCheckableFactor *float64  `yaml:"min_checkable_factor"`
	GapDays            *int      `yaml:"gap_days"`
	JumpRatio          *float64  `yaml:"jump_ratio"`
	MaxDividendShare   *float64  `yaml:"max_dividend_share"`
	InferFactors       []float64 `yaml:"infer_factors"`
	InferMaxOpen       *float64  `yaml:"infer_max_open"`
	InferTolerance     *float64  `yaml:"infer_tolerance"`
	InferCloseRange    *float64  `yaml:"infer_close_range"`
	InferAfter         *bool     `yaml:"infer_after_bundle_start"`
	InferMinPrice      *float64  `yaml:"infer_min_price"`
}
type fileIndices struct {
	Aliases map[string][]string `yaml:"aliases"`
}
type fileBundle struct {
	StartDate *string `yaml:"start_date"`
}
type filePrices struct {
	StartDate          *string  `yaml:"start_date"`
	UDiFFFrom          *string  `yaml:"udiff_from"`
	Series             []string `yaml:"series"`
	PublishAfter       *string  `yaml:"publish_after"`
	PendingDays        *int     `yaml:"pending_days"`
	MissedSessionShare *float64 `yaml:"missed_session_share"`
	RenameWindowDays   *int     `yaml:"rename_window_days"`
}
type filePaths struct {
	DataDir *string `yaml:"data_dir"`
	DBFile  *string `yaml:"db_file"`
}
type fileFetch struct {
	MinGapSeconds  *int    `yaml:"min_gap_seconds"`
	UserAgent      *string `yaml:"user_agent"`
	Referer        *string `yaml:"referer"`
	MaxRetries     *int    `yaml:"max_retries"`
	TimeoutSeconds *int    `yaml:"timeout_seconds"`
	LegacyBhavURL  *string `yaml:"legacy_bhavcopy_url"`
	UDiFFBhavURL   *string `yaml:"udiff_bhavcopy_url"`
	BundleURL      *string `yaml:"pr_bundle_url"`
	ListURL        *string `yaml:"reference_list_url"`
}
type fileMarket struct {
	OpenTime  *string `yaml:"open_time"`
	CloseTime *string `yaml:"close_time"`
}
type fileDisclosure struct {
	QuarterlyDays *int `yaml:"quarterly_days"`
	AnnualDays    *int `yaml:"annual_days"`
}

// Load reads, decodes and validates the config file at path.
func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("config path: %w", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return parse(raw, abs)
}

func parse(raw []byte, abs string) (*Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var f fileConfig
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: config file is empty", abs)
		}
		return nil, fmt.Errorf("%s: %w", abs, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: more than one YAML document (a stray '---'?)", abs)
	}

	dir := filepath.Dir(abs)
	c := &Config{File: abs}
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	// paths
	if f.Paths == nil {
		bad("paths: section missing")
	} else {
		c.Paths.DataDir = resolvePath(dir, f.Paths.DataDir, "paths.data_dir", bad)
		c.Paths.DBFile = resolvePath(dir, f.Paths.DBFile, "paths.db_file", bad)
	}

	// fetch
	if f.Fetch == nil {
		bad("fetch: section missing")
	} else {
		switch {
		case f.Fetch.MinGapSeconds == nil:
			bad("fetch.min_gap_seconds: missing")
		case *f.Fetch.MinGapSeconds < MinFetchGapSeconds:
			bad("fetch.min_gap_seconds: %d is below the politeness floor of %d s (SPEC §2.5)", *f.Fetch.MinGapSeconds, MinFetchGapSeconds)
		default:
			c.Fetch.MinGap = time.Duration(*f.Fetch.MinGapSeconds) * time.Second
		}
		if f.Fetch.UserAgent == nil || strings.TrimSpace(*f.Fetch.UserAgent) == "" {
			bad("fetch.user_agent: missing or empty")
		} else {
			c.Fetch.UserAgent = *f.Fetch.UserAgent
		}
		c.Fetch.Referer = text(f.Fetch.Referer, "fetch.referer", bad)
		switch {
		case f.Fetch.MaxRetries == nil:
			bad("fetch.max_retries: missing")
		case *f.Fetch.MaxRetries < 0 || *f.Fetch.MaxRetries > 5:
			bad("fetch.max_retries: %d is outside 0..5", *f.Fetch.MaxRetries)
		default:
			c.Fetch.MaxRetries = *f.Fetch.MaxRetries
		}
		switch {
		case f.Fetch.TimeoutSeconds == nil:
			bad("fetch.timeout_seconds: missing")
		case *f.Fetch.TimeoutSeconds < 5 || *f.Fetch.TimeoutSeconds > 300:
			bad("fetch.timeout_seconds: %d is outside 5..300", *f.Fetch.TimeoutSeconds)
		default:
			c.Fetch.Timeout = time.Duration(*f.Fetch.TimeoutSeconds) * time.Second
		}
		c.Fetch.LegacyBhavURL = urlTemplate(f.Fetch.LegacyBhavURL, "fetch.legacy_bhavcopy_url", []string{"{DD}", "{MON}", "{YYYY}"}, bad)
		c.Fetch.UDiFFBhavURL = urlTemplate(f.Fetch.UDiFFBhavURL, "fetch.udiff_bhavcopy_url", []string{"{YYYYMMDD}"}, bad)
		c.Fetch.BundleURL = urlTemplate(f.Fetch.BundleURL, "fetch.pr_bundle_url", []string{"{DD}", "{MM}", "{YY}"}, bad)
		c.Fetch.ListURL = urlTemplate(f.Fetch.ListURL, "fetch.reference_list_url", []string{"{NAME}"}, bad)
	}

	// pr_bundle
	if f.Bundle == nil {
		bad("pr_bundle: section missing")
	} else {
		c.Bundle.StartDate = date(f.Bundle.StartDate, "pr_bundle.start_date", bad)
	}

	// returns
	if f.Returns == nil {
		bad("returns: section missing")
	} else {
		share := func(v *float64, key string, lo, hi float64) float64 {
			switch {
			case v == nil:
				bad("%s: missing", key)
			case *v <= lo || *v >= hi:
				bad("%s: %v must be between %v and %v", key, *v, lo, hi)
			default:
				return *v
			}
			return 0
		}
		c.Returns.CheckTolerance = share(f.Returns.CheckTolerance, "returns.check_tolerance", 0, 1)
		c.Returns.MinCheckableFactor = share(f.Returns.MinCheckableFactor, "returns.min_checkable_factor", 1, 2)
		c.Returns.GapDays = days(f.Returns.GapDays, "returns.gap_days", bad)
		c.Returns.JumpRatio = share(f.Returns.JumpRatio, "returns.jump_ratio", 1, 10)
		c.Returns.MaxDividendShare = share(f.Returns.MaxDividendShare, "returns.max_dividend_share", 0, 1)
		c.Returns.InferMaxOpen = share(f.Returns.InferMaxOpen, "returns.infer_max_open", 0, 1)
		c.Returns.InferTolerance = share(f.Returns.InferTolerance, "returns.infer_tolerance", 0, 1)
		c.Returns.InferCloseRange = share(f.Returns.InferCloseRange, "returns.infer_close_range", 0, 1)
		c.Returns.InferMinPrice = share(f.Returns.InferMinPrice, "returns.infer_min_price", 0, 1000)
		if f.Returns.InferAfter == nil {
			bad("returns.infer_after_bundle_start: missing (true or false)")
		} else {
			c.Returns.InferAfter = *f.Returns.InferAfter
		}
		if len(f.Returns.InferFactors) == 0 {
			bad("returns.infer_factors: missing or empty")
		}
		for _, v := range f.Returns.InferFactors {
			if c.Returns.InferMaxOpen > 0 && 1/v >= c.Returns.InferMaxOpen {
				bad("returns.infer_factors: %v can't be seen below infer_max_open %v (1/%v = %.3f)", v, c.Returns.InferMaxOpen, v, 1/v)
			}
			c.Returns.InferFactors = append(c.Returns.InferFactors, v)
		}
	}

	// endings
	if f.Endings == nil {
		bad("endings: section missing")
	} else {
		c.Endings.ActiveDays = days(f.Endings.ActiveDays, "endings.active_days", bad)
		c.Endings.DelistingBeforeDays = days(f.Endings.DelistingBeforeDays, "endings.delisting_before_days", bad)
		switch v := f.Endings.DelistingAfterDays; {
		case v == nil:
			bad("endings.delisting_after_days: missing")
		case *v < 1 || *v > 3660:
			bad("endings.delisting_after_days: %d is outside 1..3660 days", *v)
		default:
			c.Endings.DelistingAfterDays = *v
		}
		c.Endings.SchemeWindowDays = days(f.Endings.SchemeWindowDays, "endings.scheme_window_days", bad)
		if len(f.Endings.SecurityKinds) == 0 {
			bad("endings.security_kinds: missing or empty")
		}
		for _, k := range f.Endings.SecurityKinds {
			switch k {
			case "equity", "rights", "fund", "partly_paid", "other", "unknown":
				c.Endings.SecurityKinds = append(c.Endings.SecurityKinds, k)
			default:
				bad("endings.security_kinds: %q is not a security kind", k)
			}
		}
		c.Endings.ReissueWindowDays = days(f.Endings.ReissueWindowDays, "endings.reissue_window_days", bad)
		c.Endings.ReissuePriceDays = days(f.Endings.ReissuePriceDays, "endings.reissue_price_only_days", bad)
		if c.Endings.ReissuePriceDays > c.Endings.ReissueWindowDays {
			bad("endings.reissue_price_only_days: %d is longer than reissue_window_days %d", c.Endings.ReissuePriceDays, c.Endings.ReissueWindowDays)
		}
		c.Endings.Values = map[string]float64{}
		for _, k := range endings.AllKinds {
			v, ok := f.Endings.Values[k]
			switch {
			case !ok:
				bad("endings.values.%s: missing", k)
			case v < 0 || v > 1:
				bad("endings.values.%s: %v must be between 0 and 1 (a share of the last price)", k, v)
			default:
				c.Endings.Values[k] = v
			}
		}
		for k := range f.Endings.Values {
			if _, ok := c.Endings.Values[k]; !ok {
				found := false
				for _, a := range endings.AllKinds {
					found = found || a == k
				}
				if !found {
					bad("endings.values.%s: not a known ending", k)
				}
			}
		}
	}

	// indices
	if f.Indices == nil || len(f.Indices.Aliases) == 0 {
		bad("indices.aliases: missing or empty")
	} else {
		c.Indices = map[string][]string{}
		owner := map[string]string{}
		for id, names := range f.Indices.Aliases {
			if len(names) == 0 {
				bad("indices.aliases.%s: no names", id)
			}
			for _, n := range names {
				if prev, dup := owner[n]; dup {
					bad("indices.aliases: %q is listed under both %s and %s", n, prev, id)
				}
				owner[n] = id
			}
			c.Indices[id] = names
		}
	}

	// prices
	if f.Prices == nil {
		bad("prices: section missing")
	} else {
		c.Prices.StartDate = date(f.Prices.StartDate, "prices.start_date", bad)
		c.Prices.UDiFFFrom = date(f.Prices.UDiFFFrom, "prices.udiff_from", bad)
		if !c.Prices.StartDate.IsZero() && !c.Prices.UDiFFFrom.IsZero() && c.Prices.UDiFFFrom.Before(c.Prices.StartDate) {
			bad("prices: udiff_from is before start_date")
		}
		if len(f.Prices.Series) == 0 {
			bad("prices.series: missing or empty")
		}
		seen := map[string]bool{}
		for _, s := range f.Prices.Series {
			u := strings.ToUpper(strings.TrimSpace(s))
			if len(u) != 2 || seen[u] {
				bad("prices.series: %q is not a 2-letter series or is repeated", s)
				continue
			}
			seen[u] = true
			c.Prices.Series = append(c.Prices.Series, u)
		}
		c.Prices.PublishAfterMinute = clockMinute(f.Prices.PublishAfter, "prices.publish_after", bad)
		c.Prices.PendingDays = days(f.Prices.PendingDays, "prices.pending_days", bad)
		c.Prices.RenameWindowDays = days(f.Prices.RenameWindowDays, "prices.rename_window_days", bad)
		switch {
		case f.Prices.MissedSessionShare == nil:
			bad("prices.missed_session_share: missing")
		case *f.Prices.MissedSessionShare <= 0 || *f.Prices.MissedSessionShare >= 1:
			bad("prices.missed_session_share: %v must be between 0 and 1 (a share, not a percent)", *f.Prices.MissedSessionShare)
		default:
			c.Prices.MissedSessionShare = *f.Prices.MissedSessionShare
		}
	}

	// market
	if f.Market == nil {
		bad("market: section missing")
	} else {
		c.Market.OpenMinute = clockMinute(f.Market.OpenTime, "market.open_time", bad)
		c.Market.CloseMinute = clockMinute(f.Market.CloseTime, "market.close_time", bad)
		if c.Market.OpenMinute >= 0 && c.Market.CloseMinute >= 0 && c.Market.OpenMinute >= c.Market.CloseMinute {
			bad("market: open_time must be before close_time")
		}
	}

	// disclosure deadlines
	if f.Disclosure == nil {
		bad("disclosure_deadlines: section missing")
	} else {
		c.Disclosure.QuarterlyDays = days(f.Disclosure.QuarterlyDays, "disclosure_deadlines.quarterly_days", bad)
		c.Disclosure.AnnualDays = days(f.Disclosure.AnnualDays, "disclosure_deadlines.annual_days", bad)
	}

	if f.Filings == nil {
		bad("filings: section missing")
	} else {
		ff := f.Filings
		c.Filings.HomeURL = urlTemplate(ff.HomeURL, "filings.home_url", nil, bad)
		c.Filings.Referer = urlTemplate(ff.Referer, "filings.referer", nil, bad)
		c.Filings.ResultsListURL = urlTemplate(ff.ResultsListURL, "filings.results_list_url", []string{"{PERIOD}", "{FROM}", "{TO}"}, bad)
		c.Filings.IntegratedListURL = urlTemplate(ff.IntegratedListURL, "filings.integrated_list_url", []string{"{FROM}", "{TO}", "{SIZE}"}, bad)
		if len(ff.XBRLHosts) == 0 {
			bad("filings.xbrl_hosts: missing or empty")
		}
		for _, h := range ff.XBRLHosts {
			if h == "" || strings.ContainsAny(h, "/: ") {
				bad("filings.xbrl_hosts: %q is not a bare host name", h)
			}
			c.Filings.XBRLHosts = append(c.Filings.XBRLHosts, strings.ToLower(h))
		}
		c.Filings.ResultsFrom = month(ff.ResultsFrom, "filings.results_from", bad)
		c.Filings.IntegratedFrom = month(ff.IntegratedFrom, "filings.integrated_from", bad)
		if len(ff.ResultsPeriods) == 0 {
			bad("filings.results_periods: missing or empty")
		}
		for _, p := range ff.ResultsPeriods {
			switch p {
			case "Quarterly", "Annual", "Half-Yearly":
				c.Filings.ResultsPeriods = append(c.Filings.ResultsPeriods, p)
			default:
				bad("filings.results_periods: %q is not Quarterly, Annual or Half-Yearly", p)
			}
		}
		switch v := ff.IntegratedPageSize; {
		case v == nil:
			bad("filings.integrated_page_size: missing")
		case *v < 100 || *v > 100000:
			bad("filings.integrated_page_size: %d is outside 100..100000", *v)
		default:
			c.Filings.IntegratedPageSize = *v
		}
		c.Filings.RelistDays = days(ff.RelistDays, "filings.relist_days", bad)
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("%s has %d problem(s):\n%w", abs, len(errs), errors.Join(errs...))
	}
	// Derived from other sections: inference covers the years before the bundle
	// archive, and an inferred action is known from the market open.
	c.Returns.InferBefore = c.Bundle.StartDate.String()
	c.Returns.OpenMinute = c.Market.OpenMinute
	// A reissued security's price is checked with the same tests as a split on its
	// ex-date (with a notice) or an inferred one (price only).
	c.Endings.CheckTolerance = c.Returns.CheckTolerance
	c.Endings.Factors = c.Returns.InferFactors
	c.Endings.Tolerance = c.Returns.InferTolerance
	c.Endings.CloseRange = c.Returns.InferCloseRange
	return c, nil
}

func resolvePath(dir string, v *string, key string, bad func(string, ...any)) string {
	if v == nil || strings.TrimSpace(*v) == "" {
		bad("%s: missing or empty", key)
		return ""
	}
	p := filepath.FromSlash(*v)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.Clean(p)
}

// clockMinute parses "HH:MM" into minutes after midnight, or returns -1 after reporting.
func clockMinute(v *string, key string, bad func(string, ...any)) int {
	if v == nil {
		bad("%s: missing", key)
		return -1
	}
	t, err := time.Parse("15:04", *v)
	if err != nil {
		bad("%s: %q is not HH:MM (24-hour)", key, *v)
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

func text(v *string, key string, bad func(string, ...any)) string {
	if v == nil || strings.TrimSpace(*v) == "" {
		bad("%s: missing or empty", key)
		return ""
	}
	return *v
}

func date(v *string, key string, bad func(string, ...any)) pit.Date {
	if v == nil {
		bad("%s: missing", key)
		return pit.Date{}
	}
	d, err := pit.ParseDate(*v)
	if err != nil {
		bad("%s: %v", key, err)
		return pit.Date{}
	}
	return d
}

// urlTemplate requires an https URL containing every placeholder the code fills in.
func urlTemplate(v *string, key string, placeholders []string, bad func(string, ...any)) string {
	s := text(v, key, bad)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "https://") {
		bad("%s: must start with https://", key)
	}
	for _, p := range placeholders {
		if !strings.Contains(s, p) {
			bad("%s: missing placeholder %s", key, p)
		}
	}
	return s
}

// month reads "YYYY-MM".
func month(v *string, key string, bad func(string, ...any)) string {
	if v == nil {
		bad("%s: missing", key)
		return ""
	}
	if _, err := time.Parse("2006-01", *v); err != nil || len(*v) != 7 {
		bad("%s: %q is not YYYY-MM", key, *v)
		return ""
	}
	return *v
}

func days(v *int, key string, bad func(string, ...any)) int {
	switch {
	case v == nil:
		bad("%s: missing", key)
		return 0
	case *v < 1 || *v > 366:
		bad("%s: %d is outside 1..366 days", key, *v)
		return 0
	}
	return *v
}

// rulesView is exactly what the rules hash covers. Adding a section here is a
// deliberate act: it changes every hash, which is the point.
type rulesView struct {
	Version    int        `json:"rules_format"`
	Market     Market     `json:"market"`
	Disclosure Disclosure `json:"disclosure_deadlines"`
	Series     []string   `json:"price_series"` // sorted: which series are kept decides which stocks exist
}

// rulesFormat changes when the rulesView layout changes, so old and new hashes can
// never collide by accident. 2: added price_series (Phase 1).
const rulesFormat = 2

// RulesHash returns the sha256 of the canonical JSON form of the decision-relevant
// settings, plus that canonical form. Comments, key order, list order, paths and fetch
// settings do not affect it: they are decoded away, sorted or excluded before hashing.
func (c *Config) RulesHash() (hash string, canonical []byte) {
	series := append([]string(nil), c.Prices.Series...)
	sort.Strings(series)
	canonical, err := json.Marshal(rulesView{Version: rulesFormat, Market: c.Market, Disclosure: c.Disclosure, Series: series})
	if err != nil {
		// Only plain ints are marshalled; this cannot fail.
		panic(fmt.Sprintf("marshal rules view: %v", err))
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), canonical
}
