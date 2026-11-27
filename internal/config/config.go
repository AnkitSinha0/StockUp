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
	"strings"
	"time"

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
	File       string // absolute path of the file this was loaded from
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
	MinGap    time.Duration
	UserAgent string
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
}
type filePaths struct {
	DataDir *string `yaml:"data_dir"`
	DBFile  *string `yaml:"db_file"`
}
type fileFetch struct {
	MinGapSeconds *int    `yaml:"min_gap_seconds"`
	UserAgent     *string `yaml:"user_agent"`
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

	if len(errs) > 0 {
		return nil, fmt.Errorf("%s has %d problem(s):\n%w", abs, len(errs), errors.Join(errs...))
	}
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
}

// rulesFormat changes when the rulesView layout changes, so old and new hashes can
// never collide by accident.
const rulesFormat = 1

// RulesHash returns the sha256 of the canonical JSON form of the decision-relevant
// settings, plus that canonical form. Comments, key order, paths and fetch settings do
// not affect it: they are decoded away or excluded before hashing.
func (c *Config) RulesHash() (hash string, canonical []byte) {
	canonical, err := json.Marshal(rulesView{Version: rulesFormat, Market: c.Market, Disclosure: c.Disclosure})
	if err != nil {
		// Only plain ints are marshalled; this cannot fail.
		panic(fmt.Sprintf("marshal rules view: %v", err))
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), canonical
}
