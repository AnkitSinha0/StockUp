package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const good = `
paths:
  data_dir: ../data
  db_file: ../data/stockup.db
fetch:
  min_gap_seconds: 3
  user_agent: "test-agent"
  referer: "https://example.test/"
  max_retries: 3
  timeout_seconds: 30
  legacy_bhavcopy_url: "https://example.test/{YYYY}/{MON}/cm{DD}{MON}{YYYY}bhav.csv.zip"
  udiff_bhavcopy_url: "https://example.test/BhavCopy_{YYYYMMDD}.csv.zip"
  pr_bundle_url: "https://example.test/PR{DD}{MM}{YY}.zip"
  reference_list_url: "https://example.test/{NAME}"
market:
  open_time: "09:15"
  close_time: "15:30"
disclosure_deadlines:
  quarterly_days: 45
  annual_days: 60
prices:
  start_date: "2005-01-03"
  udiff_from: "2024-07-08"
  series: [EQ, BE, BZ]
  publish_after: "19:30"
  pending_days: 3
  missed_session_share: 0.5
  rename_window_days: 7
pr_bundle:
  start_date: "2010-01-04"
returns:
  check_tolerance: 0.25
  min_checkable_factor: 1.1
  gap_days: 30
  jump_ratio: 1.5
  max_dividend_share: 0.5
  infer_factors: [2, 5, 10]
  infer_max_open: 0.75
  infer_tolerance: 0.08
  infer_close_range: 0.25
  infer_after_bundle_start: true
  infer_min_price: 2
endings:
  active_days: 30
  delisting_before_days: 30
  delisting_after_days: 1100
  scheme_window_days: 60
  security_kinds: [equity, unknown]
  reissue_window_days: 90
  reissue_price_only_days: 30
  values: {delisted_voluntary: 1, merged: 1, relisted: 0, reissued: 1, reissued_unvalued: 0, delisted_compulsory: 0, liquidated: 0, suspended: 0, unexplained: 0}
indices:
  aliases:
    nifty50: ["S&P CNX Nifty", "Nifty 50"]
filings:
  home_url: "https://example.test/"
  referer: "https://example.test/page"
  results_list_url: "https://example.test/r?p={PERIOD}&f={FROM}&t={TO}"
  integrated_list_url: "https://example.test/i?f={FROM}&t={TO}&s={SIZE}"
  xbrl_hosts: [archive.example.test]
  results_from: "2018-09"
  results_periods: [Quarterly, Annual]
  integrated_from: "2025-01"
  integrated_page_size: 10000
  relist_days: 15
`

func load(t *testing.T, body string) (*Config, error) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestGoodConfigLoads(t *testing.T) {
	c, err := load(t, good)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Market.OpenMinute != 9*60+15 || c.Market.CloseMinute != 15*60+30 {
		t.Errorf("market minutes = %d/%d", c.Market.OpenMinute, c.Market.CloseMinute)
	}
	if c.Fetch.MinGap != 3*time.Second {
		t.Errorf("min gap = %v", c.Fetch.MinGap)
	}
	// Relative paths resolve from the config file's folder, not the working directory.
	want := filepath.Join(filepath.Dir(filepath.Dir(c.File)), "data")
	if c.Paths.DataDir != want {
		t.Errorf("data_dir = %s, want %s", c.Paths.DataDir, want)
	}
}

func TestBadConfigsAreRejected(t *testing.T) {
	cases := []struct {
		name, from, to, wantErr string
	}{
		{"typo key", "quarterly_days", "quartely_days", "quartely_days"},
		{"missing key", "  annual_days: 60\n", "", "annual_days: missing"},
		{"gap below floor", "min_gap_seconds: 3", "min_gap_seconds: 1", "politeness floor"},
		{"bad clock", `open_time: "09:15"`, `open_time: "9.15am"`, "not HH:MM"},
		{"open after close", `open_time: "09:15"`, `open_time: "16:00"`, "before close_time"},
		{"deadline zero", "quarterly_days: 45", "quarterly_days: 0", "outside 1..366"},
		{"second document", "annual_days: 60\n", "annual_days: 60\n---\nx: 1\n", "more than one YAML document"},
		{"share as percent", "missed_session_share: 0.5", "missed_session_share: 50", "a share, not a percent"},
		{"url without placeholder", "BhavCopy_{YYYYMMDD}", "BhavCopy_today", "missing placeholder {YYYYMMDD}"},
		{"plain http", `udiff_bhavcopy_url: "https://`, `udiff_bhavcopy_url: "http://`, "must start with https://"},
		{"udiff before start", `udiff_from: "2024-07-08"`, `udiff_from: "2001-01-01"`, "udiff_from is before start_date"},
		{"repeated series", "series: [EQ, BE, BZ]", "series: [EQ, BE, EQ]", "repeated"},
		{"month as a date", `results_from: "2018-09"`, `results_from: "2018-09-01"`, "not YYYY-MM"},
		{"host with scheme", "xbrl_hosts: [archive.example.test]", "xbrl_hosts: [https://archive.example.test]", "not a bare host name"},
		{"unknown list period", "results_periods: [Quarterly, Annual]", "results_periods: [Quarterly, Yearly]", `"Yearly" is not Quarterly`},
		{"list url without size", "&s={SIZE}", "", "missing placeholder {SIZE}"},
		{"tiny page", "integrated_page_size: 10000", "integrated_page_size: 20", "outside 100..100000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(good, tc.from, tc.to, 1)
			if body == good {
				t.Fatalf("test setup: %q not found in config", tc.from)
			}
			_, err := load(t, body)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestAllProblemsReportedAtOnce(t *testing.T) {
	body := strings.Replace(good, "min_gap_seconds: 3", "min_gap_seconds: 0", 1)
	body = strings.Replace(body, "annual_days: 60", "annual_days: 999", 1)
	_, err := load(t, body)
	if err == nil || !strings.Contains(err.Error(), "2 problem(s)") {
		t.Fatalf("err = %v, want both problems in one error", err)
	}
}

// The rules hash must ignore comments, key order, paths and fetch settings, and must
// change when a decision-relevant value changes.
func TestRulesHashStability(t *testing.T) {
	base, err := load(t, good)
	if err != nil {
		t.Fatal(err)
	}
	h0, _ := base.RulesHash()

	same := map[string]string{
		"comments added": "# a comment\n" + strings.Replace(good, "quarterly_days: 45", "quarterly_days: 45 # forty-five", 1),
		"keys reordered": strings.Replace(good, "  quarterly_days: 45\n  annual_days: 60\n", "  annual_days: 60\n  quarterly_days: 45\n", 1),
		"paths moved":    strings.Replace(good, "data_dir: ../data", "data_dir: D:/elsewhere", 1),
		"fetch changed":  strings.Replace(good, "min_gap_seconds: 3", "min_gap_seconds: 10", 1),
		"series order":   strings.Replace(good, "series: [EQ, BE, BZ]", "series: [BZ, EQ, BE]", 1),
	}
	for name, body := range same {
		c, err := load(t, body)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h, _ := c.RulesHash(); h != h0 {
			t.Errorf("%s changed the rules hash", name)
		}
	}

	differ := map[string]string{
		"deadline changed":  strings.Replace(good, "quarterly_days: 45", "quarterly_days: 46", 1),
		"open time changed": strings.Replace(good, `open_time: "09:15"`, `open_time: "09:00"`, 1),
		"series dropped":    strings.Replace(good, "series: [EQ, BE, BZ]", "series: [EQ]", 1),
	}
	for name, body := range differ {
		c, err := load(t, body)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h, _ := c.RulesHash(); h == h0 {
			t.Errorf("%s did not change the rules hash", name)
		}
	}
}
