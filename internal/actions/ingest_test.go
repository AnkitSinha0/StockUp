package actions

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/AnkitSinha0/stockup/internal/bhav"
	"github.com/AnkitSinha0/stockup/internal/bundle"
	"github.com/AnkitSinha0/stockup/internal/corpact"
	"github.com/AnkitSinha0/stockup/internal/pit"
	"github.com/AnkitSinha0/stockup/internal/security"
	"github.com/AnkitSinha0/stockup/internal/store"
)

const bcHeader = "SERIES,SYMBOL,SECURITY,RECORD_DT,BC_STRT_DT,BC_END_DT,EX_DT,ND_STRT_DT,ND_END_DT,PURPOSE\n"
const pdHeader = "MKT,SERIES,SYMBOL,SECURITY,PREV_CL_PR,OPEN_PRICE,HIGH_PRICE,LOW_PRICE,CLOSE_PRICE,NET_TRDVAL,NET_TRDQTY,IND_SEC,CORP_IND,TRADES,HI_52_WK,LO_52_WK\n"

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	in  *Ingester
	raw int64
	tcs security.ID
}

func setup(t *testing.T) *env {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	tcs, err := security.Create(ctx, db, "test", time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := security.AddLabel(ctx, db, security.Label{Security: tcs, Kind: security.NSESymbol, Value: "TCS", ValidFrom: pit.MustDate("2005-01-03")}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, ctx: ctx, db: db, tcs: tcs,
		in: &Ingester{DB: db, Series: map[string]bool{"EQ": true, "BE": true}, CloseMinute: 15*60 + 30}}
}

// bundleOn builds a bundle for day d with the given bc and pd rows, its bc file dated mod.
func (e *env) ingest(day string, mod time.Time, bc, pd string) Result {
	e.t.Helper()
	d := pit.MustDate(day)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	bcBody := bcHeader + bc
	if bc == emptyFile {
		bcBody = ""
	}
	for name, body := range map[string]string{"Bc" + bhav.URL("{DD}{MM}{YY}", d) + ".csv": bcBody, "Pd" + bhav.URL("{DD}{MM}{YY}", d) + ".csv": pdHeader + pd} {
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: name, Modified: mod})
		w.Write([]byte(body))
	}
	zw.Close()
	b, err := bundle.Open(buf.Bytes(), d)
	if err != nil {
		e.t.Fatal(err)
	}
	e.raw++
	if _, err := e.db.Exec(`INSERT INTO raw_files(id, source, logical_key, version, rel_path, sha256, size_bytes, fetched_at)
		VALUES (?, 'nse_pr_bundle', ?, 1, ?, ?, 1, 1)`, e.raw, day, "b/"+day, fmt.Sprintf("%064d", e.raw)); err != nil {
		e.t.Fatal(err)
	}
	res, err := e.in.Ingest(e.ctx, e.raw, b)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

// The TCS bonus of 2018: listed in the bc file for days before its ex-date (under EQ and
// BE), flagged XDB in the pd file on the ex-date itself.
func TestNoticeFirstSeenAndActions(t *testing.T) {
	e := setup(t)
	notice := "EQ,TCS,Tata Consultancy Serv Ltd,02/06/2018, , ,31/05/2018, , ,BONUS 1:1/DIV-RS 29\n" +
		"BE,TCS,TATA CONSULTANCY SERV LTD,02/06/2018, , ,31/05/2018, , ,BONUS 1:1/DIV-RS 29\n" +
		"EQ,GHOST,Not Trading Ltd, , , ,30/05/2018, , ,DIVIDEND\n" +
		"EQ,TCS,Tata Consultancy Serv Ltd, ,10/06/2018,20/06/2018, , , ,ANNUAL GENERAL MEETING\n"
	idx := "Y, , ,Nifty 50,10614.35,10670.10,10763.80,10620.40,10736.15,1,1,Y, ,1,1,1\n"
	r := e.ingest("2018-05-25", time.Date(2018, 5, 25, 17, 0, 0, 0, pit.IST), notice, idx)
	if r.Notices != 2 || r.NewNotices != 2 || r.Unresolved != 1 || r.IndexRows != 1 || r.Estimated {
		t.Fatalf("day 1: %+v", r)
	}
	r = e.ingest("2018-05-31", time.Date(2018, 5, 31, 17, 0, 0, 0, pit.IST), notice,
		idx+"N,EQ,TCS,TATA CONSULTANCY SERV LT,3514.10,1734.00,1759.05,1726.10,1741.05,1,1,Y,XDB,1,1,1\n")
	if r.NewNotices != 0 || r.Flags != 1 {
		t.Fatalf("day 2: %+v", r)
	}

	var first, last string
	var avail int64
	var sec sql.NullInt64
	e.db.QueryRow(`SELECT first_seen, last_seen, available_at, security_id FROM corp_notices WHERE symbol = 'TCS'`).Scan(&first, &last, &avail, &sec)
	if first != "2018-05-25" || last != "2018-05-31" || pit.FormatIST(pit.FromUnix(avail)) != "2018-05-25 17:00:00 IST" || sec.Int64 != int64(e.tcs) {
		t.Errorf("TCS notice: %s %s %s %v", first, last, pit.FormatIST(pit.FromUnix(avail)), sec)
	}
	var kinds string
	e.db.QueryRow(`SELECT group_concat(kind || ':' || COALESCE(new_shares,'') || ':' || COALESCE(held_shares,'') || ':' || COALESCE(amount_paise,''), ' ')
		FROM (SELECT * FROM corp_actions ORDER BY notice_id, seq)`).Scan(&kinds)
	if kinds != "bonus:1:1: dividend:::2900 dividend:::" {
		t.Errorf("actions = %q", kinds)
	}
	var flag string
	e.db.QueryRow(`SELECT flag FROM ex_flags WHERE security_id = ? AND trade_date = '2018-05-31'`, int64(e.tcs)).Scan(&flag)
	if flag != "XDB" {
		t.Errorf("flag = %q", flag)
	}
}

// Rows written by an older parser are rewritten from the stored purpose text; current
// rows are left alone.
func TestReparseAfterParserChange(t *testing.T) {
	e := setup(t)
	e.ingest("2016-04-20", time.Date(2016, 4, 20, 17, 0, 0, 0, pit.IST),
		"EQ,TCS,Tata Consultancy Serv Ltd, , , ,26/04/2016, , ,CONSOLIDATION-RS5 TO RS10\n", "")
	if n, _, err := e.in.Reparse(e.ctx); err != nil || n != 0 {
		t.Fatalf("current rows re-parsed: %d %v", n, err)
	}
	// What parser version 1 stored for this text.
	if _, err := e.db.Exec(`UPDATE corp_actions SET kind = 'unparsed', from_fv_paise = NULL, to_fv_paise = NULL, parser_version = 1`); err != nil {
		t.Fatal(err)
	}
	n, unparsed, err := e.in.Reparse(e.ctx)
	if err != nil || n != 1 || unparsed != 0 {
		t.Fatalf("reparse: %d %d %v", n, unparsed, err)
	}
	var got string
	e.db.QueryRow(`SELECT kind || ':' || from_fv_paise || '>' || to_fv_paise || ':' || parser_version FROM corp_actions`).Scan(&got)
	if want := fmt.Sprintf("consolidation:500>1000:%d", corpact.ParserVersion); got != want {
		t.Errorf("action = %q, want %q", got, want)
	}
}

// emptyFile asks ingest() for a 0-byte bc member instead of a header plus rows.
const emptyFile = "<0 bytes>"

// PR100122.zip (10 Jan 2022) has a 0-byte bc file: the day has no notices, its index
// rows still count, and the empty member is reported rather than stopping the run.
func TestEmptyMemberIsADayWithoutRows(t *testing.T) {
	e := setup(t)
	r := e.ingest("2022-01-10", time.Date(2022, 1, 10, 17, 0, 0, 0, pit.IST), emptyFile,
		"Y, , ,Nifty 50,1,1,1,1,1,1,1,Y, ,1,1,1\n")
	if r.Notices != 0 || r.IndexRows != 1 || len(r.Empty) != 1 || r.Empty[0] != "bc" {
		t.Fatalf("%+v", r)
	}
}

func TestOrderAndEstimate(t *testing.T) {
	e := setup(t)
	// A bundle rebuilt weeks later: its time can't be trusted.
	r := e.ingest("2024-08-05", time.Date(2024, 10, 22, 13, 32, 0, 0, pit.IST), "", "")
	if !r.Estimated || pit.FormatIST(r.AvailableAt) != "2024-08-06 23:59:59 IST" {
		t.Fatalf("rebuilt bundle: %+v", r)
	}
	d := pit.MustDate("2024-08-02")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"Bc", "Pd"} {
		w, _ := zw.Create(n + bhav.URL("{DD}{MM}{YY}", d) + ".csv")
		w.Write([]byte("x"))
	}
	zw.Close()
	b, _ := bundle.Open(buf.Bytes(), d)
	if _, err := e.in.Ingest(e.ctx, 99, b); err == nil {
		t.Error("older bundle accepted after a newer one")
	}
}
